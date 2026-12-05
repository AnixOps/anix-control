package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// legacyPortsBefore migrates db through 0062 and inserts one legacy network
// per code with the port given, as 0060 left them (11011 for each).
func legacyPortsBefore(t *testing.T, db *gorm.DB, ports map[string]int, order []string) (history []migrations.Step, at int) {
	t.Helper()
	history = steps(t)
	at = stepIndex(t, history, "0063_mesh_legacy_ports")
	_, err := migrations.RunSteps(context.Background(), db, history[:at], migrateOptions())
	require.NoError(t, err)
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	for i, code := range order {
		require.NoError(t, db.Exec(`INSERT INTO v5_mesh_legacy_network (code, name, secret_sealed, secure_mode, cipher, cidr, subnets, peers, listen_port, created_at, updated_at)
			VALUES (?, ?, '', false, 'aes-gcm', ?, '', '', ?, ?, ?)`, code, "Net "+code, "10."+itoa(uint64(130+i))+".0.0/16", ports[code], now, now).Error)
	}
	return history, at
}

func legacyPorts(t *testing.T, db *gorm.DB) map[string]int {
	t.Helper()
	var rows []struct {
		Code       string
		ListenPort int
	}
	require.NoError(t, db.Raw(`SELECT code, listen_port FROM v5_mesh_legacy_network ORDER BY id`).Scan(&rows).Error)
	ports := map[string]int{}
	for _, row := range rows {
		ports[row.Code] = row.ListenPort
	}
	return ports
}

// 0063_mesh_legacy_ports: 0060 gave every existing legacy network 11011. By
// id the first keeps it and the others get the next ports that are not the
// region network port (11010), the transition port (11012) or the default
// responder port (11013); a second run changes nothing.
func TestMeshLegacyPortsStepSeparatesTheNetworks(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		ctx := context.Background()
		db := open(t)
		history, at := legacyPortsBefore(t, db, map[string]int{"aa": 11011, "bb": 11011, "cc": 11011}, []string{"aa", "bb", "cc"})
		_, err := migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)
		after := legacyPorts(t, db)
		assert.Equal(t, map[string]int{"aa": 11011, "bb": 11014, "cc": 11015}, after)

		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return migrations.ReassignLegacyPorts(ctx, tx, dialectName(db))
		}))
		assert.Equal(t, after, legacyPorts(t, db), "idempotent")
	})
}

// A network whose port is valid and free keeps it, also when it comes after
// a clash; a port outside the range or a reserved one is replaced; the saved
// responder port counts instead of 11013.
func TestMeshLegacyPortsStepKeepsFreePortsAndHonoursTheSetting(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		ctx := context.Background()
		db := open(t)
		history, at := legacyPortsBefore(t, db,
			map[string]int{"aa": 11011, "bb": 11011, "cc": 11014, "dd": 11010, "ee": 80, "ff": 11013},
			[]string{"aa", "bb", "cc", "dd", "ee", "ff"})
		exec(t, db, `INSERT INTO v5_mesh_settings (id, name_suffix, host_group_supernet, host_group_prefix, reserved_ranges, responder_port, updated_at)
			VALUES (1, 'internal', '10.127.0.0/16', 24, '', 11015, '2026-11-29 08:00:00')`)
		_, err := migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)
		after := legacyPorts(t, db)
		// aa keeps 11011, cc keeps 11014 and ff keeps 11013 (the saved
		// responder port is 11015); bb, dd and ee take the free ports from
		// 11011 up: not 11010, 11012 (transition) or 11015 (responder).
		assert.Equal(t, map[string]int{"aa": 11011, "bb": 11016, "cc": 11014, "dd": 11017, "ee": 11018, "ff": 11013}, after)
		seen := map[int]string{}
		for code, port := range after {
			assert.NotContains(t, []int{11010, 11012, 11015}, port, code)
			assert.GreaterOrEqual(t, port, 1024, code)
			other, clash := seen[port]
			assert.False(t, clash, "%s and %s share %d", code, other, port)
			seen[port] = code
		}
	})
}
