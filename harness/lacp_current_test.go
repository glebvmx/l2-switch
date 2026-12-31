// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPCurrent(t *testing.T, c *Client, state Response) {
	t.Helper()
	var packet [110]byte
	packet[0], packet[1] = 1, 1
	packet[2], packet[3], packet[22], packet[23], packet[42], packet[43] = 1, 20, 2, 20, 3, 16
	sender := packet[4:19]
	sender[14] = 1 | 4 | 8 // active, aggregatable and synchronized
	var s [33]byte         // opcode 43 result followed by remaining seconds
	for i := range 14 {
		s[i], s[15+i], sender[i] = byte(i+1), byte(i+33), byte(i+65)
	}
	s[30] = 1
	request := func(snapshot [33]byte, p []byte) []byte {
		var req encoder
		req.octet(44)
		req.buf = append(req.buf, snapshot[:]...)
		req.short(uint16(len(p)))
		return append(req.buf, p...)
	}

	count := 0
	for ours := range 64 { // Current excludes local Defaulted and Expired
		s[14], s[31] = byte(ours), 90
		if ours&2 != 0 {
			s[31] = 3
		}
		copy(packet[24:39], s[:15])
		bad := packet
		bad[1] = 2
		for peer := range 256 {
			s[29] = byte(peer)
			for _, remaining := range []byte{0, 1, s[31]} {
				s[32] = remaining
				for _, p := range [][]byte{nil, bad[:], packet[:]} {
					next := s
					if len(p) != 0 && p[1] == 1 {
						copy(next[15:30], sender)
						next[32] = s[31]
					} else if remaining == 0 || (ours|peer)&1 == 0 {
						next[14] |= 128
						next[29] = s[29]&^8 | 2
						next[32] = 3
					}
					want := rstpHeader(state, true)
					checkRSTPReply(t, c, request(s, p), append(want.buf, next[:]...))
					count++
				}
			}
		}
	}

	reject := rstpHeader(state, false)
	for _, change := range [][2]byte{{14, 64 | 2}, {14, 128 | 2}, {30, 2}, {31, 90}, {32, 4}} {
		invalid := s
		invalid[change[0]] = change[1]
		for _, p := range [][]byte{nil, packet[:]} {
			checkRSTPReply(t, c, request(invalid, p), reject.buf)
		}
	}
	req := request(s, packet[:])
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP Current checked %d transitions, ten invalid snapshots and two malformed requests", count)
}
