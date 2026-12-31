// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPMux(t *testing.T, c *Client, state Response, choice [4]byte) {
	t.Helper()
	type mux [12]byte
	request := func(a [4]byte, m mux, begin, revert byte, receipt []byte) []byte {
		e := encoder{buf: []byte{53}}
		e.buf = append(e.buf, a[:]...)
		e.buf = append(e.buf, m[:]...)
		e.buf = append(e.buf, begin, revert)
		e.flag(receipt != nil)
		return append(e.buf, receipt...)
	}
	reply := func(req []byte, action, ready byte, expected mux) mux {
		want := rstpHeader(state, true)
		want.buf = append(want.buf, action, ready)
		got := checkRSTPReply(t, c, req, append(want.buf, expected[:]...))
		return mux(got[len(got)-12:])
	}
	reject := func(req []byte) { checkRSTPReply(t, c, req, rstpHeader(state, false).buf) }

	// Exercise withdrawal and BEGIN against every Actor state, including
	// a simultaneous confirmation and a running restoration timer.
	count := 0
	for selection := range 3 {
		for bits := range 64 {
			a := choice
			a[2], a[3] = byte(selection), byte(bits&1)
			begin, revert := byte(bits>>1&1), byte(bits>>2&1)
			for actor := range 256 {
				m := mux{0, 7, 1, 2, 3, 4, 1, byte(actor), byte(bits >> 3 & 1), 2, 3, byte(bits >> 4 & 1)}
				var receipt []byte
				if bits&32 != 0 {
					receipt = m[:6]
				}
				req := request(a, m, begin, revert, receipt)
				switch {
				case begin == 1 || (selection != 2 && a[3] == 1):
					want := mux{0, 0, 1, 2, 3, 4, 0, byte(actor) &^ 0x38, 1, 0, 0, m[11] &^ revert}
					reply(req, 2, 0, want)
				case a[3] == 0 || receipt != nil:
					reject(req)
				default:
					reply(req, 0, 1, m)
				}
				count++
			}
		}
	}

	// Drive the real choice from opcode 52 through cancellation and a
	// second attempt at the same ID. Only the second receipt can bind it.
	delayed, withdrawn, wrong := choice, choice, choice
	delayed[3], withdrawn[2], wrong[1] = 0, 0, 8
	initial := mux{7: 7}
	idle := reply(request(delayed, initial, 0, 0, nil), 0, 0, initial)
	first := reply(request(choice, idle, 0, 0, nil), 1, 1, mux{0, 7, 0, 0, 0, 1, 0, 7})
	wait := reply(request(choice, first, 0, 0, nil), 0, 1, first)
	off := reply(request(withdrawn, wait, 0, 0, first[:6]), 2, 0, mux{5: 1, 7: 7, 8: 1})
	second := reply(request(choice, off, 0, 0, nil), 1, 1, mux{0, 7, 0, 0, 0, 2, 0, 7, 1})
	reject(request(choice, second, 0, 0, first[:6]))
	reject(request(choice, second, 0, 0, []byte{0, 8, 0, 0, 0, 2}))
	reject(request(wrong, second, 0, 0, second[:6]))
	reject(request(delayed, second, 0, 0, nil))
	reject(request(choice, off, 0, 0, second[:6]))
	on := reply(request(choice, second, 0, 0, second[:6]), 0, 1, mux{0, 7, 0, 0, 0, 2, 1, 7, 1})
	checkLACPRestore(t, c, state, choice, on)
	reject(request(choice, on, 0, 0, second[:6]))
	reply(request(withdrawn, on, 0, 0, nil), 2, 0, mux{5: 2, 7: 7, 8: 1})

	last := mux{2: 255, 3: 255, 4: 255, 5: 254}
	reply(request(choice, last, 0, 0, nil), 1, 1, mux{0, 7, 255, 255, 255, 255})
	last[5]++
	reject(request(choice, last, 0, 0, nil))
	for _, bad := range []mux{{6: 1}, {7: 8}, {7: 16}, {7: 32}, {9: 1}, {11: 1}, {1: 7}} {
		reject(request(choice, bad, 0, 0, nil))
	}
	reject(request([4]byte{0, 0, 2, 1}, idle, 0, 0, nil))
	req := request(choice, second, 0, 0, second[:6])
	for _, i := range []int{3, 4, 11, 13, 16, 17, 18, 19} {
		bad := append([]byte(nil), req...)
		bad[i] = 3
		checkRSTPReply(t, c, bad, []byte{2})
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP Mux checked %d bound samples, cancellation, stale receipts, attempt exhaustion and ten malformed requests", count)
}
