package kernelnodeops

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/stretchr/testify/require"
)

func TestDesiredConfigOmitsOnlyUnfittingAddressEvidence(t *testing.T) {
	meshsecrettest.Use(t)
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
	key := strings.Repeat("<", 256)
	sealed, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:1", key)
	require.NoError(t, err)
	document := func(padding string, evidence bool, held bool) map[string]any {
		t.Helper()
		network := map[string]any{
			"id": "cn", "kind": meshregion.KindManaged,
			"secret": meshsecret.Reference(meshsecret.KindRegion, "1", sealed),
		}
		if evidence {
			network[meshregion.AddressAllocationsField] = map[string]any{
				"subnet": "10.150.0.0/24", "valid_until": 1_900_000_000,
				"entries": []map[string]any{{"address": "10.150.0.1", "allocated": true}},
			}
		}
		var mesh any = map[string]any{"networks": []map[string]any{network}}
		if held {
			raw, err := json.Marshal(mesh)
			require.NoError(t, err)
			mesh = json.RawMessage(raw)
		}
		return map[string]any{"padding": padding, meshregion.Member: mesh}
	}
	probe, err := newDesiredConfig(node, DesiredConfigFormat, document("", false, false))
	require.NoError(t, err)
	wire, err := DeliveredDocument(string(probe.JSON))
	require.NoError(t, err)
	padding := agentConfigMessageLimit - agentConfigEnvelopeSize(node.ID, DesiredConfigFormat, []byte(wire)) - 16
	filler := strings.Repeat("x", padding)

	baseline, err := newDesiredConfig(node, DesiredConfigFormat, document(filler, false, false))
	require.NoError(t, err)
	wire, err = DeliveredDocument(string(baseline.JSON))
	require.NoError(t, err)
	require.LessOrEqual(t, agentConfigEnvelopeSize(node.ID, DesiredConfigFormat, []byte(wire)), agentConfigMessageLimit)
	oversize, err := json.Marshal(document(filler, true, false))
	require.NoError(t, err)
	require.Less(t, len(oversize), agentConfigMessageLimit, "the stored references make this look as if it fits")
	wire, err = DeliveredDocument(string(oversize))
	require.NoError(t, err)
	require.Greater(t, agentConfigEnvelopeSize(node.ID, DesiredConfigFormat, []byte(wire)), agentConfigMessageLimit)
	for _, held := range []bool{false, true} {
		cfg, err := newDesiredConfig(node, DesiredConfigFormat, document(filler, true, held))
		require.NoError(t, err)
		require.Equal(t, baseline.Hash, cfg.Hash, "pruning before hashing preserves the ordinary revision")
		require.True(t, bytes.Equal(baseline.JSON, cfg.JSON), "only optional address evidence is removed")
	}

	fits, err := newDesiredConfig(node, DesiredConfigFormat, document(filler[:padding-256], true, false))
	require.NoError(t, err)
	require.True(t, bytes.Contains(fits.JSON, []byte(meshregion.AddressAllocationsField)), "evidence is retained when the complete envelope fits")
	wire, err = DeliveredDocument(string(fits.JSON))
	require.NoError(t, err)
	require.LessOrEqual(t, agentConfigEnvelopeSize(node.ID, DesiredConfigFormat, []byte(wire)), agentConfigMessageLimit)
}
