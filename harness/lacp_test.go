// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

// Compare decoded numbers as well as the canonical encoding. A symmetric
// endian mistake in both directions would survive a byte-only round trip.
func checkLACP(t *testing.T, c *Client, state Response) {
	t.Helper()
	check := func(p []byte) {
		t.Helper()
		var request encoder
		request.octet(40)
		request.short(uint16(len(p)))
		request.buf = append(request.buf, p...)
		accept := len(p) == 110 && p[0] == 1 && p[1] == 1
		want := rstpHeader(state, accept)
		if accept {
			var canonical [110]byte
			canonical[0], canonical[1] = 1, 1
			for i, off := range []int{2, 22} {
				canonical[off], canonical[off+1] = byte(i+1), 20
				data := p[off+2 : off+17]
				copy(canonical[off+2:], data)
				want.wide(binary.BigEndian.Uint64(data))
				for _, j := range []int{8, 10, 12} {
					want.wide(uint64(binary.BigEndian.Uint16(data[j:])))
				}
				want.wide(uint64(data[14]))
			}
			canonical[42], canonical[43] = 3, 16
			copy(canonical[44:46], p[44:46])
			want.wide(uint64(binary.BigEndian.Uint16(p[44:46])))
			want.buf = append(want.buf, canonical[:]...)
		}
		checkRSTPReply(t, c, request.buf, want.buf)
	}

	var packet [110]byte
	packet[0], packet[1] = 1, 1
	for i := 2; i < len(packet); i++ {
		packet[i] = byte(17*i + 3)
	}
	for i := range packet {
		check(packet[:i])
	}
	check(append(packet[:], 0))
	check(append(packet[:], make([]byte, 4096-len(packet))...))
	sweeps := 0
	for i := range packet {
		for value := range 256 {
			p := packet
			p[i] = byte(value)
			check(p[:])
			sweeps++
		}
	}
	for _, fill := range []byte{0, 255} {
		for i := 2; i < len(packet); i++ {
			packet[i] = fill
		}
		check(packet[:])
	}
	t.Logf("LACP v1 checked %d truncations, two oversized payloads and %d single-byte cases", len(packet), sweeps)
}
