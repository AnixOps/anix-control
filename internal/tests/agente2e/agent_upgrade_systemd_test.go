package agente2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

type upgradeUnits struct {
	agent, updater, path string
	installed, staging   string
	gate                 *os.File
	systemctl            string
	root                 bool
}

func (u *upgradeUnits) command(t *testing.T, args ...string) (string, error) {
	t.Helper()
	// Cleanup also calls this after the test context has been canceled.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	program := u.systemctl
	if u.root {
		program, args = "sudo", append([]string{"-n", "--", program}, args...)
	} else {
		args = append([]string{"--user"}, args...)
	}
	// Callers compare the answer, so stderr stays out of it: sudo warns there
	// when the runner's own host name does not resolve.
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), err
}

func (u *upgradeUnits) run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := u.command(t, args...)
	require.NoError(t, err, "systemctl %v: %s", args, out)
	return out
}

func (s *suite) startUpgradeUnits(t *testing.T, build upgradeAgentBuild) *upgradeUnits {
	t.Helper()
	if build.root {
		return s.startRootUpgradeUnits(t, build)
	}
	systemctl, err := exec.LookPath("systemctl")
	require.NoError(t, err)
	flock, err := exec.LookPath("flock")
	require.NoError(t, err)
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	require.True(t, filepath.IsAbs(runtimeDir), "the runner user systemd manager needs XDG_RUNTIME_DIR")
	busAddress := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	require.NotEmpty(t, busAddress, "the runner user systemd manager needs DBUS_SESSION_BUS_ADDRESS")
	unitDir := filepath.Join(runtimeDir, "systemd", "user")
	require.NoError(t, os.MkdirAll(unitDir, 0o700))

	dir := t.TempDir()
	lib := filepath.Join(dir, "lib")
	require.NoError(t, os.Mkdir(lib, 0o700))
	u := &upgradeUnits{
		agent: build.unit + ".service", updater: build.unit + "-updater.service", path: build.unit + "-updater.path",
		installed: filepath.Join(lib, "anix-agent"), staging: build.staging, systemctl: systemctl,
	}
	primary, err := os.ReadFile(build.primary)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(u.installed, primary, 0o700))
	gatePath := filepath.Join(dir, "observe-handoff.lock")
	u.gate, err = os.OpenFile(gatePath, os.O_CREATE|os.O_RDWR, 0o600)
	require.NoError(t, err)
	t.Cleanup(func() { _ = u.gate.Close() })
	require.NoError(t, syscall.Flock(int(u.gate.Fd()), syscall.LOCK_EX))
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := u.command(t, "status", "--no-pager", u.path, u.updater, u.agent)
			t.Log(out)
		}
		// Stop the trigger first so a pending request cannot relaunch the
		// oneshot while its worker or the Agent is being stopped.
		for _, name := range []string{u.path, u.updater, u.agent} {
			if out, err := u.command(t, "stop", name); err != nil {
				t.Logf("stop %s: %v %s", name, err, out)
			}
			_ = os.Remove(filepath.Join(unitDir, name))
		}
		out, err := u.command(t, "daemon-reload")
		if err != nil {
			t.Logf("reload user units: %v %s", err, out)
		}
	})

	require.NoError(t, os.Mkdir(u.staging, 0o700))
	requestPath := filepath.Join(u.staging, "request.json")
	const renderPath = `
source "$1"
UPDATER_REQUEST="$2"
UPDATER_PATH="$3"
UPDATER_SERVICE="$4"
render_updater_path
`
	// Use the exact installer path-unit renderer. The associated services
	// run in the runner's user manager with temporary paths and no root
	// service credentials or host sandbox settings.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	render := exec.CommandContext(ctx, "bash", "-c", renderPath, "render-updater-path",
		filepath.Join(s.bins.ControlRoot, "internal", "agentinstall", "install.sh"), requestPath, u.path, u.updater)
	render.Env = append(os.Environ(), "BASH_ENV=")
	pathUnit, err := render.CombinedOutput()
	require.NoError(t, err, "%s", pathUnit)
	require.NoError(t, os.WriteFile(filepath.Join(unitDir, u.path), pathUnit, 0o600))

	// The Agent's ordinary host-tool stubs stay in place. Only the exact
	// updater path check delegates to the real user systemd manager.
	a := s.agent
	shimPath := filepath.Join(a.shimDir, "systemctl")
	shim, err := os.ReadFile(shimPath)
	require.NoError(t, err)
	const shebang = "#!/bin/sh\n"
	require.True(t, strings.HasPrefix(string(shim), shebang))
	pathProbe := fmt.Sprintf(`if [ "$#" -eq 2 ] && [ "$1" = is-active ] && [ "$2" = %s ]; then
  exec %s --user "$@"
fi
`, quoted(u.path), quoted(systemctl))
	require.NoError(t, os.WriteFile(shimPath, []byte(shebang+pathProbe+strings.TrimPrefix(string(shim), shebang)), 0o755))
	userSystemctl := filepath.Join(dir, "user-systemctl")
	require.NoError(t, os.WriteFile(userSystemctl, []byte(shebang+"exec "+quoted(systemctl)+" --user \"$@\"\n"), 0o700))

	// The Agent's normal service uses Restart=on-failure. The oneshot's lock
	// delays execution until both Control's record and the on-disk handoff
	// have been captured. Only systemd starts the real updater.
	// WorkingDirectory takes a literal path with specifier expansion.
	workingDir := strings.ReplaceAll(a.dir, "%", "%%")
	agentUnit := fmt.Sprintf(`[Unit]
Description=Cross-Repo E2E Agent
[Service]
Type=simple
ExecStart=%s server -c %s --watch=false
WorkingDirectory=%s
Restart=on-failure
RestartSec=5s
UMask=0077
NoNewPrivileges=yes
Environment=%s
Environment=%s
Environment=SSL_CERT_DIR=/nonexistent
Environment=%s
Environment=%s
StandardOutput=append:%s
StandardError=inherit
`, quoted(u.installed), quoted(a.configPath), workingDir, quoted("PATH="+a.shimDir+":"+os.Getenv("PATH")),
		quoted("SSL_CERT_FILE="+s.keys.ServerCAFile), quoted("XDG_RUNTIME_DIR="+runtimeDir),
		quoted("DBUS_SESSION_BUS_ADDRESS="+busAddress), filepath.Join(s.logDir, "upgrade-systemd-agent.log"))
	updaterUnit := fmt.Sprintf(`[Unit]
Description=Cross-Repo E2E Agent updater
ConditionPathExists=%s
[Service]
Type=oneshot
ExecStartPre=%s %s /usr/bin/true
ExecStart=%s upgrade apply --request %s --lib-dir %s --systemctl %s --unit %s
TimeoutStartSec=300
UMask=0022
NoNewPrivileges=yes
Environment=%s
Environment=%s
StandardOutput=append:%s
StandardError=inherit
`, requestPath, quoted(flock), quoted(gatePath), quoted(u.installed), quoted(requestPath),
		quoted(lib), quoted(userSystemctl), quoted(u.agent), quoted("XDG_RUNTIME_DIR="+runtimeDir),
		quoted("DBUS_SESSION_BUS_ADDRESS="+busAddress), filepath.Join(s.logDir, "upgrade-systemd-updater.log"))
	require.NoError(t, os.WriteFile(filepath.Join(unitDir, u.agent), []byte(agentUnit), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(unitDir, u.updater), []byte(updaterUnit), 0o600))
	u.run(t, "daemon-reload")
	u.run(t, "start", u.path)
	require.Equal(t, "active", u.run(t, "is-active", u.path))
	u.run(t, "start", u.agent)
	return u
}

func (s *suite) finishSystemdUpgrade(t *testing.T, u *upgradeUnits, primary *inventorySession, campaign, operationID string) *inventorySession {
	t.Helper()
	eventually(t, 15*time.Second, func() (bool, string) {
		state := u.run(t, "show", "--property=SubState", "--value", u.updater)
		return state == "start-pre", "updater SubState=" + state
	}, s.control.proc)
	primaryPID := u.run(t, "show", "--property=MainPID", "--value", u.agent)
	require.NotEmpty(t, primaryPID)
	require.NotEqual(t, "0", primaryPID)
	require.NoError(t, syscall.Flock(int(u.gate.Fd()), syscall.LOCK_UN))

	var successor *inventorySession
	eventually(t, 75*time.Second, func() (bool, string) {
		node := s.inventory(t)
		if node == nil || node.Session == nil {
			return false, "waiting for the replacement mTLS session"
		}
		session := node.Session
		if session.SessionID == primary.SessionID || session.AgentVersion != agentUpgradeE2EVersion {
			return false, fmt.Sprintf("waiting for %s, current session %s version %s", agentUpgradeE2EVersion, session.SessionID, session.AgentVersion)
		}
		successor = session
		return true, ""
	}, s.control.proc)
	require.Equal(t, "mtls", strings.ToLower(successor.Authentication))
	require.NotNil(t, successor.Certificate)
	require.Equal(t, primary.Certificate.Serial, successor.Certificate.Serial)
	require.Equal(t, primary.Certificate.SPIFFEID, successor.Certificate.SPIFFEID)
	require.Contains(t, successor.NegotiatedCapabilities, "upgrade.v1")
	require.NoFileExists(t, s.agent.credentialPath)
	successorPID := u.run(t, "show", "--property=MainPID", "--value", u.agent)
	require.NotEmpty(t, successorPID)
	require.NotEqual(t, "0", successorPID)
	require.NotEqual(t, primaryPID, successorPID)

	var result []byte
	eventually(t, 60*time.Second, func() (bool, string) {
		for _, name := range []string{"result.json", "result.json.seen"} {
			data, err := os.ReadFile(filepath.Join(u.staging, name))
			if err == nil {
				result = data
				return true, ""
			}
		}
		return false, "updater has not recorded its result"
	}, s.control.proc)
	var applied struct {
		Outcome       string `json:"outcome"`
		CampaignID    string `json:"campaign_id"`
		OperationID   string `json:"operation_id"`
		TargetVersion string `json:"target_version"`
	}
	require.NoError(t, json.Unmarshal(result, &applied))
	require.Equal(t, "installed", applied.Outcome, "%s", result)
	require.Equal(t, campaign, applied.CampaignID)
	require.Equal(t, operationID, applied.OperationID)
	require.Equal(t, agentUpgradeE2EVersion, applied.TargetVersion)
	eventually(t, 10*time.Second, func() (bool, string) {
		state := u.run(t, "show", "--property=ActiveState", "--value", u.updater)
		return state == "inactive", "updater ActiveState=" + state
	}, s.control.proc)
	require.Equal(t, "success", u.run(t, "show", "--property=Result", "--value", u.updater))
	require.Equal(t, "0", u.run(t, "show", "--property=ExecMainStatus", "--value", u.updater))
	require.NoFileExists(t, filepath.Join(u.staging, "request.json"))
	requireAgentVersion(t, u.installed, agentUpgradeE2EVersion)
	requireAgentVersion(t, u.installed+".prev", agentE2EVersion)

	var answer campaignResponse
	eventually(t, 90*time.Second, func() (bool, string) {
		s.control.API(t, http.MethodGet, agentUpgradeAPI+"/"+campaign, nil, &answer)
		require.Len(t, answer.Data.Nodes, 1)
		node := answer.Data.Nodes[0]
		if node.State == model.AgentUpgradeNodeFailed || answer.Data.Status == model.AgentUpgradeRollingBack {
			t.Fatalf("campaign %s %s, node state %s: %s %s", campaign, answer.Data.Status, node.State, node.ErrorCode, node.Error)
		}
		return answer.Data.Status == model.AgentUpgradeSucceeded && node.State == model.AgentUpgradeNodeSucceeded,
			fmt.Sprintf("campaign %s state=%s node=%s", campaign, answer.Data.Status, node.State)
	}, s.control.proc)
	node := answer.Data.Nodes[0]
	require.Equal(t, operationID, node.OperationID)
	require.Equal(t, primary.SessionID, node.SessionID)
	require.NotNil(t, node.ReconnectedAt)
	require.NotNil(t, node.HandedOffAt)
	require.True(t, node.ReconnectedAt.After(*node.HandedOffAt))
	require.WithinDuration(t, successor.ConnectedAt, *node.ReconnectedAt, time.Microsecond)
	require.NotNil(t, answer.Data.FinishedAt)
	live := s.inventory(t)
	require.NotNil(t, live)
	require.NotNil(t, live.Session)
	require.Equal(t, successor.SessionID, live.Session.SessionID)
	return successor
}
