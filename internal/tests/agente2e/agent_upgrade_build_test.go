package agente2e

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/agentinstall"
	"github.com/stretchr/testify/require"
)

const agentUpgradeE2EVersion = "v5.0.14-rc.2"

type upgradeAgentBuild struct {
	primary         string
	staging         string
	unit            string
	root            bool
	archives        map[string][]byte
	nativeBinarySHA string
}

// The Agent has a compiled-in trust root. The fixture substitutes the run's
// public key, scratch staging path and unique updater unit using a Go
// overlay. The ordinary Agent build and pinned checkout retain the official
// trust root. The fixture sources and binaries stay in the runner's scratch
// directory.
func (s *suite) buildUpgradeAgents(t *testing.T) upgradeAgentBuild {
	t.Helper()
	dir := t.TempDir()
	root, err := filepath.Abs(s.bins.AgentRoot)
	require.NoError(t, err)
	sourcePath := filepath.Join(root, "upgrade", "upgrade.go")
	source, err := os.ReadFile(sourcePath)
	require.NoError(t, err)
	keyDeclaration := regexp.MustCompile(`(?m)^const OfficialPublicKey = "[A-Za-z0-9+/=]+"$`)
	require.Len(t, keyDeclaration.FindAll(source, -1), 1, "the pinned Agent must declare exactly one compiled-in release key")
	staging := filepath.Join(dir, "staging")
	unit := "anix-agent-e2e-" + strings.ToLower(rand.Text())
	patched := keyDeclaration.ReplaceAllLiteral(source, []byte("const OfficialPublicKey = "+quoted(s.keys.SigningPublicKey)))
	rootSandbox := s.rootSandbox != ""
	if rootSandbox {
		unit = s.rootSandbox
		staging = filepath.Join("/var/lib", unit, "upgrade")
	} else {
		defaultDir := regexp.MustCompile(`(?m)^[ 	]+DefaultDir[ 	]*= layout.StateDir \+ "/upgrade"$`)
		require.Len(t, defaultDir.FindAll(patched, -1), 1, "the pinned Agent must declare its default staging directory")
		patched = defaultDir.ReplaceAllLiteral(patched, []byte("\tDefaultDir = "+quoted(staging)))
		pathUnit := regexp.MustCompile(`(?m)^[ 	]+UpdaterPathUnit[ 	]*= layout.Updater \+ "\.path"$`)
		require.Len(t, pathUnit.FindAll(patched, -1), 1, "the pinned Agent must declare its updater path unit")
		patched = pathUnit.ReplaceAllLiteral(patched, []byte("\tUpdaterPathUnit = "+quoted(unit+"-updater.path")))
	}
	require.NotEqual(t, string(source), string(patched))
	sourceOverlay := filepath.Join(dir, "upgrade.go")
	require.NoError(t, os.WriteFile(sourceOverlay, patched, 0o600))
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {sourcePath: sourceOverlay}})
	require.NoError(t, err)
	overlayPath := filepath.Join(dir, "overlay.json")
	require.NoError(t, os.WriteFile(overlayPath, overlay, 0o600))

	build := func(arch, version, output string) {
		t.Helper()
		goBuild(t, agentGo(), root, output, buildEnv("GOOS=linux", "GOARCH="+arch),
			"-overlay", overlayPath, "-trimpath", "-buildvcs=false", "-tags", agentBuildTags,
			"-ldflags", "-X github.com/AnixOps/anix-agent/v5/cmd.version="+version+" -s -w -buildid=", ".")
	}
	result := upgradeAgentBuild{primary: filepath.Join(dir, "primary-agent"), staging: staging, unit: unit, root: rootSandbox, archives: make(map[string][]byte, len(agentinstall.Assets))}
	build(runtime.GOARCH, agentE2EVersion, result.primary)
	requireAgentVersion(t, result.primary, agentE2EVersion)
	arches := make([]string, 0, len(agentinstall.Assets))
	for arch := range agentinstall.Assets {
		arches = append(arches, arch)
	}
	sort.Strings(arches)
	for _, arch := range arches {
		binary := filepath.Join(dir, "successor-"+arch)
		build(arch, agentUpgradeE2EVersion, binary)
		if arch == runtime.GOARCH {
			requireAgentVersion(t, binary, agentUpgradeE2EVersion)
			data, err := os.ReadFile(binary)
			require.NoError(t, err)
			result.nativeBinarySHA = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		result.archives[arch] = zipAgentBinary(t, binary)
	}
	return result
}

func zipAgentBinary(t *testing.T, binary string) []byte {
	t.Helper()
	file, err := os.Open(binary)
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: "anix-agent", Method: zip.Deflate}
	header.SetMode(0o755)
	entry, err := archive.CreateHeader(header)
	require.NoError(t, err)
	_, err = io.Copy(entry, file)
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	return buffer.Bytes()
}

func requireAgentVersion(t *testing.T, binary, version string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Contains(t, strings.Fields(string(output)), version)
}

// checkUpgradeArtifactTrust runs the real updater on the Agent-generated
// request and staged ZIP served by the relay during the outage. This check
// uses independent copies while the systemd updater waits on its lock. A
// restart stub fails the first restart to verify restoration of the old
// executable in a separate test directory.
func (s *suite) checkUpgradeArtifactTrust(t *testing.T, primary, campaign string, staged stagedUpgrade) {
	t.Helper()
	requireAgentVersion(t, s.bins.Agent, agentE2EVersion)
	for _, test := range []struct {
		name, binary, errorCode, outcome string
		versions                         []string
	}{
		{"official root", s.bins.Agent, agentcontrol.UpgradeErrorSignature, "refused", nil},
		{"fixture root", primary, "upgrade_start_failed", "restored", []string{agentUpgradeE2EVersion, agentE2EVersion}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			lib := filepath.Join(dir, "lib")
			require.NoError(t, os.Mkdir(lib, 0o700))
			installed := filepath.Join(lib, "anix-agent")
			initial, err := os.ReadFile(test.binary)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(installed, initial, 0o700))
			archive, err := os.ReadFile(staged.archive)
			require.NoError(t, err)
			require.Equal(t, staged.digest, fmt.Sprintf("%x", sha256.Sum256(archive)))
			require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.Base(staged.archive)), archive, 0o600))
			requestPath := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(requestPath, staged.request, 0o600))

			restarts := filepath.Join(dir, "restart-versions")
			systemctl := filepath.Join(dir, "systemctl")
			require.NoError(t, os.WriteFile(systemctl, []byte(`#!/bin/sh
set -eu
[ "$#" -eq 2 ] && [ "$1" = restart ] && [ "$2" = anixops-agent-e2e.service ] || exit 2
"$AGENT_E2E_INSTALLED" version >> "$AGENT_E2E_RESTARTS"
[ "$(wc -l < "$AGENT_E2E_RESTARTS")" -eq 2 ]
`), 0o700))
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			command := exec.CommandContext(ctx, installed, "upgrade", "apply", "--request", requestPath,
				"--lib-dir", lib, "--systemctl", systemctl, "--unit", "anixops-agent-e2e.service")
			command.Env = append(os.Environ(), "AGENT_E2E_INSTALLED="+installed, "AGENT_E2E_RESTARTS="+restarts)
			output, err := command.CombinedOutput()
			require.Error(t, err, "%s", output)
			data, err := os.ReadFile(filepath.Join(dir, "result.json"))
			require.NoError(t, err, "%s", output)
			var result struct {
				Outcome     string `json:"outcome"`
				ErrorCode   string `json:"error_code"`
				CampaignID  string `json:"campaign_id"`
				OperationID string `json:"operation_id"`
			}
			require.NoError(t, json.Unmarshal(data, &result))
			require.Equal(t, test.errorCode, result.ErrorCode, "%s", data)
			require.Equal(t, test.outcome, result.Outcome, "%s", data)
			require.Equal(t, campaign, result.CampaignID)
			require.Equal(t, staged.operationID, result.OperationID)
			requireAgentVersion(t, installed, agentE2EVersion)
			if len(test.versions) == 0 {
				require.NoFileExists(t, restarts)
				return
			}
			restartData, err := os.ReadFile(restarts)
			require.NoError(t, err)
			lines := strings.Split(strings.TrimSpace(string(restartData)), "\n")
			require.Len(t, lines, len(test.versions))
			for i, version := range test.versions {
				require.Contains(t, strings.Fields(lines[i]), version)
			}
		})
	}
}
