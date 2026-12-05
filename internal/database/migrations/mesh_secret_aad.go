package migrations

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"gorm.io/gorm"
)

// meshSecretAADVersion is the number of 0062_mesh_secret_aad.
const meshSecretAADVersion = 62

// errMeshSecretAADKEK is the refusal to convert without the root key, when
// there is a sealed key or a stored hash to convert. It holds no key.
var errMeshSecretAADKEK = errors.New("the sealed mesh network keys or the stored configuration hashes need the root key to be checked or converted, and it is not available or not valid: " +
	"start Control with its root.key (data_dir) or module_runtime.ca_kek, then migrate again")

// rewriteMeshSecretsAAD is 0062_mesh_secret_aad. Under the root key
// (meshsecret.KEK) it
//
//   - seals again each region's and legacy network's sealed key, and the
//     orphan references of the stored desired configurations, with the
//     additional data "v1|<kek_id>|<old data>" (meshsecret.AssociatedData),
//     reading the old form with meshsecret.OpenOldAAD, which only this step
//     uses; a value already in the new form is kept, so the step is safe to
//     run after 0061 wrote the new form;
//   - gives the references in the stored desired configurations the new
//     sealed values; a changed row gets the hash of its document and its
//     revision raised by one (meshsecret.RewriteDesiredRows), all in the
//     step's transaction;
//   - opens each new value at once and compares it with the old plaintext:
//     a difference fails the step and rolls everything back (the error holds
//     no key);
//   - converts the configuration hashes an Agent reported
//     (v4_kernel_node_config_status.reported_hash and applied_hash) that are
//     not yet "h1:" values to "h1:" and the HMAC of the hash
//     (rootkey.Key.ConfigHashMAC).
//
// A sealed value that opens in neither form (sealed under another root key,
// or corrupt) is kept as it is with one warning naming the row: it was held
// before and stays held, and the panel starts. With no sealed value and no
// hash to convert it needs no root key; otherwise a missing or invalid root
// key fails the step (whether a sealed value is already in the new form is
// told only by opening it). A second run finds nothing to do.
func rewriteMeshSecretsAAD(ctx context.Context, tx *gorm.DB, _ string) error {
	tx = tx.WithContext(ctx)
	var kek string
	needKEK := func() (string, error) {
		if kek == "" {
			raw := meshsecret.KEK()
			if !meshsecret.ValidKEK(raw) {
				return "", errMeshSecretAADKEK
			}
			kek = raw
		}
		return kek, nil
	}

	// reseal answers the value in the current form: value itself when it is
	// already (or cannot be read: kept), else sealed again and verified.
	reseal := func(label, aad, value, what string) (string, error) {
		key, err := needKEK()
		if err != nil {
			return "", err
		}
		if meshsecret.CheckWith(key, label, aad, value) == nil {
			return value, nil
		}
		plain, err := meshsecret.OpenOldAAD(key, label, aad, value)
		if err != nil {
			slog.Warn("mesh: a sealed network key opens in neither form and is kept as it is, its node stays held",
				"value", what, "error", err)
			return value, nil
		}
		sealed, err := meshsecret.SealWith(key, label, aad, plain)
		if err != nil {
			return "", fmt.Errorf("%s: %w", what, err)
		}
		check, err := meshsecret.OpenWith(key, label, aad, sealed)
		if err != nil || subtle.ConstantTimeCompare([]byte(check), []byte(plain)) != 1 {
			return "", fmt.Errorf("%s: the sealed value does not open to the original key", what)
		}
		return sealed, nil
	}

	blobs := map[string]string{}
	for _, table := range []struct{ name, kind string }{{"v5_mesh_region", meshsecret.KindRegion}, {"v5_mesh_legacy_network", meshsecret.KindLegacy}} {
		var rows []struct {
			ID           uint64
			Code         string
			SecretSealed string
		}
		if err := tx.Raw("SELECT id, code, secret_sealed FROM " + table.name + " WHERE secret_sealed <> '' ORDER BY id").Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			ref := strconv.FormatUint(row.ID, 10)
			if table.kind == meshsecret.KindLegacy {
				ref = row.Code
			}
			label, aad, err := meshsecret.LabelAndAAD(table.kind, ref)
			if err != nil {
				return err
			}
			sealed, err := reseal(label, aad, row.SecretSealed, table.kind+" network "+ref)
			if err != nil {
				return err
			}
			if sealed != row.SecretSealed {
				if err := tx.Exec("UPDATE "+table.name+" SET secret_sealed = ? WHERE id = ?", sealed, row.ID).Error; err != nil {
					return err
				}
			}
			blobs[table.kind+":"+ref] = sealed
		}
	}

	if _, err := meshsecret.RewriteDesiredRows(tx, `%`+meshsecret.ReferencePrefix+`%`, func(node string, item map[string]any, secret string) (string, bool, error) {
		if !meshsecret.IsReference(secret) {
			return secret, true, nil
		}
		kind, ref, blob, err := meshsecret.ParseReference(secret)
		if err != nil {
			// Not a reference this step can read: left as it is.
			return secret, true, nil
		}
		if kind == meshsecret.KindOrphan {
			label, aad, err := meshsecret.LabelAndAAD(kind, ref)
			if err != nil {
				return secret, true, nil
			}
			id, _ := item["id"].(string)
			sealed, err := reseal(label, aad, blob, "orphan network "+strconv.Quote(id)+" of "+node)
			if err != nil {
				return "", false, err
			}
			return meshsecret.Reference(kind, ref, sealed), true, nil
		}
		if current, ok := blobs[kind+":"+ref]; ok {
			return meshsecret.Reference(kind, ref, current), true, nil
		}
		// The network no longer exists: the reference stays as it is (it
		// does not open, so the row is not delivered until its next rebuild).
		return secret, true, nil
	}); err != nil {
		return err
	}

	return convertReportedHashes(tx, needKEK)
}

// convertReportedHashes stores the reported and applied hashes of
// v4_kernel_node_config_status that are not "h1:" values as
// rootkey.Key.ConfigHashMAC of them.
func convertReportedHashes(tx *gorm.DB, needKEK func() (string, error)) error {
	var key rootkey.Key
	haveKey := false
	var after uint64
	const batch = 200
	for {
		var rows []struct {
			ID           uint64
			ReportedHash string
			AppliedHash  string
		}
		if err := tx.Raw(`SELECT id, reported_hash, applied_hash FROM v4_kernel_node_config_status
			WHERE id > ? AND ((reported_hash <> '' AND reported_hash NOT LIKE 'h1:%') OR (applied_hash <> '' AND applied_hash NOT LIKE 'h1:%'))
			ORDER BY id LIMIT ?`, after, batch).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) > 0 && !haveKey {
			raw, err := needKEK()
			if err != nil {
				return err
			}
			if key, err = rootkey.ParseKEK(raw); err != nil {
				return errMeshSecretAADKEK
			}
			haveKey = true
		}
		for _, row := range rows {
			after = row.ID
			convert := func(value string) string {
				if value == "" || strings.HasPrefix(value, rootkey.ConfigHashPrefix) {
					return value
				}
				return key.ConfigHashMAC(value)
			}
			if err := tx.Exec(`UPDATE v4_kernel_node_config_status SET reported_hash = ?, applied_hash = ? WHERE id = ?`,
				convert(row.ReportedHash), convert(row.AppliedHash), row.ID).Error; err != nil {
				return err
			}
		}
		if len(rows) < batch {
			return nil
		}
	}
}
