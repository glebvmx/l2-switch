// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPTransmit(t *testing.T, c *Client, state Response, entry []byte) {
	t.Helper()
	var req [39]byte
	req[0] = 51
	actor, partner := req[7:22], req[22:37]
	copy(req[7:37], entry[2:32])
	req[37], req[38] = 0xab, 0xcd
	check := func(mode, left, ntt byte, send bool) []byte {
		want := rstpHeader(state, true)
		start := len(want.buf)
		want.buf = append(want.buf, mode, left, ntt)
		want.flag(send)
		if send {
			var wire [110]byte
			wire[0], wire[1], wire[2], wire[3] = 1, 1, 1, 20
			wire[22], wire[23], wire[42], wire[43] = 2, 20, 3, 16
			copy(wire[4:19], actor)
			copy(wire[24:39], partner)
			copy(wire[44:46], req[37:])
			want.buf = append(want.buf, wire[:]...)
		}
		return checkRSTPReply(t, c, req[:], want.buf)[start : start+3]
	}

	// Use the latched NTT from opcode 50. Replay each returned clock,
	// including a blocked change to Fast and a blocked timer expiry.
	req[3], req[5] = entry[1], 1
	copy(req[1:4], check(2, 30, 1, false))
	req[6] = 1
	copy(req[1:4], check(2, 30, 0, true))
	copy(req[1:4], check(2, 30, 0, false))
	partner[14] |= 2
	req[2], req[6] = 17, 0
	copy(req[1:4], check(2, 17, 0, false))
	req[6] = 1
	copy(req[1:4], check(1, 1, 0, true))
	partner[14] &^= 2
	copy(req[1:4], check(2, 30, 0, false))
	req[2], req[6] = 0, 0
	copy(req[1:4], check(2, 0, 0, false))
	req[6] = 1
	copy(req[1:4], check(2, 30, 0, true))
	req[5] = 0
	check(0, 0, 0, false)

	valid, invalid := 0, 0
	reject := rstpHeader(state, false)
	for mode, limit := range []int{0, 1, 30} {
		for timer := range limit + 3 {
			left := byte(timer)
			if timer == limit+2 {
				left = 255
			}
			req[1], req[2] = byte(mode), left
			for bits := range 4096 {
				for i := range 4 {
					req[3+i] = byte(bits>>i) & 1
				}
				actor[14], partner[14] = byte(bits>>4&15)*17, byte(bits>>8)*17
				if timer > limit {
					checkRSTPReply(t, c, req[:], reject.buf)
					invalid++
					continue
				}
				valid++
				if req[4] == 1 || req[5] == 0 || (actor[14]|partner[14])&1 == 0 {
					check(0, 0, 0, false)
					continue
				}
				target, period := byte(2), byte(30)
				if partner[14]&2 != 0 {
					target, period = 1, 1
				}
				// A running timer of zero is due. NoTx has no running timer.
				due := req[3] != 0 || (mode != 0 && left == 0) || req[1] > target
				switch {
				case due && req[6] != 0:
					check(target, period, 0, true)
				case mode == 0 || (!due && req[1] != target):
					check(target, period, req[3], false)
				default:
					check(req[1], left, req[3], false)
				}
			}
		}
	}
	req[2] = 1
	for _, i := range []int{1, 3, 4, 5, 6} {
		old := req[i]
		req[i] = 3
		checkRSTPReply(t, c, req[:], []byte{2})
		req[i] = old
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req[:], 0), []byte{2})
	t.Logf("LACP transmit checked %d transitions, %d invalid timers, nine chained steps and seven malformed requests", valid, invalid)
}
