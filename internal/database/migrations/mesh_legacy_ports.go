package migrations

import (
	"context"
	"fmt"
	"log/slog"

	"gorm.io/gorm"
)

// meshLegacyPortsVersion is the number of 0063_mesh_legacy_ports.
const meshLegacyPortsVersion = 63

// The ports 0063 keeps legacy network items off, and the range it assigns
// from. They are copies of the values of internal/meshregion at the time of
// the step (a released step never follows later code): the region network
// port, the responder port of an unsaved setting, and the transition port.
const (
	legacyPortRegion     = 11010
	legacyPortFirst      = 11011
	legacyPortTransition = 11012
	legacyPortResponder  = 11013
	legacyPortMin        = 1024
	legacyPortMax        = 65535
)

// nextLegacyPort answers the first port from legacyPortFirst up (then from
// legacyPortMin up to the start) that is not in taken, and false when every
// port of the range is taken.
func nextLegacyPort(taken map[int]bool) (int, bool) {
	for port := legacyPortFirst; port <= legacyPortMax; port++ {
		if !taken[port] {
			return port, true
		}
	}
	for port := legacyPortMin; port < legacyPortFirst; port++ {
		if !taken[port] {
			return port, true
		}
	}
	return 0, false
}

// reassignLegacyListenPorts is 0063_mesh_legacy_ports. 0060 gave every
// existing legacy network the port 11011, so two networks bridged by one node
// listened on the same port. By id ascending, the first network that has a
// valid port keeps it, and each later one that has the same port, or a port
// that is not valid, gets the next port from 11011 that no network keeps or
// was given, and that is not the region network port (11010), the responder
// port (the saved setting, else 11013) or the transition port (11012). A
// network whose port is valid and free keeps it. A second run finds no clash
// and changes nothing.
func reassignLegacyListenPorts(ctx context.Context, tx *gorm.DB, _ string) error {
	tx = tx.WithContext(ctx)
	var rows []struct {
		ID         uint64
		Code       string
		ListenPort int
	}
	if err := tx.Raw("SELECT id, code, listen_port FROM v5_mesh_legacy_network ORDER BY id").Scan(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	responder := legacyPortResponder
	var saved []struct{ ResponderPort *int }
	if err := tx.Raw("SELECT responder_port FROM v5_mesh_settings WHERE id = 1").Scan(&saved).Error; err != nil {
		return err
	}
	if len(saved) > 0 && saved[0].ResponderPort != nil && *saved[0].ResponderPort > 0 && *saved[0].ResponderPort <= legacyPortMax {
		responder = *saved[0].ResponderPort
	}
	reserved := map[int]bool{legacyPortRegion: true, legacyPortTransition: true, responder: true}

	// Who keeps the port it has: the first network of each valid, free port.
	taken := map[int]bool{}
	for port := range reserved {
		taken[port] = true
	}
	keeps := make([]bool, len(rows))
	for i, row := range rows {
		if row.ListenPort < legacyPortMin || row.ListenPort > legacyPortMax || taken[row.ListenPort] {
			continue
		}
		taken[row.ListenPort] = true
		keeps[i] = true
	}
	for i, row := range rows {
		if keeps[i] {
			continue
		}
		port, ok := nextLegacyPort(taken)
		if !ok {
			return fmt.Errorf("legacy network %q: no free listen port is left", row.Code)
		}
		taken[port] = true
		if err := tx.Exec("UPDATE v5_mesh_legacy_network SET listen_port = ? WHERE id = ?", port, row.ID).Error; err != nil {
			return err
		}
		slog.Info("mesh: a legacy network got another listen port, its bridge nodes get the configuration again",
			"code", row.Code, "from", row.ListenPort, "to", port)
	}
	return nil
}
