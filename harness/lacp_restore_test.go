// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

func checkLACPRestore(t *testing.T, c *Client, state Response, choice [4]byte, on [12]byte) {
	t.Helper()
	type mux [12]byte
	request := func(m mux, revert, up byte, interval, elapsed uint16, release byte) []byte {
		req := []byte{54}
		req = append(req, choice[:]...)
		req = append(req, m[:]...)
		req = append(req, 0, revert, up)
		req = binary.BigEndian.AppendUint16(req, interval)
		req = binary.BigEndian.AppendUint16(req, elapsed)
		return append(req, release)
	}
	reply := func(req []byte, action, ready byte, expected mux, eligible byte) mux {
		t.Helper()
		want := rstpHeader(state, true)
		want.buf = append(want.buf, action, ready)
		want.buf = append(want.buf, expected[:]...)
		got := checkRSTPReply(t, c, req, append(want.buf, eligible))
		return mux(got[len(got)-13 : len(got)-1])
	}

	// Start with the real attachment receipt. An early release cannot
	// shorten WTR, and a second loss cancels that release.
	held := mux{0, 7, 0, 0, 0, 2, 1, 7, 1, 0, 3, 1}
	down := reply(request(on, 0, 0, 3, 0, 0), 0, 1, held, 0)
	early := on
	early[10] = 1
	up := reply(request(down, 0, 1, 3, 2, 1), 0, 1, early, 0)
	again := reply(request(up, 0, 0, 3, 4, 1), 0, 1, held, 0)
	expired := on
	expired[11] = 1
	wait := reply(request(again, 0, 1, 3, 3, 0), 0, 1, expired, 0)
	released := reply(request(wait, 0, 1, 3, 0, 1), 0, 1, on, 1)
	checkLACPOperation(t, c, state, choice, released)
	reply(request(down, 1, 1, 3, 3, 0), 0, 1, on, 1)

	count := 0
	for _, timer := range [][3]uint16{
		{0, 0, 0}, {1, 1, 0}, {1, 1, 1}, {32767, 32767, 32766}, {32767, 1, 65535},
	} {
		interval, remaining, elapsed := timer[0], timer[1], timer[2]
		for bits := range 32 {
			revert, operational, release := byte(bits&1), byte(bits>>1&1), byte(bits>>2&1)
			for actor := range 256 {
				m := mux(on)
				m[7], m[8], m[11] = byte(actor), byte(bits>>3&1), byte(bits>>4&1)
				binary.BigEndian.PutUint16(m[9:], remaining)
				want := m
				if operational == 0 || remaining > 0 || m[11] == 1 {
					want[7] &^= 0x38
				}
				left := int(interval)
				want[11] = 1
				if operational == 1 {
					left = max(0, int(remaining)-int(elapsed))
					want[11] = m[11]
					if revert == 1 && left == 0 || revert == 0 && release == 1 {
						want[11] = 0
					}
				}
				binary.BigEndian.PutUint16(want[9:], uint16(left))
				var eligible byte
				if operational == 1 && left == 0 && want[11] == 0 {
					eligible = 1
				}
				reply(request(m, revert, operational, interval, elapsed, release), 0, 1, want, eligible)
				count++
			}
		}
	}

	for _, change := range [][2]byte{{1, 1}, {4, 0}, {10, 0}, {11, 0}, {20, 128}, {21, 2}} {
		req := request(down, 0, 1, 3, 0, 0)
		req[change[0]] = change[1]
		checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
	}
	for _, revoke := range [][2]byte{{17, 1}, {3, 0}, {3, 1}} {
		req := request(down, 1, 1, 32768, 0, 1)
		req[revoke[0]] = revoke[1]
		reply(req, 2, 0, mux{5: 2, 7: 7, 8: 1}, 0)
	}
	req := request(on, 1, 1, 0, 0, 0)
	for _, i := range []int{19, 24} {
		bad := append([]byte(nil), req...)
		bad[i] = 2
		checkRSTPReply(t, c, bad, []byte{2})
	}
	checkRSTPReply(t, c, req[:24], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP restore checked %d samples, link flap, early release, expiry and cancellation", count)
}
