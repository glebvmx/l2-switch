// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

// Walk the declared TLVs rather than assuming the offsets used by Rattle.
func mandatoryLLDP(p []byte) (chassis, port []byte, ttl uint16, ok bool) {
	for _, kind := range []uint16{1, 2, 3, 0} {
		if len(p) < 2 {
			return nil, nil, 0, false
		}
		header := binary.BigEndian.Uint16(p)
		p = p[2:]
		n := int(header & 0x1ff)
		if header>>9 != kind || n > len(p) {
			return nil, nil, 0, false
		}
		value := p[:n]
		p = p[n:]
		switch kind {
		case 1, 2:
			if n != 7 || kind == 1 && value[0] != 4 || kind == 2 && value[0] != 3 {
				return nil, nil, 0, false
			}
			if kind == 1 {
				chassis = value[1:]
			} else {
				port = value[1:]
			}
		case 3:
			if n != 2 {
				return nil, nil, 0, false
			}
			ttl = binary.BigEndian.Uint16(value)
		case 0:
			if n != 0 || len(p) != 0 {
				return nil, nil, 0, false
			}
		}
	}
	return chassis, port, ttl, true
}

func checkLLDP(t *testing.T, c *Client, state Response) {
	t.Helper()
	check := func(p []byte, valid bool) {
		t.Helper()
		chassis, port, ttl, ok := mandatoryLLDP(p)
		if ok != valid {
			t.Fatalf("LLDP oracle accepted=%t for %x", ok, p)
		}
		req := encoder{buf: []byte{59}}
		req.short(uint16(len(p)))
		req.buf = append(req.buf, p...)
		want := rstpHeader(state, ok)
		if ok {
			want.buf = append(want.buf, chassis...)
			want.buf = append(want.buf, port...)
			want.wide(uint64(ttl))
			// Each accepted payload has exactly one encoding.
			want.buf = append(want.buf, p...)
		}
		checkRSTPReply(t, c, req.buf, want.buf)
	}
	p := [24]byte{
		2, 7, 4, 2, 0, 0, 0, 0, 1,
		4, 7, 3, 2, 0, 0, 0, 0, 9,
		6, 2, 0x12, 0x34, 0, 0,
	}
	for i := range p {
		check(p[:i], false)
		for value := range 256 {
			q := p
			q[i] = byte(value)
			field := i >= 3 && i < 9 || i >= 12 && i < 18 || i == 20 || i == 21
			check(q[:], field || q == p)
		}
	}
	for _, ttl := range []uint16{0, 1, 255, 256, 65535} {
		q := p
		binary.BigEndian.PutUint16(q[20:], ttl)
		check(q[:], true)
	}
	check(append(p[:], 0), false)
	check(append(p[:], make([]byte, 22)...), false)
	// The largest legal envelope reaches the codec. One more byte
	// must fail framing even when all declared bytes are present.
	check(append(p[:], make([]byte, 4096-len(p))...), false)
	oversize := encoder{buf: []byte{59}}
	oversize.short(4097)
	checkRSTPReply(t, c, append(oversize.buf, make([]byte, 4097)...), []byte{2})
	swapped := p
	copy(swapped[:9], p[9:18])
	copy(swapped[9:18], p[:9])
	check(swapped[:], false)
	for _, extra := range [][]byte{p[:9], p[9:18], p[18:22], {10, 1, 'x'}, {0, 0}} {
		check(append(append(p[:22:22], extra...), 0, 0), false)
	}
	for _, bad := range [][]byte{{59}, {59, 0, 1}, {59, 0, 0, 0}} {
		checkRSTPReply(t, c, bad, []byte{2})
	}
	t.Log("LLDP checked mandatory MAC TLVs, 24 truncations, 6144 byte cases, TTL and framing")
}
