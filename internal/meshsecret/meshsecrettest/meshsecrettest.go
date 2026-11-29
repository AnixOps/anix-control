// Package meshsecrettest gives tests a key-encryption key for the sealed
// mesh network keys (internal/meshsecret).
package meshsecrettest

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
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
