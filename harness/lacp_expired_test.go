// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPExpired(t *testing.T, c *Client, state Response) {
	t.Helper()
	var input [33 + 17]byte
	s, admin := input[:33], input[33:]
	var packet [110]byte
	packet[0], packet[1] = 1, 1
	packet[2], packet[3], packet[22], packet[23], packet[42], packet[43] = 1, 20, 2, 20, 3, 16
	for i := range 14 {
		s[i], s[15+i], admin[1+i], packet[4+i] = byte(i+1), byte(i+33), byte(i+65), byte(i+97)
	}
	packet[18] = 1 | 4 | 8 // active synchronized sender
	s[30] = 1
	request := func(p []byte) []byte {
		var req encoder
		req.octet(45)
		req.buf = append(req.buf, input[:]...)
		req.short(uint16(len(p)))
		return append(req.buf, p...)
	}
	timeout := func(flags byte) byte {
		if flags&2 != 0 {
			return 3
		}
		return 90
	}

	count := 0
	for config := range 16 {
		admin[0], admin[16] = byte(config&7)|0xf8, byte(config>>3)
		local := admin[0] & 7
		if admin[16] == 0 {
			local &= 2 // shared medium disables activity and aggregation
		}
		for ours := range 64 {
			if byte(ours)&4 != local&4 {
				continue // would require initialization
			}
			s[14] = byte(ours) | 128
			s[31] = timeout(s[14])
			for peer := range 256 {
				if peer&10 != 2 {
					continue // Expired requires short timeout without synchronization
				}
				s[29] = byte(peer)
				copy(packet[24:39], s[:15])
				packet[33] ^= byte(peer & 1) // alternate matching and incorrect echoed keys
				admin[15] = byte(peer) ^ byte(ours*17)
				for remaining := range 4 {
					s[32] = byte(remaining)
					for _, p := range [][]byte{nil, packet[:109], packet[:]} {
						next := [33]byte(s)
						if len(p) == 110 {
							next[14] &= 63
							copy(next[15:30], packet[4:19])
							if peer&1 != 0 {
								next[29] &^= 8
							}
							next[32] = s[31]
						} else if remaining == 0 {
							next[14] = s[14]&0x38 | local | 64
							copy(next[15:30], admin[1:16])
							next[29] |= 8
							next[31] = timeout(local)
						}
						want := rstpHeader(state, true)
						checkRSTPReply(t, c, request(p), append(want.buf, next[:]...))
						count++
					}
				}
			}
		}
	}

	reject := rstpHeader(state, false)
	// Flip one precondition at a time in the last valid sample.
	for _, change := range [][2]byte{{14, 128}, {14, 64}, {29, 8}, {29, 2}, {30, 1}, {31, 1}, {32, 4}, {33, 4}, {49, 1}} {
		input[change[0]] ^= change[1]
		for _, p := range [][]byte{nil, packet[:]} {
			checkRSTPReply(t, c, request(p), reject.buf)
		}
		input[change[0]] ^= change[1]
	}
	req := request(packet[:])
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	admin[16] = 2
	checkRSTPReply(t, c, request(nil), []byte{2})
	t.Logf("LACP Expired checked %d transitions, 18 invalid snapshots and three malformed requests", count)
}
