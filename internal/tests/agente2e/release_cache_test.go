package agente2e

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/agentinstall"
	"github.com/AnixOps/anix-control/v5/internal/regionrelay"
	"github.com/stretchr/testify/require"
)

// releaseCache serves the real Control download routes behind an HTTPS edge.
// The edge can fail package requests without interrupting the upgrade worker,
// the agent stream, or other Control routes. The cache is an anix-relay process.
type releaseCache struct {
	originURL  string
	grpcAddr   string
	cacheURL   string
	client     *http.Client
	relay      *process
	outage     atomic.Bool
	originGets atomic.Int64
}

func (s *suite) startReleaseCache(t *testing.T) *releaseCache {
	t.Helper()
	c := &releaseCache{}
	cert, err := tls.LoadX509KeyPair(s.keys.ServerCertFile, s.keys.ServerKeyFile)
	require.NoError(t, err)
	ca, err := os.ReadFile(s.keys.ServerCAFile)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(ca))
	c.client = &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		Timeout:   15 * time.Second,
	}
	t.Cleanup(c.client.CloseIdleConnections)

	controlURL, err := url.Parse(s.control.URL())
	require.NoError(t, err)
	proxy := &httputil.ReverseProxy{Rewrite: func(request *httputil.ProxyRequest) {
		request.SetURL(controlURL)
		request.SetXForwarded()
	}}
	controlTransport := &http.Transport{}
	proxy.Transport = controlTransport
	t.Cleanup(controlTransport.CloseIdleConnections)
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/install/agent/") && strings.HasSuffix(r.URL.Path, ".zip") {
			c.originGets.Add(1)
			if c.outage.Load() {
				http.Error(w, "fixture package origin unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	origin.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	origin.StartTLS()
	t.Cleanup(origin.Close)
	c.originURL = origin.URL

	dir := t.TempDir()
	binary := filepath.Join(dir, "anix-relay")
	goBuild(t, "go", s.bins.ControlRoot, binary, buildEnv(), "./cmd/anix-relay")
	address := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	c.grpcAddr = fmt.Sprintf("127.0.0.1:%d", freePort(t))
	config := fmt.Sprintf(`forwards:
  - name: agent-control
    listen: %s
    upstreams: [%s]
cache:
  listen: %s
  tls_cert_file: %s
  tls_key_file: %s
  dir: %s
  origins: [%s]
  redirect_hosts: []
  allow_private_origins: true
  allowed_sources: ["127.0.0.1"]
  fetch_timeout: 10s
`, quoted(c.grpcAddr), quoted(s.control.GRPCAddr()), quoted(address), quoted(s.keys.ServerCertFile), quoted(s.keys.ServerKeyFile),
		quoted(filepath.Join(dir, "cache")), quoted(c.originURL+"/install/agent/"))
	configPath := filepath.Join(dir, "relay.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(config), 0o600))
	c.relay = newProcess("release-cache", binary, dir, filepath.Join(s.logDir, "release-cache.log"),
		append(os.Environ(), "SSL_CERT_FILE="+s.keys.ServerCAFile, "SSL_CERT_DIR=/nonexistent"), "-config", configPath)
	t.Cleanup(func() { c.relay.Stop(t, 10*time.Second) })
	c.relay.Start(t)
	eventually(t, 10*time.Second, func() (bool, string) {
		conn, err := net.DialTimeout("tcp", address, time.Second)
		if err != nil {
			return false, err.Error()
		}
		_ = conn.Close()
		return true, ""
	}, c.relay)
	c.cacheURL = "https://" + address
	return c
}

// stageSignedAgentRelease accepts per-architecture ZIP bytes so a successor
// binary can use the same fixture. Control's own campaign verifier supplies the
// URL, digest and detached signature used to warm the cache and dispatch work.
func (s *suite) stageSignedAgentRelease(t *testing.T, tag, originURL string, archives map[string][]byte) []agentcontrol.UpgradeArtifact {
	t.Helper()
	writeSigned := func(name string, data []byte) {
		path, err := agentinstall.ReleaseFilePath(s.control.artifactDir, tag, name)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, data, 0o600))
		sigPath, err := agentinstall.ReleaseFilePath(s.control.artifactDir, tag, name+".sig")
		require.NoError(t, err)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(s.keys.SigningKey, data))
		require.NoError(t, os.WriteFile(sigPath, []byte(sig+"\n"), 0o600))
	}
	var sums strings.Builder
	for arch, asset := range agentinstall.Assets {
		data := archives[arch]
		require.NotEmpty(t, data, "missing %s fixture archive", arch)
		writeSigned(asset, data)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), asset)
	}
	writeSigned(agentinstall.SumsAssetName, []byte(sums.String()))
	artifacts, err := agentinstall.UpgradeArtifacts(s.control.artifactDir, tag, s.keys.SigningPublicKey, originURL)
	require.NoError(t, err)
	return artifacts
}

func (c *releaseCache) cachedArtifact(t *testing.T, artifact agentcontrol.UpgradeArtifact, result string) {
	t.Helper()
	cachePath := regionrelay.CachePathPrefix + artifact.SHA256 + "?" + regionrelay.CacheSourceParam + "=" + url.QueryEscape(artifact.URL)
	mark := c.relay.Mark()
	response, err := c.client.Get(c.cacheURL + cachePath)
	require.NoError(t, err, "%s", c.relay.Tail())
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusOK, response.StatusCode, "%s", c.relay.Tail())
	require.Equal(t, `"sha256:`+artifact.SHA256+`"`, response.Header.Get("ETag"))
	digest := sha256.New()
	size, err := io.Copy(digest, response.Body)
	require.NoError(t, err)
	require.Equal(t, artifact.Size, size)
	require.Equal(t, artifact.SHA256, fmt.Sprintf("%x", digest.Sum(nil)))
	c.waitServed(t, mark, artifact.SHA256, result)
}

func (c *releaseCache) waitServed(t *testing.T, mark int, digest, result string) {
	t.Helper()
	eventually(t, 5*time.Second, func() (bool, string) {
		for _, line := range strings.Split(c.relay.OutputSince(mark), "\n") {
			if strings.Contains(line, `"msg":"served"`) && strings.Contains(line, `"sha256":"`+digest+`"`) &&
				strings.Contains(line, `"result":"`+result+`"`) {
				return true, ""
			}
		}
		return false, "relay has not recorded a " + result + " for " + digest
	}, c.relay)
}

func (s *suite) scenarioSignedReleaseCache(t *testing.T) string {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		s.skip(t, "the signed Agent build fixtures run on GitHub Actions")
	}
	build := s.buildUpgradeAgents(t)
	c := s.startReleaseCache(t)
	artifacts := s.stageSignedAgentRelease(t, agentUpgradeE2EVersion, c.originURL, build.archives)
	for _, artifact := range artifacts {
		if artifact.Arch != runtime.GOARCH {
			continue
		}
		require.Equal(t, int64(0), c.originGets.Load())
		c.cachedArtifact(t, artifact, "miss")
		require.Equal(t, int64(1), c.originGets.Load())

		c.outage.Store(true)
		response, err := c.client.Get(artifact.URL)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
		require.Equal(t, int64(2), c.originGets.Load())

		s.control.Login(t)
		session, units := s.startUpgradePrimary(t, build, c)
		mark := c.relay.Mark()
		campaign := s.startUpgradeCampaign(t, c, artifact)
		staged := s.waitUpgradeHandOff(t, build.staging, session, campaign, artifact)
		c.waitServed(t, mark, artifact.SHA256, "hit")
		require.Equal(t, int64(2), c.originGets.Load(), "the Agent's relay hit must not retry the package origin")
		s.checkUpgradeArtifactTrust(t, build.primary, campaign, staged)
		successor := s.finishSystemdUpgrade(t, units, session, campaign, staged.operationID)
		if build.root {
			checkRootInstalledBinary(t, units, build)
		}
		require.Equal(t, int64(2), c.originGets.Load(), "the package origin stays unavailable through campaign completion")
		return fmt.Sprintf("campaign %s succeeded, operation %s, mTLS sessions %s -> %s with certificate %s: Agent staged %s SHA-256 %s from relay during origin 503, systemd restarted it at %s",
			campaign, staged.operationID, session.SessionID, successor.SessionID, session.Certificate.Serial, artifact.Asset, artifact.SHA256, agentUpgradeE2EVersion)
	}
	t.Fatalf("fixture release has no artifact for %s", runtime.GOARCH)
	return ""
}
