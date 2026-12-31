// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPRecord(t *testing.T, c *Client, state Response) {
	t.Helper()
	var req [1 + 15 + 2 + 110]byte
	req[0], req[17] = 43, 110
	local, p := req[1:16], req[18:]
	p[0], p[1] = 1, 1
	p[2], p[3], p[22], p[23], p[42], p[43] = 1, 20, 2, 20, 3, 16
	sender, echo := p[4:19], p[24:39]
	for i := range 14 {
		local[i] = byte(0x81 + 7*i)
		sender[i] = ^local[i]
	}

	count := 0
	for ours := range 256 {
		local[14] = byte(ours)
		for peer := range 256 {
			sender[14] = byte(peer)
			for view := range 4 {
				match, seenActive := view&1 == 0, view&2 != 0
				copy(echo, local)
				if !match {
					echo[9] ^= 1 // wrong key
				}
				echo[14] = local[14]&^1 | byte(view>>1)
				// Preserve every sender bit except unconfirmed Synchronization.
				partnerState := sender[14]
				active := peer&1 != 0 || (seenActive && ours&1 != 0)
				if !active || (!match && peer&4 != 0) {
					partnerState &^= 8
				}
				want := rstpHeader(state, true)
				want.buf = append(want.buf, local[:14]...)
				want.octet(local[14] & 0x3f)
				want.buf = append(want.buf, sender[:14]...)
				want.octet(partnerState)
				want.octet(1)
				if ours&2 != 0 {
					want.octet(3)
				} else {
					want.octet(90)
				}
				checkRSTPReply(t, c, req[:], want.buf)
				count++
			}
		}
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req[:], 0), []byte{2})
	reject := rstpHeader(state, false)
	p[1] = 2
	checkRSTPReply(t, c, req[:], reject.buf)
	p[1], req[17] = 1, 109
	checkRSTPReply(t, c, req[:len(req)-1], reject.buf)
	t.Logf("LACP recordPDU checked %d operational snapshots and four invalid requests", count)
}
