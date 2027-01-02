package wire

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The kernel vectors derive every key from a public fictional label, and use a
// fixed time base (tests/vectors/reference.py and graph_reference.py).
const vectorStart = 1_700_000_000

func vectorKey(label string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("mesh-native fictional test vector " + label))
	return ed25519.NewKeyFromSeed(seed[:])
}

func vectorPublic(label string) [32]byte {
	return [32]byte(vectorKey(label).Public().(ed25519.PublicKey))
}

func little32(v *big.Int) (out [32]byte) {
	v.FillBytes(out[:])
	slices.Reverse(out[:])
	return out
}

func small32(v int64) [32]byte { return little32(big.NewInt(v)) }

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

func rows(t *testing.T, name string) [][]string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	var out [][]string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if !strings.HasPrefix(line, "#") {
			out = append(out, strings.Split(line, "\t"))
		}
	}
	return out
}
