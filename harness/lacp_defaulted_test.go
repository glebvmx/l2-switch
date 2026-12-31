// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPDefaulted(t *testing.T, c *Client, state Response) {
	t.Helper()
	var packet [110]byte
	packet[0], packet[1] = 1, 1
	packet[2], packet[3], packet[22], packet[23], packet[42], packet[43] = 1, 20, 2, 20, 3, 16
	packet[18] = 1 | 4 | 8 // active, aggregatable and synchronized
	var initial, defaults [33]byte
	var admin [17]byte
	for i := range 14 {
		initial[i], initial[15+i], admin[1+i], packet[4+i] = byte(i+1), byte(i+33), byte(i+65), byte(i+97)
	}
	initial[29], initial[30] = 9, 1
	request := func(op byte, s [33]byte, p []byte) []byte {
		var req encoder
		req.octet(op)
		req.buf = append(req.buf, s[:]...)
		if op != 44 {
			req.buf = append(req.buf, admin[:]...)
		}
		req.short(uint16(len(p)))
		return append(req.buf, p...)
	}
	step := func(op byte, s [33]byte, p []byte, want [33]byte) [33]byte {
		t.Helper()
		header := rstpHeader(state, true)
		got := checkRSTPReply(t, c, request(op, s, p), append(header.buf, want[:]...))
		return [33]byte(got[len(header.buf):])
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
			local &= 2
		}
		for mux := range 8 {
			// Change timeout preference on entry to Defaulted.
			initial[14] = byte(mux<<3) | (local ^ 2)
			initial[31] = timeout(initial[14])
			expired := initial
			expired[14] |= 128
			expired[29], expired[32] = 3, 3
			for peer := range 256 {
				admin[15] = byte(peer)
				defaults = initial
				defaults[14], defaults[31] = byte(mux<<3)|local|64, timeout(local)
				copy(defaults[15:30], admin[1:16])
				defaults[29] |= 8
				copy(packet[24:39], defaults[:15])
				packet[33] ^= byte(peer & 1) // alternate matching and incorrect echoed keys
				current := defaults
				current[14] &^= 64
				copy(current[15:30], packet[4:19])
				if peer&1 != 0 {
					current[29] &^= 8
				}
				current[32] = current[31]

				s := step(44, initial, nil, expired)
				s[32] = 0 // caller accounts for three seconds
				s = step(45, s, nil, defaults)
				s = step(47, s, nil, defaults)
				s = step(47, s, packet[:109], defaults)
				s = step(47, s, packet[:], current)
				step(44, s, nil, current)
				count++
			}
		}
	}

	reject := rstpHeader(state, false)
	for _, change := range [][2]byte{
		{14, 1}, {14, 2}, {14, 4}, {14, 64}, {14, 128},
		{15, 1}, {23, 1}, {25, 1}, {27, 1}, {29, 1}, {29, 8},
		{30, 1}, {31, 1}, {32, 1},
	} {
		bad := defaults
		bad[change[0]] ^= change[1]
		for _, p := range [][]byte{nil, packet[:]} {
			checkRSTPReply(t, c, request(47, bad, p), reject.buf)
		}
	}
	req := request(47, defaults, packet[:])
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	admin[16] = 2
	checkRSTPReply(t, c, request(47, defaults, nil), []byte{2})
	t.Logf("LACP Defaulted checked %d receive cycles, 28 invalid snapshots and three malformed requests", count)
}
