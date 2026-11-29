package kernelnodeops

import (
	"os"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
)

// The configuration hashes an Agent reports are stored as a MAC under the
// root key (kernelnodeops.StoredHash); the tests run with a root key.
func TestMain(m *testing.M) { os.Exit(meshsecrettest.Main(m)) }
