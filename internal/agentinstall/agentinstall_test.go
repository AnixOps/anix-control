package agentinstall

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testKey(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return private, base64.StdEncoding.EncodeToString(public)
}

func sign(private ed25519.PrivateKey, data []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, data)) + "\n")
}

func TestVerifySignature(t *testing.T) {
	private, public := testKey(t)
	_, other := testKey(t)
	signature := sign(private, Script)

	require.NoError(t, VerifySignature(Script, signature, public))
	// Line-wrapped base64, as some tools write it, still verifies.
	wrapped := append(append([]byte{}, signature[:40]...), append([]byte("\n"), signature[40:]...)...)
	require.NoError(t, VerifySignature(Script, wrapped, public))

	tampered := append(append([]byte{}, Script...), '\n')
	for name, check := range map[string]error{
		"tampered script": VerifySignature(tampered, signature, public),
		"other key":       VerifySignature(Script, signature, other),
		"not base64":      VerifySignature(Script, []byte("!!"), public),
		"short signature": VerifySignature(Script, []byte(base64.StdEncoding.EncodeToString([]byte("short"))), public),
		"bad key":         VerifySignature(Script, signature, "AAAA"),
	} {
		assert.ErrorIs(t, check, ErrNoSignature, name)
	}
}

func TestLoadSignature(t *testing.T) {
	private, public := testKey(t)
	dir := t.TempDir()
	good := filepath.Join(dir, "install.sh.sig")
	require.NoError(t, os.WriteFile(good, sign(private, Script), 0o600))
	stale := filepath.Join(dir, "stale.sig")
	require.NoError(t, os.WriteFile(stale, sign(private, []byte("an older script")), 0o600))

	data, err := LoadSignature(good, public)
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	for _, path := range []string{"", filepath.Join(dir, "missing.sig"), stale} {
		_, err := LoadSignature(path, public)
		assert.ErrorIs(t, err, ErrNoSignature, path)
	}
}

// The release key in the script is the official package root Control
// ships, and the comment's verification recipe uses the same key.
func TestScriptCarriesTheOfficialKey(t *testing.T) {
	prod, err := os.ReadFile(filepath.Join("..", "..", "internal", "config", "defaults.yaml"))
	require.NoError(t, err)
	match := regexp.MustCompile(`official_public_key:\s*"([^"]+)"`).FindSubmatch(prod)
	require.NotNil(t, match)
	official := string(match[1])

	assert.Contains(t, string(Script), `readonly OFFICIAL_PUBLIC_KEY="`+official+`"`)
	raw, err := base64.StdEncoding.DecodeString(official)
	require.NoError(t, err)
	der := append([]byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00}, raw...)
	assert.Contains(t, string(Script), "'"+base64.StdEncoding.EncodeToString(der)+"'")
}

// The legacy cleanup names exactly the tables and units of the upgrade
// order (forward-sdk.md, section 10) and the gost of an earlier install,
// and never WireGuard's gost relay.
func TestScriptLegacyCleanupIsNamed(t *testing.T) {
	script := string(Script)
	assert.Contains(t, script, `readonly LEGACY_NFT_TABLES=("inet v2b_forward" "ip v2b_forward" "ip anixops_forward")`)
	assert.Contains(t, script, `readonly LEGACY_UNITS=("v2forward-agent.service" "anixops-gost.service")`)
	assert.NotContains(t, script, "render_gost_unit")
	assert.NotContains(t, script, "gost-wg-relay")
	assert.NotContains(t, script, "set -x")
}

func TestShellQuote(t *testing.T) {
	for value, want := range map[string]string{
		"forward-41":                   "forward-41",
		"https://ctl.example.com":      "https://ctl.example.com",
		"https://[2001:db8::1]:8443":   "'https://[2001:db8::1]:8443'",
		"anixagt_abc-DEF_123":          "anixagt_abc-DEF_123",
		"it's":                         `'it'\''s'`,
		"":                             "''",
		"a b":                          "'a b'",
		"$(reboot)":                    "'$(reboot)'",
		"https://ctl.example.com:8443": "https://ctl.example.com:8443",
	} {
		assert.Equal(t, want, ShellQuote(value), value)
	}
}

func TestRenderCommand(t *testing.T) {
	join := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh",
		Token: "anixjoin_TOKEN", Mirror: MirrorControl,
	})
	assert.Equal(t, "curl -fsSL https://ctl.example.com/install.sh | sudo bash -s -- -u https://ctl.example.com -t anixjoin_TOKEN", join)

	// An enrollment credential names its node: the command is the same
	// shape.
	enroll := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh",
		Token: "anixagt_TOKEN", Mirror: MirrorControl,
	})
	assert.Equal(t, "curl -fsSL https://ctl.example.com/install.sh | sudo bash -s -- -u https://ctl.example.com -t anixagt_TOKEN", enroll)

	ipv6 := RenderCommand(CommandInput{
		ControlURL: "https://[2001:db8::1]:8443", ScriptURL: "https://[2001:db8::1]:8443/install.sh",
		Token: "anixjoin_TOKEN", Mirror: MirrorCN,
	})
	assert.Equal(t, "curl -fsSLg 'https://[2001:db8::1]:8443/install.sh' | sudo bash -s -- -u 'https://[2001:db8::1]:8443' -t anixjoin_TOKEN --mirror cn", ipv6)
	assert.NotContains(t, ipv6, "--node")

	// A node group behind region relays: every relay and cache is a word.
	routed := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh",
		Token: "anixjoin_TOKEN", Mirror: MirrorControl,
		Relays:        []string{"relay-a.example.cn:50051", "[2001:db8::1]:50051"},
		ReleaseCaches: []string{"https://relay-a.example.cn:8443"},
	})
	// The script comes through each relay in turn, read whole before bash
	// runs it.
	assert.Equal(t, `script="$(curl -fsSL --connect-to ctl.example.com:443:relay-a.example.cn:443 https://ctl.example.com/install.sh)"`+
		` || script="$(curl -fsSL --connect-to 'ctl.example.com:443:[2001:db8::1]:443' https://ctl.example.com/install.sh)"`+
		` && printf '%s\n' "$script" | sudo bash -s -- -u https://ctl.example.com -t anixjoin_TOKEN`+
		" --relay relay-a.example.cn:50051 --relay '[2001:db8::1]:50051' --release-cache https://relay-a.example.cn:8443", routed)

	// One relay: the script comes through it, on Control's https port; an
	// IPv6 relay gets brackets.
	routedV6 := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com:8443", ScriptURL: "https://ctl.example.com:8443/install.sh",
		Token: "anixjoin_TOKEN", Mirror: MirrorControl, Relays: []string{"[2001:db8::1]:50051"},
	})
	assert.Equal(t, "curl -fsSL --connect-to 'ctl.example.com:8443:[2001:db8::1]:8443' https://ctl.example.com:8443/install.sh"+
		" | sudo bash -s -- -u https://ctl.example.com:8443 -t anixjoin_TOKEN --relay '[2001:db8::1]:50051'", routedV6)

	// A script from GitHub releases is not Control's: no --connect-to.
	routedGitHub := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: ControlReleaseBase + "/v4.2.0/" + ScriptAssetName,
		Token: "anixjoin_TOKEN", Mirror: MirrorGitHub, Relays: []string{"relay-a.example.cn:50051"},
	})
	assert.NotContains(t, routedGitHub, "--connect-to")

	// Two relays on one host are one attempt.
	sameHost := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh",
		Token: "anixjoin_TOKEN", Mirror: MirrorControl,
		Relays: []string{"relay-a.example.cn:50051", "RELAY-A.example.cn:50052"},
	})
	assert.True(t, strings.HasPrefix(sameHost, "curl -fsSL --connect-to ctl.example.com:443:relay-a.example.cn:443 https://ctl.example.com/install.sh | sudo bash"), sameHost)
}

// A big-cloud node's command carries --no-kernel after the region route, and
// the script accepts it with --relay and --offline.
func TestRenderCommandNoKernel(t *testing.T) {
	command := RenderCommand(CommandInput{
		ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh",
		Token: "anixagt_TOKEN", Mirror: MirrorControl, Relays: []string{"relay-a.example.cn:50051"},
		ReleaseCaches: []string{"https://relay-a.example.cn:8443"}, NoKernel: true,
	})
	assert.True(t, strings.HasSuffix(command, " --relay relay-a.example.cn:50051 --release-cache https://relay-a.example.cn:8443 --no-kernel"), command)
	plain := RenderCommand(CommandInput{ControlURL: "https://ctl.example.com", ScriptURL: "https://ctl.example.com/install.sh", Token: "anixagt_TOKEN"})
	assert.NotContains(t, plain, "--no-kernel")

	settings := Settings{ControlURL: "https://ctl.example.com", GRPCTarget: "ctl.example.com:50051", AgentVersion: "v4.2.0", ControlVersion: "v4.2.0"}
	for _, c := range settings.NodeCommands("anixagt_TOKEN", nil, nil, true) {
		assert.True(t, strings.HasSuffix(c.Command, " --no-kernel"), c.Command)
	}
	for _, c := range settings.RoutedCommands("anixagt_TOKEN", nil, nil) {
		assert.NotContains(t, c.Command, "--no-kernel")
	}
}

func TestScriptNoKernel(t *testing.T) {
	script := string(Script)
	assert.Contains(t, script, "--no-kernel) NO_KERNEL=1 ;;")
	assert.Contains(t, script, `"NetworkOnly": true,`)
	assert.Contains(t, script, `if ((NO_KERNEL)); then
    KERNEL_STATE="not installed (--no-kernel`)
	// The machine's existing forwarding keeps working until the panel has
	// adopted it: the --no-kernel path never reaches cleanup_legacy, the only
	// step that deletes forwarding tables and stops gost / the old agent.
	assert.Contains(t, script, `if ((NO_KERNEL)); then
    # The machine's own forwarding (legacy nftables tables, gost) keeps
    # working until the panel has adopted it: nothing is deleted or stopped.
    note "--no-kernel: the legacy forward runtime is left in place`)
	assert.Contains(t, script, `  else
    cleanup_legacy
  fi
  install_units`)
	assert.Equal(t, 1, strings.Count(script, "cleanup_legacy\n"), "cleanup_legacy is called once, only in the not --no-kernel branch")
	assert.NotContains(t, script, "\n  cleanup_legacy\n", "never called unconditionally")
	main := script[strings.Index(script, "\nmain() {"):]
	for _, call := range []string{"nft delete", "nft flush", "systemctl disable", "systemctl stop gost", "userdel"} {
		assert.NotContains(t, main[:strings.Index(main, "\n}\n")], call, "main itself deletes nothing")
	}
	// nftables.service and the host's rule file are never touched.
	for _, forbidden := range []string{"systemctl enable nftables", "systemctl start nftables", "systemctl reload nftables", "systemctl restart nftables", "nft -f", "> /etc/nftables.conf", ">/etc/nftables.conf"} {
		assert.NotContains(t, script, forbidden)
	}
}

func TestSettingsCommands(t *testing.T) {
	settings := Settings{
		ControlURL: "https://ctl.example.com:8443", GRPCTarget: "ctl.example.com:50051",
		AgentVersion: "v4.2.0", ControlVersion: "v4.2.0",
	}
	commands := settings.Commands("anixjoin_TOKEN")
	require.Len(t, commands, 3)
	assert.Equal(t, MirrorControl, commands[0].Mirror)
	assert.False(t, commands[0].Available, "no artifact_dir: the control mirror falls back")
	assert.Equal(t, "curl -fsSL https://ctl.example.com:8443/install.sh | sudo bash -s -- -u https://ctl.example.com:8443 -t anixjoin_TOKEN", commands[0].Command)
	assert.NotContains(t, commands[0].Command, "--mirror")
	assert.False(t, commands[1].Available)
	assert.True(t, strings.HasSuffix(commands[1].Command, "--mirror cn"))
	assert.True(t, commands[2].Available)
	assert.Contains(t, commands[2].Command, "https://github.com/AnixOps/anix-control/releases/download/v4.2.0/agent-install.sh")
	assert.True(t, strings.HasSuffix(commands[2].Command, "--mirror github"))
	assert.Contains(t, commands[2].Command, "-u https://ctl.example.com:8443 -t anixjoin_TOKEN")
	assert.Equal(t, "sudo anix-agent uninstall", UninstallCommand)
}

func writeRelease(t *testing.T, dir, tag string, assets map[string]string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, tag), 0o755))
	for asset, dgst := range assets {
		require.NoError(t, os.WriteFile(filepath.Join(dir, tag, asset), []byte("zip"), 0o644))
		if dgst != "" {
			require.NoError(t, os.WriteFile(filepath.Join(dir, tag, asset+".dgst"), []byte(dgst), 0o644))
		}
	}
}

func TestMetadataAndEnv(t *testing.T) {
	digestA := strings.Repeat("a", 64)
	digestB := strings.Repeat("B", 64)
	dir := t.TempDir()
	settings := Settings{
		ControlURL: "https://ctl.example.com", GRPCTarget: "ctl.example.com:50051", AgentVersion: "v4.2.0",
		ArtifactDir: dir, CNMirrorURL: "https://mirror.example.cn/anix-agent/",
	}

	// One asset without its digest: Control does not claim the release.
	writeRelease(t, dir, "v4.2.0", map[string]string{
		"anix-agent-linux-64.zip":        "MD5= 00\nSHA2-256= " + digestA + "\n",
		"anix-agent-linux-arm64-v8a.zip": "",
	})
	metadata := settings.Metadata()
	assert.NotContains(t, metadata.Sources, MirrorControl)
	assert.Empty(t, metadata.SHA256)
	assert.Equal(t, "https://mirror.example.cn/anix-agent", metadata.Sources[MirrorCN])

	require.NoError(t, os.WriteFile(filepath.Join(dir, "v4.2.0", "anix-agent-linux-arm64-v8a.zip.dgst"),
		[]byte("SHA256(anix-agent-linux-arm64-v8a.zip)= "+digestB+"\n"), 0o644))
	metadata = settings.Metadata()
	assert.Equal(t, "https://ctl.example.com/install/agent", metadata.Sources[MirrorControl])
	assert.Equal(t, map[string]string{"anix-agent-linux-64.zip": digestA, "anix-agent-linux-arm64-v8a.zip": strings.ToLower(digestB)}, metadata.SHA256)

	env, err := metadata.Env()
	require.NoError(t, err)
	assert.Equal(t, "format 1\n"+
		"agent_version v4.2.0\n"+
		"grpc_target ctl.example.com:50051\n"+
		"asset amd64 anix-agent-linux-64.zip\n"+
		"asset arm64 anix-agent-linux-arm64-v8a.zip\n"+
		"source control https://ctl.example.com/install/agent\n"+
		"source cn https://mirror.example.cn/anix-agent\n"+
		"source github https://github.com/AnixOps/anix-agent/releases/download\n"+
		"sha256 anix-agent-linux-64.zip "+digestA+"\n"+
		"sha256 anix-agent-linux-arm64-v8a.zip "+strings.ToLower(digestB)+"\n", env)

	// A kernel release Control can serve is offered to the installer.
	writeKernelRelease(t, dir, "0.1.0-alpha.9")
	metadata = settings.Metadata()
	assert.Equal(t, "0.1.0-alpha.9", metadata.KernelVersion)
	env, err = metadata.Env()
	require.NoError(t, err)
	assert.Contains(t, env, "\nkernel anx-node 0.1.0-alpha.9\n")
	// Not over plain http: nodes download it from Control over https.
	plain := settings
	plain.ControlURL = "http://ctl.example.com"
	assert.Empty(t, plain.Metadata().KernelVersion)

	for name, broken := range map[string]Metadata{
		"kernel":  {AgentVersion: "v4.2.0", Sources: map[string]string{}, KernelVersion: "latest"},
		"version": {AgentVersion: "latest", Sources: map[string]string{}},
		"source":  {AgentVersion: "v4.2.0", Sources: map[string]string{MirrorCN: "ftp://x"}},
		"unsafe":  {AgentVersion: "v4.2.0", GRPCTarget: "a b:1", Sources: map[string]string{}},
		"digest":  {AgentVersion: "v4.2.0", Sources: map[string]string{}, SHA256: map[string]string{"anix-agent-linux-64.zip": "zz"}},
	} {
		_, err := broken.Env()
		assert.Error(t, err, name)
	}
}

func TestParseDigest(t *testing.T) {
	digest := strings.Repeat("c", 64)
	for input, ok := range map[string]bool{
		"SHA2-256= " + digest:                 true,
		"SHA256= " + digest:                   true,
		"SHA256(./anix-agent.zip)= " + digest: true,
		"MD5= " + strings.Repeat("c", 32):     false,
		"SHA512= " + strings.Repeat("c", 128): false,
		digest + "  anix-agent-linux-64.zip":  false,
	} {
		got, found := ParseDigest([]byte(input))
		assert.Equal(t, ok, found, input)
		if ok {
			assert.Equal(t, digest, got)
		}
	}
}

func TestArtifactPath(t *testing.T) {
	path, err := ArtifactPath("/srv/agent", "v4.2.0", "anix-agent-linux-64.zip.dgst")
	require.NoError(t, err)
	assert.Equal(t, "/srv/agent/v4.2.0/anix-agent-linux-64.zip.dgst", path)
	for _, bad := range [][3]string{
		{"", "v4.2.0", "anix-agent-linux-64.zip"},
		{"/srv/agent", "..", "anix-agent-linux-64.zip"},
		{"/srv/agent", "v4.2.0", "../../etc/passwd"},
		{"/srv/agent", "v4.2.0", "anix-agent-linux-64.zip/.."},
		{"/srv/agent", "latest", "anix-agent-linux-64.zip"},
		{"/srv/agent", "v4.2.0", "config.json"},
	} {
		_, err := ArtifactPath(bad[0], bad[1], bad[2])
		assert.Error(t, err, bad)
	}
}

func TestValidNode(t *testing.T) {
	for node, ok := range map[string]bool{
		"forward-41": true, "proxy-1": true, "proxy-0": false, "module-1": false, "forward-": false, "forward-41 x": false,
	} {
		assert.Equal(t, ok, ValidNode(node), node)
	}
}

func TestScriptIsEmbeddedVerbatim(t *testing.T) {
	data, err := os.ReadFile("install.sh")
	require.NoError(t, err)
	assert.True(t, bytes.Equal(data, Script))
	assert.True(t, bytes.HasPrefix(Script, []byte("#!/usr/bin/env bash\n")))
}

// The release job signs with `openssl pkeyutl -sign -rawin` (as
// packages/shared/build_package.py does); Control must accept that format.
func TestVerifySignatureAcceptsOpenSSLSignatures(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl is not installed")
	}
	if help, _ := exec.Command("openssl", "pkeyutl", "-help").CombinedOutput(); !strings.Contains(string(help), "-rawin") {
		t.Skip("this OpenSSL cannot sign raw Ed25519 input")
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "key.pem")
	script := filepath.Join(dir, "agent-install.sh")
	signature := filepath.Join(dir, "signature.bin")
	require.NoError(t, os.WriteFile(script, Script, 0o600))
	run := func(args ...string) []byte {
		output, err := exec.Command("openssl", args...).Output() // #nosec G204 -- fixed test arguments.
		require.NoError(t, err, args)
		return output
	}
	run("genpkey", "-algorithm", "ED25519", "-out", key)
	der := run("pkey", "-in", key, "-pubout", "-outform", "DER")
	public := base64.StdEncoding.EncodeToString(der[len(der)-ed25519.PublicKeySize:])
	run("pkeyutl", "-sign", "-inkey", key, "-rawin", "-in", script, "-out", signature)
	raw, err := os.ReadFile(signature)
	require.NoError(t, err)
	require.NoError(t, VerifySignature(Script, []byte(base64.StdEncoding.EncodeToString(raw)+"\n"), public))
}

func TestDevBuildTags(t *testing.T) {
	for _, tag := range []string{"v5.0.0-rc.15.dev.42", "v5.0.1-alpha.0.dev.3"} {
		assert.True(t, ReleaseTagPattern.MatchString(tag), tag)
		assert.True(t, IsDevBuild(tag), tag)
		assert.Equal(t, ControlReleaseBase, GitHubAgentBase(tag), tag)
	}
	for _, tag := range []string{"v5.0.0-rc.15", "v5.0.0"} {
		assert.False(t, IsDevBuild(tag), tag)
		assert.Equal(t, AgentReleaseBase, GitHubAgentBase(tag), tag)
	}
	for _, tag := range []string{"v5.0.0.dev.1", "v5.0.0-rc.dev.1", "v5.0.0-rc.15.dev", "v5.0.0-rc.15-dev.1"} {
		assert.False(t, ReleaseTagPattern.MatchString(tag), tag)
		assert.False(t, IsDevBuild(tag), tag)
	}
	metadata := Settings{AgentVersion: "v5.0.0-rc.15.dev.42"}.Metadata()
	assert.Equal(t, ControlReleaseBase, metadata.Sources[MirrorGitHub])
}

func TestHotfixTags(t *testing.T) {
	for _, tag := range []string{"v5.0.0-rc.25.hf.1", "v5.1.0-beta.2.hf.12"} {
		assert.True(t, ReleaseTagPattern.MatchString(tag), tag)
		assert.True(t, IsHotfix(tag), tag)
		assert.False(t, IsDevBuild(tag), tag)
		assert.Equal(t, ControlReleaseBase, GitHubAgentBase(tag), tag)
	}
	for _, tag := range []string{"v5.0.0-rc.25", "v5.0.0-rc.25.dev.3"} {
		assert.False(t, IsHotfix(tag), tag)
	}
	for _, tag := range []string{"v5.0.0.hf.1", "v5.0.0-rc.hf.1", "v5.0.0-rc.25.hf", "v5.0.0-rc.25.hf.1.dev.2"} {
		assert.False(t, ReleaseTagPattern.MatchString(tag), tag)
		assert.False(t, IsHotfix(tag), tag)
	}
}
