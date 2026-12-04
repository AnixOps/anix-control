package agente2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/agentinstall"
	"github.com/AnixOps/anix-control/v5/internal/agentupgrade"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

const agentUpgradeAPI = "/api/v4/kernel/agents/upgrades"

type campaignResponse struct {
	Data agentupgrade.CampaignView `json:"data"`
}

// startUpgradePrimary replaces the normal fixture process after the ordinary
// scenarios finish. It keeps the enrolled identity and dials the same Control
// through the real relay's TCP passthrough. The updater path probe is scoped to
// a shim because the test consumes the hand-off explicitly.
func (s *suite) startUpgradePrimary(t *testing.T, binary string, c *releaseCache) *inventorySession {
	t.Helper()
	require.NotZero(t, os.Geteuid(), "Agent staging must run unprivileged")
	previous := s.connectedSession(t, 30*time.Second, "")
	require.NotNil(t, previous.Certificate)
	require.NotEmpty(t, previous.Certificate.Serial)
	require.NotEmpty(t, previous.Certificate.SPIFFEID)

	a := s.agent
	a.proc.Stop(t, 15*time.Second)
	// The normal gRPC target is intentionally unreachable for the final
	// scenario. The regional relay has its own upstream to Control.
	s.proxy.Drop()
	conn, err := net.DialTimeout("tcp", s.proxy.Addr(), time.Second)
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err, "the primary must have no working direct gRPC target")

	raw, err := os.ReadFile(a.configPath)
	require.NoError(t, err)
	var config map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &config))
	var nodes []map[string]any
	require.NoError(t, json.Unmarshal(config["Nodes"], &nodes))
	require.Len(t, nodes, 1)
	nodes[0]["ApiHost"] = c.originURL
	nodes[0]["GRPCHost"] = s.proxy.Addr()
	nodes[0]["GRPCRelays"] = []string{c.grpcAddr}
	nodes[0]["ReleaseCaches"] = []string{c.cacheURL}
	config["Nodes"], err = json.Marshal(nodes)
	require.NoError(t, err)
	raw, err = json.MarshalIndent(config, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(a.configPath, raw, 0o600))

	systemctl := filepath.Join(a.shimDir, "systemctl")
	shim, err := os.ReadFile(systemctl)
	require.NoError(t, err)
	activePath := `if [ "$#" -eq 2 ] && [ "$1" = is-active ] && [ "$2" = anixops-agent-updater.path ]; then
  echo active
  exit 0
fi
`
	shebang := "#!/bin/sh\n"
	require.True(t, strings.HasPrefix(string(shim), shebang))
	require.NoError(t, os.WriteFile(systemctl, []byte(shebang+activePath+strings.TrimPrefix(string(shim), shebang)), 0o755))

	a.proc = newProcess("upgrade-primary", binary, a.dir, filepath.Join(s.logDir, "upgrade-primary.log"),
		agentEnv(a.shimDir, s.keys.ServerCAFile), "server", "-c", a.configPath, "--watch=false")
	t.Cleanup(func() { a.proc.Stop(t, 15*time.Second) })
	a.proc.Start(t)
	session := s.connectedSession(t, 60*time.Second, previous.SessionID)
	require.Equal(t, "mtls", strings.ToLower(session.Authentication))
	require.Equal(t, agentE2EVersion, session.AgentVersion)
	require.Contains(t, session.NegotiatedCapabilities, "upgrade.v1")
	require.NotNil(t, session.Certificate)
	require.Equal(t, previous.Certificate.Serial, session.Certificate.Serial)
	require.Equal(t, previous.Certificate.SPIFFEID, session.Certificate.SPIFFEID)
	require.NoFileExists(t, a.credentialPath)
	return session
}

type stagedUpgrade struct {
	request     []byte
	archive     string
	operationID string
}

func (s *suite) waitUpgradeHandOff(t *testing.T, dir string, session *inventorySession, campaign string, artifact agentcontrol.UpgradeArtifact) stagedUpgrade {
	t.Helper()
	var answer campaignResponse
	eventually(t, 90*time.Second, func() (bool, string) {
		s.control.API(t, http.MethodGet, agentUpgradeAPI+"/"+campaign, nil, &answer)
		require.Len(t, answer.Data.Nodes, 1)
		node := answer.Data.Nodes[0]
		switch node.State {
		case model.AgentUpgradeNodeSkipped, model.AgentUpgradeNodeFailed:
			t.Fatalf("campaign %s %s: %s %s\n%s", campaign, node.State, node.ErrorCode, node.Error, s.agent.proc.Tail())
		}
		return node.State == model.AgentUpgradeNodeUpgrading && node.HandedOffAt != nil,
			fmt.Sprintf("campaign %s node %+v", campaign, node)
	}, s.control.proc, s.agent.proc)
	node := answer.Data.Nodes[0]
	require.Equal(t, session.SessionID, node.SessionID)
	require.Equal(t, agentE2EVersion, node.FromVersion)
	require.NotEmpty(t, node.OperationID)
	require.NotNil(t, node.OfferedAt)
	require.False(t, node.HandedOffAt.Before(*node.OfferedAt))
	require.Nil(t, node.ReconnectedAt)

	requestPath := filepath.Join(dir, "request.json")
	var request []byte
	eventually(t, 10*time.Second, func() (bool, string) {
		raw, err := os.ReadFile(requestPath)
		if err != nil {
			return false, err.Error()
		}
		request = raw
		return true, ""
	}, s.agent.proc)
	var handOff struct {
		Schema          string `json:"schema"`
		OperationID     string `json:"operation_id"`
		CampaignID      string `json:"campaign_id"`
		Action          string `json:"action"`
		TargetVersion   string `json:"target_version"`
		PreviousVersion string `json:"previous_version"`
		Arch            string `json:"arch"`
		File            string `json:"file"`
		Size            int64  `json:"size"`
		SHA256          string `json:"sha256"`
		Signature       string `json:"signature"`
		RequestedAtMS   int64  `json:"requested_at_unix_ms"`
	}
	require.NoError(t, json.Unmarshal(request, &handOff))
	require.Equal(t, "anixops.agent-upgrade-handoff/v1", handOff.Schema)
	require.Equal(t, node.OperationID, handOff.OperationID)
	require.Equal(t, campaign, handOff.CampaignID)
	require.Equal(t, agentcontrol.UpgradeActionUpgrade, handOff.Action)
	require.Equal(t, agentUpgradeE2EVersion, handOff.TargetVersion)
	require.Equal(t, agentE2EVersion, handOff.PreviousVersion)
	require.Equal(t, artifact.Arch, handOff.Arch)
	require.Equal(t, artifact.Asset, handOff.File)
	require.Equal(t, artifact.Size, handOff.Size)
	require.Equal(t, artifact.SHA256, handOff.SHA256)
	require.Equal(t, artifact.Signature, handOff.Signature)
	require.NotZero(t, handOff.RequestedAtMS)
	staged := filepath.Join(dir, handOff.File)
	data, err := os.ReadFile(staged)
	require.NoError(t, err)
	require.Equal(t, artifact.Size, int64(len(data)))
	require.Equal(t, artifact.SHA256, fmt.Sprintf("%x", sha256.Sum256(data)))
	require.NoError(t, agentinstall.VerifySignature(data, []byte(handOff.Signature), s.keys.SigningPublicKey))
	return stagedUpgrade{request: request, archive: staged, operationID: handOff.OperationID}
}

// startUpgradeCampaign goes through the production admin API on the same TLS
// edge that serves packages. The trusted proxy's forwarding headers supply the
// Control origin to the handler so its artifact URL must match the warm entry.
func (s *suite) startUpgradeCampaign(t *testing.T, c *releaseCache, artifact agentcontrol.UpgradeArtifact) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"target_version": agentUpgradeE2EVersion,
		"nodes":          []string{fmt.Sprintf("proxy-%d", s.nodeID)},
		"reason":         "cross-repository relay cache test",
	})
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.originURL+agentUpgradeAPI, bytes.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+s.control.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, response.StatusCode, "%s", data)

	var answer campaignResponse
	require.NoError(t, json.Unmarshal(data, &answer))
	require.NotEmpty(t, answer.Data.ID)
	require.Equal(t, agentUpgradeE2EVersion, answer.Data.TargetVersion)
	require.Contains(t, answer.Data.Artifacts, artifact)
	require.Len(t, answer.Data.Nodes, 1)
	require.Equal(t, uint64(s.nodeID), answer.Data.Nodes[0].NodeID)
	return answer.Data.ID
}
