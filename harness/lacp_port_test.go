// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPPort(t *testing.T, c *Client, state Response) {
	t.Helper()
	var admin [17]byte
	var sample [33]byte
	for i := range 14 {
		sample[i], sample[15+i], admin[1+i] = byte(i+1), byte(i+33), byte(i+65)
	}
	sample[30], sample[32] = 1, 2
	request := func(s [33]byte, begin, up byte) []byte {
		req := append([]byte{48}, s[:]...)
		req = append(req, admin[:]...)
		return append(req, begin, up)
	}
	check := func(s [33]byte, begin, up byte) [33]byte {
		t.Helper()
		// Only effective Aggregation triggers automatic initialization.
		local := admin[0] & 7
		if admin[16] == 0 {
			local &= 2
		}
		reset := begin != 0 || (s[14]^local)&4 != 0
		want := rstpHeader(state, true)
		if !reset && up != 0 {
			want.octet(0)
			checkRSTPReply(t, c, request(s, begin, up), want.buf)
			return s
		}
		next := s
		if reset {
			next[14] = s[14]&0x38 | local | 64
			copy(next[15:30], admin[1:16])
			next[30], next[31], next[32] = 1, 90, 0
			if local&2 != 0 {
				next[31] = 3
			}
		}
		next[29] &^= 8
		want.octet(1)
		want.flag(reset)
		got := checkRSTPReply(t, c, request(s, begin, up), append(want.buf, next[:]...))
		return [33]byte(got[len(want.buf):])
	}

	count := 0
	for config := range 16 {
		admin[0], admin[16] = byte(config&7)|0xf8, byte(config>>3)
		for actor := range 256 {
			sample[14], sample[29], sample[31] = byte(actor), byte(actor*17), 90
			if actor&2 != 0 {
				sample[31] = 3
			}
			admin[15] = ^sample[29]
			for signals := range 4 {
				check(sample, byte(signals&1), byte(signals>>1))
				count++
			}
		}
	}

	// Carry the actual state through loss, a medium change while down,
	// a repeated down sample, restored point-to-point operation and BEGIN.
	admin[0], admin[16] = 7, 1
	sample[14], sample[29], sample[31] = 5, 9, 90
	s := check(sample, 0, 0)
	admin[16] = 0
	s = check(s, 0, 0)
	s = check(s, 0, 0)
	admin[16] = 1
	s = check(s, 0, 1)
	s = check(s, 1, 1)
	check(s, 0, 1)

	req := request(sample, 0, 1)
	for _, pos := range []int{50, 51, 52} {
		bad := [53]byte(req)
		bad[pos] = 2
		checkRSTPReply(t, c, bad[:], []byte{2})
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP PortDisabled checked %d samples, six chained events and five malformed requests", count)
}
