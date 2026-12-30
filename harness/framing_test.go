// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"testing"
)

func checkFraming(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	request := func(frame []byte) []byte {
		var req encoder
		req.octet(17)
		req.short(uint16(len(frame)))
		return append(req.buf, frame...)
	}
	check := func(frame []byte, valid bool) {
		t.Helper()
		want := rstpHeader(state, valid)
		if valid {
			want.buf = append(want.buf, frame[6:12]...)
			want.buf = append(want.buf, frame[17:53]...)
			want.short(uint16(len(frame) - 53))
			want.buf = append(want.buf, frame[53:]...)
			want.buf = append(want.buf, frame...)
		}
		checkRSTPReply(t, c, request(frame), want.buf)
	}
	wire := []byte{0x01, 0x80, 0xc2, 0, 0, 0, 2, 3, 4, 5, 6, 7, 0, 39, 0x42, 0x42, 3}
	wire = append(wire, packet[:]...)
	wire = append(wire, 0, 1, 2, 3, 4, 5, 255)
	for n := range len(wire) + 1 {
		check(wire[:n], n == 53 || n == 60)
	}
	for _, n := range []int{61, 64, 1518, 4096} {
		check(append(bytes.Clone(wire), make([]byte, n-len(wire))...), false)
	}
	// The length includes LLC and BPDU, excluding all padding.
	p := bytes.Clone(wire)
	for n := range 1 << 16 {
		binary.BigEndian.PutUint16(p[12:14], uint16(n))
		check(p, n == 39)
	}
	// Destination, LLC, inner protocol, version, type, flags and trailer.
	for _, pos := range []int{0, 1, 2, 3, 4, 5, 14, 15, 16, 17, 18, 19, 20, 21, 52} {
		p = bytes.Clone(wire[:53])
		for n := range 256 {
			p[pos] = byte(n)
			check(p, pos == 21 && n < 128 || pos != 21 && p[pos] == wire[pos])
		}
	}
	// Vary address, BPDU fields and padding independently. An RST frame
	// must never be interpreted as an Ethernet II payload by the bridge.
	rng := rand.New(rand.NewPCG(17, 53))
	for n := range 512 {
		p = bytes.Clone(wire)
		for _, field := range [][]byte{p[6:12], p[21:52], p[53:]} {
			for i := range field {
				field[i] = byte(rng.Uint32())
			}
		}
		p[21] &= 0x7f
		check(p, true)
		check(p[:53], true)
	}
	req := request(wire)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkRSTPReply(t, c, request(make([]byte, 4097)), []byte{2})
	for _, frame := range [][]byte{wire[:53], wire} {
		r, err := c.Receive(1, frame)
		if err != nil || r.Accepted || len(r.Outputs) != 0 {
			t.Fatalf("RST frame on Ethernet II path: %+v, %v", r, err)
		}
	}
	t.Log("RSTP LLC checked 65536 lengths, 15 byte sweeps and 512 padded and stripped pairs")
}
