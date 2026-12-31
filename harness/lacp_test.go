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
	checkLACPFlags(t, c, state)
	checkLACPPartner(t, c, state)
	checkLACPRecord(t, c, state)
	checkLACPCurrent(t, c, state)
	checkLACPExpired(t, c, state)
	checkLACPDefaulted(t, c, state)
	checkLACPPort(t, c, state)
	checkLACPResume(t, c, state)
	checkLACPUpdates(t, c, state)
}

func checkLACPFlags(t *testing.T, c *Client, state Response) {
	t.Helper()
	var request [3 + 110]byte
	request[0], request[2] = 41, 110
	p := request[3:]
	p[0], p[1] = 1, 1
	p[2], p[3], p[22], p[23], p[42], p[43] = 1, 20, 2, 20, 3, 16
	pairs := 0
	for actor := range 256 {
		for partner := range 256 {
			p[18], p[38] = byte(actor), byte(partner)
			want := rstpHeader(state, true)
			for _, value := range []int{actor, partner} {
				for bit := range 8 {
					want.flag(value&(1<<bit) != 0)
				}
				want.octet(byte(value))
			}
			checkRSTPReply(t, c, request[:], want.buf)
			pairs++
		}
	}
	// A short record is malformed. A complete record with an unsupported
	// version or payload size must return only a negative header.
	checkRSTPReply(t, c, request[:len(request)-1], []byte{2})
	reject := rstpHeader(state, false)
	p[1] = 2
	checkRSTPReply(t, c, request[:], reject.buf)
	p[1], request[2] = 1, 109
	checkRSTPReply(t, c, request[:len(request)-1], reject.buf)
	t.Logf("LACP flags checked %d Actor and Partner state pairs and three invalid requests", pairs)
}
