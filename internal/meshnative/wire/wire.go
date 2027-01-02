// Package wire is the panel side of the byte formats of the native mesh
// protocol: node certificates, the signed network graph (manifest and pages)
// and enrollment requests. The protocol specification is
// docs/protocols/mesh-native.md in the kernel repository; the section numbers
// in this package refer to it.
//
// Every encoding is deterministic. Set-like lists must already be in their
// canonical (strictly ascending) order: the encoder refuses other input and
// never reorders it. The package holds no state and reads no clock.
//
// The fixtures under testdata are the kernel's own vectors
// (crates/mesh-native-graph/tests/vectors); the tests reproduce their accepted
// certificates and graphs byte for byte.
package wire

import (
	"encoding/binary"
	"math"

	"golang.org/x/crypto/blake2s"
)

// labelPrefix starts every domain separation label; a zero byte ends it.
const labelPrefix = "mesh-native/1 "

// domain returns the label, its terminating zero byte and the parts.
func domain(label string, parts ...[]byte) []byte {
	out := append([]byte(labelPrefix+label), 0)
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

// digest is BLAKE2s-256 over a domain separated message.
func digest(label string, parts ...[]byte) [32]byte {
	return blake2s.Sum256(domain(label, parts...))
}

func le16(b []byte, v uint16) []byte { return binary.LittleEndian.AppendUint16(b, v) }
func le32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
func le64(b []byte, v uint64) []byte { return binary.LittleEndian.AppendUint64(b, v) }

// count8, count16 and count32 convert a length or count to its wire width.
// Validation bounds every one of them before anything is encoded, so a value
// out of range is a programming error: they panic rather than truncate.
func count8(n int) byte {
	if n < 0 || n > math.MaxUint8 {
		panic("wire: count exceeds a byte")
	}
	return byte(n)
}

func count16(n int) uint16 {
	if n < 0 || n > math.MaxUint16 {
		panic("wire: count exceeds 16 bits")
	}
	return uint16(n)
}

func count32(n int) uint32 {
	if n < 0 || uint64(n) > math.MaxUint32 {
		panic("wire: count exceeds 32 bits")
	}
	return uint32(n)
}

// appendCounted appends a one byte length and the value.
func appendCounted(b []byte, value string) []byte {
	return append(append(b, count8(len(value))), value...)
}

// isRegionCode reports a region code of §2.2: 1 to 16 bytes of [a-z0-9-].
func isRegionCode(code string) bool {
	return len(code) >= 1 && len(code) <= 16 && isLabelBytes(code)
}

// isHostLabel reports a normalized host label: 0 to 63 bytes of [a-z0-9-]
// without a hyphen at either end.
func isHostLabel(label string) bool {
	if label == "" {
		return true
	}
	return len(label) <= 63 && isLabelBytes(label) && label[0] != '-' && label[len(label)-1] != '-'
}

func isLabelBytes(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// strictlyAscending reports whether every element orders before the next.
func strictlyAscending[T any](list []T, compare func(a, b T) int) bool {
	for i := 1; i < len(list); i++ {
		if compare(list[i-1], list[i]) >= 0 {
			return false
		}
	}
	return true
}
