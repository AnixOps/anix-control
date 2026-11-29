// Package meshsecrettest gives tests a key-encryption key for the sealed
// mesh network keys (internal/meshsecret).
package meshsecrettest

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"golang.org/x/crypto/chacha20poly1305"
)

// KEK is the key Use installs by default: 32 bytes of 7, standard base64.
var KEK = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))

// Other is a second key, for tests of a wrong or a new root key.
var Other = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32))

// Use makes meshsecret.KEK answer kek (KEK without an argument, "" for no
// key) until the test ends.
func Use(t testing.TB, kek ...string) {
	t.Helper()
	value := KEK
	if len(kek) > 0 {
		value = kek[0]
	}
	before := meshsecret.KEK
	meshsecret.KEK = func() string { return value }
	t.Cleanup(func() { meshsecret.KEK = before })
}

// SealOldAAD seals plain in the form the releases before migration 0062
// wrote: "v1:<kek_id>:<base64>" with the additional data aad alone (no
// version, no kek_id). Only tests that start from a database of such a
// release use it; nothing at runtime opens the form.
func SealOldAAD(t testing.TB, kek, label, aad, plain string) string {
	t.Helper()
	key, err := rootkey.ParseKEK(kek)
	if err != nil {
		t.Fatalf("meshsecrettest: the root key does not parse: %v", err)
	}
	derived := key.Derive(label)
	defer clear(derived)
	aead, err := chacha20poly1305.NewX(derived)
	if err != nil {
		t.Fatalf("meshsecrettest: %v", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("meshsecrettest: %v", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plain), []byte(aad))
	return meshsecret.Version + ":" + key.KEKID() + ":" + base64.StdEncoding.EncodeToString(sealed)
}

// Main runs a package's tests with KEK installed as the key-encryption key
// (a TestMain: os.Exit(meshsecrettest.Main(m))). The configuration hashes an
// Agent reports are stored as a MAC under the root key, which the server sets
// before it serves; tests of that path need one too. A test that wants no
// key, or another, calls Use.
func Main(m *testing.M) int {
	before := meshsecret.KEK
	meshsecret.KEK = func() string { return KEK }
	defer func() { meshsecret.KEK = before }()
	return m.Run()
}
