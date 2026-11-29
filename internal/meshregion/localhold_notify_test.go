package meshregion

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Q3 of the review of #690: when the hold of a node ends, or its transition
// port state changes, the other members are told as well (their peers name
// the node's port), not only the node.
func TestLocalHoldEndTellsTheOtherMembers(t *testing.T) {
	const (
		held   = `{` + probeOnly + `,"networks":[{"id":"cn","running":true}]}`
		kept   = `{` + keepFeature + `,"networks":[{"id":"cn","running":true}]}`
		legacy = `{` + probeOnly + `,"networks":[{"id":"cn","running":true},{"id":"legacy-local","running":true}]}`
	)
	setup := func(t *testing.T, first string) (context.Context, func(string), func() []string) {
		t.Helper()
		db, cn, _ := legacyEnv(t)
		ctx := context.Background()
		for _, id := range []uint32{1, 2} {
			_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
			require.NoError(t, err)
		}
		register(t, db, "proxy-1", "Other")
		at := now
		record := func(payload string) {
			t.Helper()
			at = at.Add(time.Minute)
			require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), at, at))
		}
		record(first)
		var told []string
		cancel := OnChange(func(nodes []agentcontrol.AgentNode) {
			for _, node := range nodes {
				told = append(told, node.String())
			}
		})
		t.Cleanup(cancel)
		return ctx, record, func() []string { out := told; told = nil; return out }
	}

	t.Run("the hold ends", func(t *testing.T) {
		_, record, drain := setup(t, held)
		drain()
		record(kept)
		require.Contains(t, drain(), "proxy-2")
	})
	t.Run("the transition port state changes", func(t *testing.T) {
		_, record, drain := setup(t, held)
		drain()
		record(legacy)
		require.Contains(t, drain(), "proxy-2")
	})
	t.Run("nothing changes", func(t *testing.T) {
		_, record, drain := setup(t, held)
		drain()
		record(held)
		require.NotContains(t, drain(), "proxy-2")
	})
}

// Q5 of the review of #690: a registration, and the member row of a node on
// the transition port, say what else listens on that port at the node.
func TestTransitionPortConflictHint(t *testing.T) {
	setup := func(t *testing.T) (context.Context, *gorm.DB) {
		t.Helper()
		db, cn, _ := legacyEnv(t)
		ctx := context.Background()
		for _, id := range []uint32{1, 2} {
			_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
			require.NoError(t, err)
		}
		return ctx, db
	}
	t.Run("a protocol listens on it", func(t *testing.T) {
		ctx, db := setup(t)
		require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "vless-in", Type: model.ProtocolVLESS, Port: DefaultTransitionPort, Enable: 1}).Error)
		registered, err := AddLocalLegacy(ctx, db, "proxy-1", "Other", now)
		require.NoError(t, err, "the registration is kept")
		require.Contains(t, registered.TransitionPortConflict, "vless-in")
		// Once the Agent keeps the network the hold ends and the region
		// network is on the transition port.
		report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true}]}`)
		regions, err := List(ctx, db)
		require.NoError(t, err)
		var found bool
		for _, region := range regions {
			for _, member := range region.Members {
				if member.NodeRef == "proxy-1" && member.Home {
					found = true
					require.True(t, member.OnTransitionPort)
					require.Contains(t, member.TransitionPortConflict, "vless-in")
				}
			}
		}
		require.True(t, found)
	})
	t.Run("nothing listens on it", func(t *testing.T) {
		ctx, db := setup(t)
		registered, err := AddLocalLegacy(ctx, db, "proxy-2", "Other", now)
		require.NoError(t, err)
		require.Empty(t, registered.TransitionPortConflict)
	})
}
