package agente2e

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRealAgentRootSandbox(t *testing.T) {
	name := os.Getenv("ANIXOPS_AGENT_E2E_ROOT_SANDBOX_NAME")
	if os.Getenv("GITHUB_ACTIONS") != "true" || name == "" {
		t.Skip("requires the dedicated GitHub Actions root sandbox job")
	}
	require.Regexp(t, regexp.MustCompile(`^r34-e2e-[a-f0-9]{12}$`), name)
	require.NotZero(t, os.Geteuid(), "the harness itself runs as the unprivileged runner")
	current, err := os.Stat("/proc/self/ns/net")
	require.NoError(t, err)
	namespace, err := os.Stat(filepath.Join("/run/netns", name))
	require.NoError(t, err)
	require.True(t, os.SameFile(current, namespace), "the harness must be in the fixture network namespace")
	interfaces, err := net.Interfaces()
	require.NoError(t, err)
	require.Len(t, interfaces, 1)
	require.NotZero(t, interfaces[0].Flags&net.FlagLoopback)
	require.NotZero(t, interfaces[0].Flags&net.FlagUp)
	s := newSuite(t)
	s.rootSandbox = name
	s.seedNode(t)
	state := filepath.Join("/var/lib", name)
	currentAgentSettings = agentSettings{
		GRPCHost: s.proxy.Addr(), SigningPublicKey: s.keys.SigningPublicKey,
		AnixcoreBinary: filepath.Join("/usr/lib", name, "core"), SocketParent: state,
	}
	s.agent = newAgentNode(t, filepath.Join(state, "agent"), s.nodeID)
	s.agent.proc = newProcess("agent", s.bins.Agent, s.agent.dir, filepath.Join(s.logDir, "agent.log"),
		agentEnv(s.agent.shimDir, s.keys.ServerCAFile), "server", "-c", s.agent.configPath, "--watch=false")
	t.Cleanup(func() { s.agent.proc.Stop(t, 15*time.Second) })
	if !s.run("root_sandbox_enrollment", s.scenarioEnroll) {
		t.Fatal("the Agent did not enroll")
	}
	s.run("root_sandbox_signed_release_cache_during_origin_outage", s.scenarioSignedReleaseCache)
}

func installRootFixtureFile(t *testing.T, source, dest, mode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sudo", "-n", "--", "install", "-D", "-o", "root", "-g", "root", "-m", mode, source, dest).CombinedOutput()
	require.NoError(t, err, "install %s: %s", dest, out)
}

func (s *suite) startRootUpgradeUnits(t *testing.T, build upgradeAgentBuild) *upgradeUnits {
	t.Helper()
	account, err := user.Current()
	require.NoError(t, err)
	require.NotEqual(t, "0", account.Uid)
	group, err := user.LookupGroupId(account.Gid)
	require.NoError(t, err)
	systemctl, err := exec.LookPath("systemctl")
	require.NoError(t, err)
	state := filepath.Join("/var/lib", build.unit)
	lib := filepath.Join("/usr/lib", build.unit)
	u := &upgradeUnits{
		agent: build.unit + ".service", updater: build.unit + "-updater.service", path: build.unit + "-updater.path",
		installed: filepath.Join(lib, build.unit), staging: build.staging, systemctl: systemctl, root: true,
	}
	installRootFixtureFile(t, build.primary, u.installed, "0755")
	installRootFixtureFile(t, s.agent.configPath, filepath.Join("/etc", build.unit, "config.json"), "0644")
	ca := filepath.Join(lib, "server-ca.pem")
	installRootFixtureFile(t, s.keys.ServerCAFile, ca, "0644")
	require.NoError(t, os.Mkdir(u.staging, 0o700))
	gatePath := filepath.Join(state, "observe-handoff.lock")
	u.gate, err = os.OpenFile(gatePath, os.O_CREATE|os.O_RDWR, 0o600)
	require.NoError(t, err)
	t.Cleanup(func() { _ = u.gate.Close() })
	require.NoError(t, syscall.Flock(int(u.gate.Fd()), syscall.LOCK_EX))
	t.Cleanup(func() {
		for _, unit := range []string{u.path, u.updater, u.agent} {
			out, err := u.command(t, "stop", unit)
			if err != nil {
				t.Logf("stop %s: %v %s", unit, err, out)
			}
		}
	})

	dir := t.TempDir()
	stageRootFile := func(data []byte, name, dest, mode string) {
		t.Helper()
		file := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(file, data, 0o600))
		installRootFixtureFile(t, file, dest, mode)
	}
	const render = `
source "$1"
INSTALL_NAME="$2"
apply_install_name
AGENT_USER="$3"
"$4"
`
	unitDir := "/run/systemd/system"
	for unit, renderer := range map[string]string{
		u.agent: "render_agent_unit", u.updater: "render_updater_service", u.path: "render_updater_path",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cmd := exec.CommandContext(ctx, "bash", "-c", render, "render-root-sandbox-unit",
			filepath.Join(s.bins.ControlRoot, "internal", "agentinstall", "install.sh"), build.unit, account.Username, renderer)
		cmd.Env = append(os.Environ(), "BASH_ENV=")
		data, err := cmd.CombinedOutput()
		cancel()
		require.NoError(t, err, "%s", data)
		stageRootFile(data, unit, filepath.Join(unitDir, unit), "0644")
	}

	probe := filepath.Join(lib, "probe.py")
	const probeCode = `
import errno
import os
import pathlib
import sys

binary, marker = map(pathlib.Path, sys.argv[1:])
if os.geteuid() == 0 or binary.stat().st_uid != 0:
    raise SystemExit("expected unprivileged Agent and root-owned binary")
try:
    fd = os.open(binary, os.O_WRONLY)
except OSError as error:
    if error.errno not in (errno.EACCES, errno.EROFS):
        raise
else:
    os.close(fd)
    raise SystemExit("the sandboxed Agent could open the installed binary for writing")
marker.write_text("state write succeeded; installed binary write denied\n")
`
	stageRootFile([]byte(probeCode), "probe.py", probe, "0644")
	marker := filepath.Join(state, "sandbox-permission")
	namespace := filepath.Join("/run/netns", build.unit)
	// Keep the installer's ExecStart, UID, capabilities and filesystem
	// sandbox. The Agent probe runs in that sandbox. Disable TCP tuning and
	// put both units into the same loopback-only namespace as Control.
	agentDropIn := fmt.Sprintf(`[Service]
NetworkNamespacePath=%s
Group=%s
Environment=ANIXOPS_TCP_TUNE=0
Environment=SSL_CERT_FILE=%s
Environment=SSL_CERT_DIR=/nonexistent
ExecStartPre=/usr/bin/python3 %s %s %s
StandardOutput=append:%s
StandardError=inherit
`, namespace, group.Name, ca, probe, u.installed, marker, filepath.Join(state, "root-agent.log"))
	updaterDropIn := fmt.Sprintf(`[Service]
NetworkNamespacePath=%s
ExecStartPre=/usr/bin/flock %s /usr/bin/true
StandardOutput=append:%s
StandardError=inherit
`, namespace, gatePath, filepath.Join(state, "root-updater.log"))
	stageRootFile([]byte(agentDropIn), "agent.conf", filepath.Join(unitDir, u.agent+".d", "e2e.conf"), "0644")
	stageRootFile([]byte(updaterDropIn), "updater.conf", filepath.Join(unitDir, u.updater+".d", "e2e.conf"), "0644")
	u.run(t, "daemon-reload")
	u.run(t, "start", u.path)
	u.run(t, "start", u.agent)
	observed, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "state write succeeded; installed binary write denied", strings.TrimSpace(string(observed)))
	return u
}

func checkRootInstalledBinary(t *testing.T, units *upgradeUnits, build upgradeAgentBuild) {
	t.Helper()
	info, err := os.Stat(units.installed)
	require.NoError(t, err)
	owner, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)
	require.Zero(t, owner.Uid)
	data, err := os.ReadFile(units.installed)
	require.NoError(t, err)
	require.Equal(t, build.nativeBinarySHA, fmt.Sprintf("%x", sha256.Sum256(data)))
}
