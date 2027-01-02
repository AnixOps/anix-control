package wire

import (
	"cmp"
	"net/netip"
)

// privateRanges is the allowlist of §2.4. minimum is the shortest length a
// prefix inside a range may have: the whole shared block is refused (§2.2
// rule 8).
var privateRanges = []struct {
	block   netip.Prefix
	minimum int
}{
	{netip.MustParsePrefix("10.0.0.0/8"), 8},
	{netip.MustParsePrefix("172.16.0.0/12"), 12},
	{netip.MustParsePrefix("192.168.0.0/16"), 16},
	{sharedBlock, 11},
	{netip.MustParsePrefix("fc00::/7"), 7},
}

var sharedBlock = netip.MustParsePrefix("100.64.0.0/10")

// validPrefix reports a canonical prefix inside the private allowlist.
func validPrefix(p netip.Prefix) bool {
	if !p.IsValid() || p.Addr().Is4In6() || p != p.Masked() {
		return false
	}
	for _, r := range privateRanges {
		if r.block.Contains(p.Addr()) {
			return p.Bits() >= r.minimum
		}
	}
	return false
}

// privateAddress reports whether the allowlist covers an address.
func privateAddress(a netip.Addr) bool {
	for _, r := range privateRanges {
		if r.block.Contains(a) {
			return true
		}
	}
	return false
}

// ComparePrefix is the canonical order of prefix lists: family, address,
// length (§2.2 rule 3).
func ComparePrefix(a, b netip.Prefix) int {
	return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
}

// checkPrefixes validates a counted, strictly ascending prefix list.
func checkPrefixes(list []netip.Prefix, limit int) bool {
	if len(list) > limit {
		return false
	}
	for _, p := range list {
		if !validPrefix(p) {
			return false
		}
	}
	return strictlyAscending(list, ComparePrefix)
}

// containsPrefix reports whether one prefix of the list covers all of p.
func containsPrefix(list []netip.Prefix, p netip.Prefix) bool {
	for _, parent := range list {
		if parent.Bits() <= p.Bits() && parent.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func containsAddr(list []netip.Prefix, a netip.Addr) bool {
	return containsPrefix(list, netip.PrefixFrom(a, a.BitLen()))
}

// addr16 lays an address out in 16 bytes, IPv4 in the first four.
func addr16(a netip.Addr) (family byte, out [16]byte) {
	if a.Is4() {
		v := a.As4()
		copy(out[:], v[:])
		return 4, out
	}
	return 6, a.As16()
}

func appendPrefix(b []byte, p netip.Prefix) []byte {
	family, address := addr16(p.Addr())
	return append(append(b, family, count8(p.Bits())), address[:]...)
}

func appendPrefixes(b []byte, list []netip.Prefix) []byte {
	b = append(b, count8(len(list)))
	for _, p := range list {
		b = appendPrefix(b, p)
	}
	return b
}
