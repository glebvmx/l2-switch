// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"testing"
)

func checkLACPUpdates(t *testing.T, c *Client, state Response) {
	t.Helper()
	var req [1 + 30 + 2 + 2 + 110]byte
	req[0], req[34] = 50, 110
	local, old, p := req[1:16], req[16:31], req[35:]
	p[0], p[1] = 1, 1
	p[2], p[3], p[22], p[23], p[42], p[43] = 1, 20, 2, 20, 3, 16
	sender, echo := p[4:19], p[24:39]
	for i := range 14 {
		local[i], old[i] = byte(i+1), byte(200-i)
	}
	copy(sender, old)
	copy(echo, local)

	// Compare wire octets directly. Only Aggregation affects selection.
	// The peer's view of the local Actor also has to agree on bits 0,1,3.
	check := func() []byte {
		want := rstpHeader(state, true)
		sel := req[31]
		if !bytes.Equal(old[:14], sender[:14]) || (old[14]^sender[14])&4 != 0 {
			sel = 0
		}
		want.octet(sel)
		same := bytes.Equal(local[:14], echo[:14])
		want.flag(req[32] == 1 || !same || (local[14]^echo[14])&15 != 0)

		// Check the entire Current sample in the same response.
		want.buf = append(want.buf, local[:14]...)
		want.octet(local[14] & 0x3f)
		want.buf = append(want.buf, sender[:14]...)
		flags := sender[14]
		active := flags&1 != 0 || local[14]&echo[14]&1 != 0
		if !active || (flags&4 != 0 && (!same || (local[14]^echo[14])&4 != 0)) {
			flags &^= 8
		}
		want.octet(flags)
		want.octet(1)
		timeout := byte(90)
		if local[14]&2 != 0 {
			timeout = 3
		}
		want.buf = append(want.buf, timeout, timeout)
		got := checkRSTPReply(t, c, req[:], want.buf)
		return got[len(got)-35:]
	}
	count := 0
	for selection := range 3 {
		local[14] = [3]byte{0, 0xdb, 0x24}[selection]
		old[14] = [3]byte{0xff, 0x35, 0xca}[selection]
		for pending := range 2 {
			req[31], req[32] = byte(selection), byte(pending)
			for a := range 256 {
				sender[14] = byte(a)
				for b := range 256 {
					echo[14] = byte(b)
					check()
					count++
				}
			}
		}
	}
	req[31], req[32] = 2, 0
	local[14], old[14] = 4, 9
	copy(sender, old)
	copy(echo, local)
	for _, field := range [][]byte{sender, echo} {
		for bit := range 112 {
			field[bit/8] ^= 1 << (bit % 8)
			check()
			field[bit/8] ^= 1 << (bit % 8)
		}
	}

	// A changed sender and a stale echo trigger both actions. Feed back
	// the actual sample, correct the echo and keep the outstanding NTT.
	sender[9] ^= 1
	echo[13] ^= 1
	first := check()
	checkLACPSelection(t, c, state, first)
	copy(req[31:33], first[:2])
	copy(req[1:31], first[2:32])
	copy(echo, local)
	corrected := check()
	checkLACPTransmit(t, c, state, corrected)

	for _, index := range []int{31, 32} {
		saved := req[index]
		req[index] = 3
		checkRSTPReply(t, c, req[:], []byte{2})
		req[index] = saved
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req[:], 0), []byte{2})
	p[1] = 2
	checkRSTPReply(t, c, req[:], rstpHeader(state, false).buf)
	p[1], req[34] = 1, 109
	checkRSTPReply(t, c, req[:len(req)-1], rstpHeader(state, false).buf)
	t.Logf("LACP updates checked %d state combinations, 224 identity bits, two chained arrivals and six invalid requests", count)
}
