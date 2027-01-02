package meshsecret

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	"gorm.io/gorm"
)

// The tables that hold the sealed keys and the desired configurations that
// refer to them (internal/model: MeshRegion, MeshLegacyNetwork,
// KernelNodeDesiredConfig). Raw statements name them, so that this package
// and migration 0061 (which works on the tables as its schema has them)
// need not import the models.
const (
	tableRegion  = "v5_mesh_region"
	tableLegacy  = "v5_mesh_legacy_network"
	tableDesired = "v4_kernel_node_desired_config"
	tableNative  = "v5_mesh_native_network"
	tableCAKey   = "v5_mesh_native_ca_key"
)

// Counts is what Reseal rewrote.
type Counts struct {
	// Regions and Legacy are the sealed keys sealed again; Desired the
	// stored desired configurations whose references got the new sealed
	// values.
	Regions, Legacy, Desired int
	// NativeCA is the sealed CA keys of the native protocol sealed again.
	NativeCA int
}

// Reseal opens every sealed network key, of the regions and of the legacy
// networks, and every native CA key under the root key oldKEK and seals it
// again under newKEK, and
// gives the stored desired configurations the new sealed values in their
// references (their hash changes with them, so each node gets its
// configuration once more). It is one transaction: any key that does not
// open under oldKEK, or one that cannot be written, leaves everything as it
// was. The legacy keys of migration 0059 (no "v1:" prefix) are read too and
// written in the v1 form. The errors name a row and never hold a key.
func Reseal(ctx context.Context, db *gorm.DB, oldKEK, newKEK string) (Counts, error) {
	if _, err := parseKEK(oldKEK); err != nil {
		return Counts{}, fmt.Errorf("the old root key: %w", err)
	}
	if _, err := parseKEK(newKEK); err != nil {
		return Counts{}, fmt.Errorf("the new root key: %w", err)
	}
	var counts Counts
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		counts = Counts{}
		blobs := map[string]string{}
		var err error
		if counts.Regions, err = resealTable(tx, tableRegion, KindRegion, oldKEK, newKEK, blobs); err != nil {
			return err
		}
		if counts.Legacy, err = resealTable(tx, tableLegacy, KindLegacy, oldKEK, newKEK, blobs); err != nil {
			return err
		}
		if counts.NativeCA, err = resealNativeCAKeys(tx, oldKEK, newKEK); err != nil {
			return err
		}
		counts.Desired, err = RewriteDesiredRows(tx, `%`+ReferencePrefix+`%`, func(_ string, _ map[string]any, secret string) (string, bool, error) {
			if !IsReference(secret) {
				return secret, true, nil
			}
			kind, ref, _, err := ParseReference(secret)
			if err != nil {
				return "", false, err
			}
			if kind == KindOrphan {
				// The key of a network that was gone when migration 0061
				// ran: not in a table, sealed in the reference itself. It
				// is sealed again like the rest and stays held.
				label, aad, err := LabelAndAAD(kind, ref)
				if err != nil {
					return "", false, err
				}
				_, _, blob, _ := ParseReference(secret)
				plain, err := OpenWith(oldKEK, label, aad, blob)
				if err != nil {
					return "", false, fmt.Errorf("orphan network key does not open under the old root key: %w", err)
				}
				sealed, err := SealWith(newKEK, label, aad, plain)
				if err != nil {
					return "", false, err
				}
				return Reference(kind, ref, sealed), true, nil
			}
			blob, ok := blobs[kind+":"+ref]
			if !ok {
				// The key no longer exists (a deleted network). The item is
				// not dropped (the Agent would retire it for good) and not
				// given a new sealed value: it keeps its reference, which
				// does not open under the new root key, so the row is not
				// delivered until the next rebuild replaces it.
				return secret, true, nil
			}
			return Reference(kind, ref, blob), true, nil
		})
		return err
	})
	if err != nil {
		return Counts{}, err
	}
	return counts, nil
}

// resealTable seals again the keys of table (kind region or legacy) that are
// not empty, and records the new sealed values in blobs by "<kind>:<ref>".
func resealTable(tx *gorm.DB, table, kind, oldKEK, newKEK string, blobs map[string]string) (int, error) {
	var rows []struct {
		ID           uint64
		Code         string
		SecretSealed string
	}
	query := "SELECT id, '' AS code, secret_sealed FROM " + table + " WHERE secret_sealed <> '' ORDER BY id"
	if kind == KindLegacy {
		query = "SELECT id, code, secret_sealed FROM " + table + " WHERE secret_sealed <> '' ORDER BY id"
	}
	if err := tx.Raw(query).Scan(&rows).Error; err != nil {
		return 0, err
	}
	for _, row := range rows {
		ref := strconv.FormatUint(row.ID, 10)
		if kind == KindLegacy {
			ref = row.Code
		}
		label, aad, err := LabelAndAAD(kind, ref)
		if err != nil {
			return 0, err
		}
		plain, err := OpenWith(oldKEK, label, aad, row.SecretSealed)
		if err != nil {
			return 0, fmt.Errorf("%s network %s: the network key does not open under the old root key: %w", kind, ref, err)
		}
		sealed, err := SealWith(newKEK, label, aad, plain)
		if err != nil {
			return 0, fmt.Errorf("%s network %s: %w", kind, ref, err)
		}
		if err := tx.Exec("UPDATE "+table+" SET secret_sealed = ? WHERE id = ?", sealed, row.ID).Error; err != nil {
			return 0, err
		}
		blobs[kind+":"+ref] = sealed
	}
	return len(rows), nil
}

// desiredBatch bounds the desired configurations RewriteDesiredRows holds at
// once.
const desiredBatch = 100

// RewriteDesiredRows applies visit (RewriteNetworks, given the node's
// reference "<kind>-<id>" first) to the stored desired
// configurations whose document matches the LIKE pattern, and stores each
// one that changed: the hash is the SHA-256 of the new document and the
// revision grows by one, as the kernel does for any change of the hash. It
// answers the number of rows changed; none when the table does not exist.
// The errors name a node and never hold a key.
func RewriteDesiredRows(tx *gorm.DB, like string, visit func(node string, item map[string]any, secret string) (string, bool, error)) (int, error) {
	if !tx.Migrator().HasTable(tableDesired) {
		return 0, nil
	}
	changedRows := 0
	var after uint64
	for {
		var rows []struct {
			ID         uint64
			NodeKind   string
			NodeID     uint64
			ConfigJSON string
		}
		if err := tx.Raw("SELECT id, node_kind, node_id, config_json FROM "+tableDesired+" WHERE id > ? AND config_json LIKE ? ORDER BY id LIMIT ?",
			after, like, desiredBatch).Scan(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			after = row.ID
			node := fmt.Sprintf("%s-%d", row.NodeKind, row.NodeID)
			document, changed, err := RewriteNetworks(row.ConfigJSON, func(item map[string]any, secret string) (string, bool, error) {
				return visit(node, item, secret)
			})
			if err != nil {
				return 0, fmt.Errorf("the desired configuration of %s-%d: %w", row.NodeKind, row.NodeID, err)
			}
			if !changed {
				continue
			}
			sum := sha256.Sum256([]byte(document))
			if err := tx.Exec("UPDATE "+tableDesired+" SET config_json = ?, config_hash = ?, revision = revision + 1 WHERE id = ?",
				document, hex.EncodeToString(sum[:]), row.ID).Error; err != nil {
				return 0, err
			}
			changedRows++
		}
		if len(rows) < desiredBatch {
			return changedRows, nil
		}
	}
}
