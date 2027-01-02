// Package rootkeycheck checks that a root key opens what a database holds
// sealed with it: every current and next module CA and forward link CA,
// and, in a database without a CA, its sealed ACME cache entry, node
// group join token, mesh network keys (regions and legacy networks) and
// native mesh CA keys. Control runs it at every start before anything uses
// the key (cmd/server), and the backup verification runs it against the
// snapshot of a bundle with the bundle's own root.key (internal/backup), so
// a bundle whose key and database are not a pair fails its verification.
//
// A check whose table the database does not have is skipped: a snapshot
// taken before a migration (a pre-migration backup) may lack the tables of
// later migrations. A started Control always has them.
package rootkeycheck

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/agentpki"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/modulepki"
	"github.com/AnixOps/anix-control/v5/internal/nodegroup"
	"github.com/AnixOps/anix-control/v5/internal/panelcert"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"gorm.io/gorm"
)

// ErrOldForm is what a warning says of a mesh network key that opens only in
// the form of the releases before migration 0062 (additional data without
// the version and the kek_id) or of migration 0059 (an unprefixed legacy
// key): the snapshot is of an older release and needs migration 0062 (which
// seals it again), and the root key is the right one.
var ErrOldForm = errors.New("sealed in the form before migration 0062: it opens under the root key and needs migration 0062")

// Mismatch is a stored key the root key does not open. Its message never
// contains key material.
type Mismatch struct {
	// What names the stored key: "module CA key", "forward link CA key",
	// "ACME account or certificate key", "node group join token",
	// "mesh region network key", "mesh legacy network key",
	// "mesh native CA key".
	What string
	Err  error
}

func (m *Mismatch) Error() string {
	return fmt.Sprintf("the root key does not open the %s stored in this database (%v)", m.What, m.Err)
}

func (m *Mismatch) Unwrap() error { return m.Err }

// Warning is called for a stored key the root key does not open while it
// opens the CA keys: resetting a join token or requesting a certificate
// again heals it, so it does not refuse the key. It is also called, with
// ErrOldForm, for a mesh network key that opens only in the form before
// migration 0062; such a key never refuses the root key, with or without a
// CA.
type Warning func(what string, err error)

// Check verifies kek (the root key's 32 bytes) against db. It answers a
// *Mismatch for a stored key the root key does not open (a CA row that
// cannot be read counts as one, as it always did at start), and nil
// otherwise. warn may be nil.
func Check(ctx context.Context, db *gorm.DB, kek []byte, warn Warning) error {
	if db == nil || len(kek) == 0 {
		return nil
	}
	if warn == nil {
		warn = func(string, error) {}
	}
	moduleCAs, err := ifTable(db, &model.ServiceCA{}, func() (int, error) { return modulepki.VerifyKEK(ctx, db, kek) })
	if err != nil {
		return &Mismatch{What: "module CA key", Err: err}
	}
	linkCAs, err := ifTable(db, &model.ForwardLinkCA{}, func() (int, error) { return agentpki.VerifyLinkKEK(ctx, db, kek) })
	if err != nil {
		return &Mismatch{What: "forward link CA key", Err: err}
	}
	authoritative := moduleCAs+linkCAs == 0
	others := []struct {
		what  string
		table any
		check func() (bool, error)
	}{
		{"ACME account or certificate key", &model.ACMECacheEntry{}, func() (bool, error) { return panelcert.VerifyKEK(ctx, db, kek) }},
		{"node group join token", &model.NodeGroup{}, func() (bool, error) { return nodegroup.VerifyKEK(db, kek) }},
		{"mesh region network key", &model.MeshRegion{}, func() (bool, error) { return verifyMeshKeys(ctx, db, kek, meshsecret.KindRegion, warn) }},
		{"mesh legacy network key", &model.MeshLegacyNetwork{}, func() (bool, error) { return verifyMeshKeys(ctx, db, kek, meshsecret.KindLegacy, warn) }},
		{"mesh native CA key", &model.MeshNativeCAKey{}, func() (bool, error) { return meshsecret.VerifyNativeCAKeys(ctx, db, kek) }},
	}
	for _, other := range others {
		if !db.WithContext(ctx).Migrator().HasTable(other.table) {
			continue
		}
		_, err := other.check()
		switch {
		case err == nil:
		case authoritative:
			return &Mismatch{What: other.what, Err: err}
		default:
			warn(other.what, err)
		}
	}
	return nil
}

// ifTable runs check when db has table's table, else answers 0.
func ifTable(db *gorm.DB, table any, check func() (int, error)) (int, error) {
	if !db.Migrator().HasTable(table) {
		return 0, nil
	}
	return check()
}

// verifyMeshKeys opens every sealed network key of kind (regions or legacy
// networks) under kek, keeping nothing of it. It answers whether there was
// a key to open. A database before the migration that sealed the region
// keys (0061) has no such column: nothing to check. The error names the row
// and never holds a key.
func verifyMeshKeys(ctx context.Context, db *gorm.DB, kek []byte, kind string, warn Warning) (bool, error) {
	key, err := rootkey.FromBytes(kek)
	if err != nil {
		return false, err
	}
	var rows []struct {
		ID           uint
		Code         string
		SecretSealed string
	}
	table := model.MeshRegion{}.TableName()
	if kind == meshsecret.KindLegacy {
		table = model.MeshLegacyNetwork{}.TableName()
	}
	if !db.WithContext(ctx).Migrator().HasColumn(table, "secret_sealed") {
		return false, nil
	}
	if err := db.WithContext(ctx).Table(table).Select("id, code, secret_sealed").Where("secret_sealed <> ?", "").Order("id ASC").Scan(&rows).Error; err != nil {
		return false, err
	}
	old := false
	for _, row := range rows {
		ref := strconv.FormatUint(uint64(row.ID), 10)
		if kind == meshsecret.KindLegacy {
			ref = row.Code
		}
		label, aad, err := meshsecret.LabelAndAAD(kind, ref)
		if err != nil {
			return false, err
		}
		if err := meshsecret.CheckWith(key.Base64(), label, aad, row.SecretSealed); err != nil {
			// A snapshot of a release before migration 0062 (or 0061 for a
			// legacy network) holds the old forms. A key that opens in one
			// is the right key: the snapshot only needs the migration.
			if !opensInOldForm(key.Base64(), kind, label, aad, row.SecretSealed) {
				return false, fmt.Errorf("%s network %s: %w", kind, ref, err)
			}
			old = true
		}
	}
	if old {
		warn(fmt.Sprintf("mesh %s network key", kind), ErrOldForm)
	}
	return len(rows) > 0, nil
}

// opensInOldForm tells whether sealed opens under kek in a form a release
// before migration 0062 wrote: the additional data without version and
// kek_id, or, for a legacy network, the unprefixed AES-GCM of migration
// 0059. It keeps nothing of the key.
func opensInOldForm(kek, kind, label, aad, sealed string) bool {
	var plain string
	var err error
	if meshsecret.IsSealed(sealed) {
		plain, err = meshsecret.OpenOldAAD(kek, label, aad, sealed)
	} else if kind == meshsecret.KindLegacy {
		plain, err = meshsecret.OpenUnprefixed(kek, aad, sealed)
	} else {
		return false
	}
	_ = plain
	return err == nil
}
