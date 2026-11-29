package migrations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"gorm.io/gorm"
)

// meshSecretSealingVersion is the number of 0061_mesh_secret_sealing.
const meshSecretSealingVersion = 61

// errMeshSecretKEK is the refusal to seal without the root key, when there
// is a network key to seal. It holds no key.
var errMeshSecretKEK = errors.New("the mesh network keys need sealing and the root key is not available or not valid: " +
	"start Control with its root.key (data_dir) or module_runtime.ca_kek, then migrate again")

// sealMeshSecrets is 0061_mesh_secret_sealing. Under the root key
// (meshsecret.KEK, which cmd/server sets before it migrates) it
//
//   - seals each region's plaintext key (v5_mesh_region.secret, not empty)
//     into secret_sealed with the additional data "region:<id>" and empties
//     secret;
//   - writes each legacy network's key (0059: unprefixed AES-256-GCM) in the
//     v1 sealed form, with the additional data "legacy:<code>" as before;
//   - replaces every plaintext network key of the stored desired
//     configurations (member "mesh", networks[].secret) with a reference to
//     the sealed key (meshsecret.Reference), and gives the row the hash and
//     the revision of the changed document: the hash covers the references,
//     never a key. A network that matches no region or legacy network with
//     a sealed key (an orphan) does not fail the step. It is not left out of the document (the Agent
//     retires an item dropped from its configuration for good) and its
//     plaintext does not stay: it is sealed under the reference kind orphan
//     (label "anixops mesh orphan secret v1", additional data
//     "orphan:<node ref>:<network id>"), which delivery never opens, so the
//     node's row is held (no snapshot is sent) and the panel starts. One
//     warning per orphan names the node and the network, never the key. The
//     next rebuild of the node (RefreshDesiredConfig or StoreDesiredConfig)
//     replaces the row from the database and ends the hold. The panel does
//     not rebuild at startup; a connected config.v1 Agent triggers
//     RefreshDesiredConfig on its Hello and every minute, and for any other
//     node an admin "sync node" does it. The rows are rewritten rather than
//     marked for a rebuild because a rebuilt row would restart at revision 1, behind the
//     revision an Agent already applied.
//
// Without a plaintext key and without a legacy key in the old form it needs
// no root key. Otherwise a missing or invalid root key, or one that does not
// open a legacy key, fails the step (the transaction rolls back) with a
// message that holds no key. It reads and writes what its schema has, in the
// migration's transaction, and a second run finds nothing to do.
func sealMeshSecrets(ctx context.Context, tx *gorm.DB, _ string) error {
	tx = tx.WithContext(ctx)
	var regions []struct {
		ID           uint64
		Code         string
		Secret       string
		SecretSealed string
	}
	if err := tx.Raw(`SELECT id, code, secret, secret_sealed FROM v5_mesh_region ORDER BY id`).Scan(&regions).Error; err != nil {
		return err
	}
	var legacy []struct {
		ID           uint64
		Code         string
		SecretSealed string
	}
	if err := tx.Raw(`SELECT id, code, secret_sealed FROM v5_mesh_legacy_network ORDER BY id`).Scan(&legacy).Error; err != nil {
		return err
	}
	// The sealed value of each key by "<kind>:<ref>", for the references.
	sealed := map[string]string{}
	var kek string
	needKEK := func() (string, error) {
		if kek == "" {
			raw := meshsecret.KEK()
			if !meshsecret.ValidKEK(raw) {
				return "", errMeshSecretKEK
			}
			kek = raw
		}
		return kek, nil
	}
	for _, region := range regions {
		ref := strconv.FormatUint(region.ID, 10)
		if region.Secret != "" {
			key, err := needKEK()
			if err != nil {
				return err
			}
			value, err := meshsecret.SealWith(key, rootkey.LabelMeshRegionSecret, "region:"+ref, region.Secret)
			if err != nil {
				return fmt.Errorf("region %s: %w", region.Code, err)
			}
			if err := tx.Exec(`UPDATE v5_mesh_region SET secret_sealed = ?, secret = '' WHERE id = ?`, value, region.ID).Error; err != nil {
				return err
			}
			region.SecretSealed = value
		}
		if region.SecretSealed != "" {
			sealed[meshsecret.KindRegion+":"+ref] = region.SecretSealed
		}
	}
	for _, network := range legacy {
		if network.SecretSealed != "" && !meshsecret.IsSealed(network.SecretSealed) {
			key, err := needKEK()
			if err != nil {
				return err
			}
			aad := "legacy:" + network.Code
			plain, err := meshsecret.OpenWith(key, rootkey.LabelMeshLegacySecret, aad, network.SecretSealed)
			if err != nil {
				return fmt.Errorf("legacy network %s: the network key does not open under the root key: %w", network.Code, err)
			}
			value, err := meshsecret.SealWith(key, rootkey.LabelMeshLegacySecret, aad, plain)
			if err != nil {
				return fmt.Errorf("legacy network %s: %w", network.Code, err)
			}
			if err := tx.Exec(`UPDATE v5_mesh_legacy_network SET secret_sealed = ? WHERE id = ?`, value, network.ID).Error; err != nil {
				return err
			}
			network.SecretSealed = value
		}
		if network.SecretSealed != "" {
			sealed[meshsecret.KindLegacy+":"+network.Code] = network.SecretSealed
		}
	}
	regionIDs := make(map[string]string, len(regions))
	for _, region := range regions {
		regionIDs[region.Code] = strconv.FormatUint(region.ID, 10)
	}
	_, err := meshsecret.RewriteDesiredRows(tx, `%"secret"%`, func(node string, item map[string]any, secret string) (string, bool, error) {
		if meshsecret.IsReference(secret) {
			return secret, true, nil
		}
		id, _ := item["id"].(string)
		kind, ref := meshsecret.KindRegion, regionIDs[id]
		if item["kind"] == "legacy" {
			kind, ref = meshsecret.KindLegacy, id
		}
		blob, ok := sealed[kind+":"+ref]
		if ref == "" || !ok {
			// A plaintext key must not stay in the row, and dropping the
			// item would make the node's Agent retire the network for good,
			// and failing would keep the panel from starting. Seal it as an
			// orphan: it is never delivered, so the node is held until a
			// rebuild replaces the row.
			key, err := needKEK()
			if err != nil {
				return "", false, err
			}
			if id == "" {
				id = "(no id)"
			}
			orphan := meshsecret.OrphanRef(node, id)
			label, aad, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, orphan)
			if err != nil {
				return "", false, err
			}
			value, err := meshsecret.SealWith(key, label, aad, secret)
			if err != nil {
				return "", false, fmt.Errorf("network %q: %w", id, err)
			}
			slog.Warn("mesh: a stored desired configuration names a network that no longer exists, its key is sealed and the stored row is held until the node's configuration is rebuilt",
				"node", node, "network", id)
			return meshsecret.Reference(meshsecret.KindOrphan, orphan, value), true, nil
		}
		return meshsecret.Reference(kind, ref, blob), true, nil
	})
	return err
}
