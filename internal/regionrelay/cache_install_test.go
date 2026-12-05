package regionrelay

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInstallerVerifiesTheCachedReleaseDuringAnOriginOutage(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Agent installer runs on Linux")
	}

	const version = "v5.1.0"
	const asset = "anix-agent-linux-64.zip"
	const agent = "synthetic Agent release"
	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	entry, err := zipWriter.Create("anix-agent")
	require.NoError(t, err)
	_, err = io.WriteString(entry, agent)
	require.NoError(t, err)
	require.NoError(t, zipWriter.Close())
	digest := sumOf(archive.String())

	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, wrongKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	artifactPath := "/" + version + "/" + asset
	signatures := map[string]string{
		"/valid" + artifactPath + ".sig": base64.StdEncoding.EncodeToString(ed25519.Sign(private, archive.Bytes())),
		"/wrong" + artifactPath + ".sig": base64.StdEncoding.EncodeToString(ed25519.Sign(wrongKey, archive.Bytes())),
	}
	var originRequests, mirrorFallbacks atomic.Int32
	var originUnavailable atomic.Bool
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originRequests.Add(1)
		if originUnavailable.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/releases"+artifactPath {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(archive.Bytes())
	}))
	t.Cleanup(origin.Close)
	// The mirror can still serve detached signatures during a package origin outage.
	mirror := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if signature, ok := signatures[r.URL.Path]; ok {
			_, _ = io.WriteString(w, signature)
			return
		}
		mirrorFallbacks.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(mirror.Close)

	work := t.TempDir()
	certFile := filepath.Join(work, "cache.pem")
	keyFile := filepath.Join(work, "cache-key.pem")
	cert := origin.Certificate()
	keyDER, err := x509.MarshalPKCS8PrivateKey(origin.TLS.Certificates[0].PrivateKey)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))
	base := origin.URL + "/releases"
	relay, err := Start(&Config{Cache: &CacheConfig{
		Listen: "127.0.0.1:0", TLSCertFile: certFile, TLSKeyFile: keyFile,
		Dir: filepath.Join(work, "cache"), Origins: []string{base + "/"}, AllowPrivateOrigins: true,
		MaxBytes: 1 << 20, MaxObjectBytes: 1 << 20, MaxFetches: 1, FetchTimeout: 5 * time.Second,
	}}, quietLogger())
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	cache := relay.cache.Handler.(*Cache)
	cache.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- relay.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		require.NoError(t, <-stopped)
	})

	cacheURL := "https://" + relay.CacheAddr().String()
	contentURL := cacheURL + CachePathPrefix + digest
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		Timeout:   10 * time.Second,
	}
	t.Cleanup(client.CloseIdleConnections)
	read := func(address string) []byte {
		t.Helper()
		response, err := client.Get(address)
		require.NoError(t, err)
		data, err := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		require.NoError(t, err)
		require.NoError(t, closeErr)
		require.Equal(t, http.StatusOK, response.StatusCode)
		return data
	}
	require.Equal(t, archive.Bytes(), read(contentURL+"?"+CacheSourceParam+"="+url.QueryEscape(base+artifactPath)))
	require.EqualValues(t, 1, originRequests.Load())
	originUnavailable.Store(true)
	require.Equal(t, archive.Bytes(), read(contentURL))

	for _, mode := range []string{"valid", "wrong"} {
		t.Run(mode+" signature", func(t *testing.T) {
			stage := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			// Exercise real downloads, verification and unpacking in staging.
			command := exec.CommandContext(ctx, "bash", "-c", `
source "$1"
TMP_DIR="$2"
ASSET="$3"
META_VERSION="$4"
META_SHA256["${ASSET}"]="$5"
META_SOURCE[github]="$6"
SOURCE="$7"
CACHES=("$8")
download_agent
`, "_", "../agentinstall/install.sh", stage, asset, version, digest, base, mirror.URL+"/"+mode, cacheURL) // #nosec G204 -- fixture paths and loopback URLs.
			command.Env = append(os.Environ(),
				"BASH_ENV=", "ANIX_INSTALL_ROOT="+stage,
				"ANIX_INSTALL_PUBLIC_KEY="+base64.StdEncoding.EncodeToString(public),
				"CURL_HOME="+stage, "CURL_CA_BUNDLE="+certFile, "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1")
			output, err := command.CombinedOutput()
			stagedAgent := filepath.Join(stage, "agent", "anix-agent")
			if mode == "wrong" {
				require.Error(t, err, "%s", output)
				require.Contains(t, string(output), "the release signature of "+asset+" does not verify")
				require.NoFileExists(t, stagedAgent)
				return
			}
			require.NoError(t, err, "%s", output)
			require.Contains(t, string(output), "Release signature of "+asset+" verified")
			data, err := os.ReadFile(stagedAgent)
			require.NoError(t, err)
			require.Equal(t, agent, string(data))
		})
	}

	require.EqualValues(t, 1, originRequests.Load(), "warm cache must not fetch the origin again")
	require.Zero(t, mirrorFallbacks.Load(), "installer must not fetch the package from the signature mirror")
}
