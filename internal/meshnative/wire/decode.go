package wire

import (
	"encoding/binary"
	"net/netip"
)

// reader consumes fields; any short read marks it failed.
type reader struct {
	data   []byte
	failed bool
}

func (r *reader) take(n int) []byte {
	if r.failed || n > len(r.data) {
		r.failed = true
		return make([]byte, n)
	}
	field := r.data[:n]
	r.data = r.data[n:]
	return field
}

func (r *reader) u8() uint8       { return r.take(1)[0] }
func (r *reader) u16() uint16     { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32     { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *reader) u64() uint64     { return binary.LittleEndian.Uint64(r.take(8)) }
func (r *reader) counted() string { return string(r.take(int(r.u8()))) }

func (r *reader) prefixes() []netip.Prefix {
	var list []netip.Prefix
	for range int(r.u8()) {
		family, bits := r.u8(), r.u8()
		raw := [16]byte(r.take(16))
		var address netip.Addr
		switch {
		case family == 4 && [12]byte(raw[4:]) == [12]byte{}:
			address = netip.AddrFrom4([4]byte(raw[:4]))
		case family == 6:
			address = netip.AddrFrom16(raw)
		default:
			r.failed = true
		}
		// An overlong length yields an invalid prefix, which Validate refuses.
		list = append(list, netip.PrefixFrom(address, int(bits)))
	}
	return list
}

// DecodeCertificate parses a certificate and applies every rule of §2.2 that
// needs neither the CA key nor a clock.
func DecodeCertificate(wire []byte) (*Certificate, error) {
	if len(wire) < minCertLen || len(wire) > maxCertLen {
		return nil, certificateError("length")
	}
	r := &reader{data: wire[:len(wire)-signatureLen]}
	version := r.u8()
	c := &Certificate{CAKeyID: r.u8()}
	if version != certVersion || int(r.u16()) != len(wire)-signatureLen-4 {
		return nil, certificateError("header")
	}
	c.NetworkID = [16]byte(r.take(16))
	c.NodeID = r.u32()
	c.InstanceID = r.counted()
	c.StaticPublic = [32]byte(r.take(32))
	c.SignPublic = [32]byte(r.take(32))
	c.Region = r.counted()
	c.Role = r.u8()
	for range int(r.u8()) {
		c.Groups = append(c.Groups, r.u16())
	}
	c.AllowedSources = r.prefixes()
	c.Advertise = r.prefixes()
	c.Caps = r.u32()
	if v4 := netip.AddrFrom4([4]byte(r.take(4))); !v4.IsUnspecified() {
		c.VAddr4 = v4
	}
	if v6 := netip.AddrFrom16([16]byte(r.take(16))); !v6.IsUnspecified() {
		c.VAddr6 = v6
	}
	c.NotBefore = r.u64()
	c.NotAfter = r.u64()
	c.Generation = r.u32()
	if r.failed || len(r.data) != 0 {
		return nil, certificateError("encoding")
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}
