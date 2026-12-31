// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPOperation(t *testing.T, c *Client, state Response, choice [4]byte, released [12]byte) {
	t.Helper()
	type mux [12]byte
	request := func(m mux, partner, coupled byte) []byte {
		req := []byte{55}
		req = append(req, choice[:]...)
		req = append(req, m[:]...)
		// Revertive, operational, three-second WTR, no elapsed time or release.
		return append(req, 0, 1, 1, 0, 3, 0, 0, 0, partner, coupled)
	}
	reply := func(req []byte, want mux, eligible byte) mux {
		t.Helper()
		out := rstpHeader(state, true)
		out.buf = append(out.buf, 0, 1)
		out.buf = append(out.buf, want[:]...)
		got := checkRSTPReply(t, c, req, append(out.buf, eligible))
		return mux(got[len(got)-13 : len(got)-1])
	}

	// Follow an actual WTR release through independent control in both
	// directions. A peer advertising Collecting alone cannot retain traffic.
	step := func(m mux, partner, coupled, actor byte) mux {
		want := m
		want[7], want[8] = actor, 1
		return reply(request(m, partner, coupled), want, 1)
	}
	attached := step(released, 0, 0, 0x0f)
	collect := step(attached, 8, 0, 0x1f)
	both := step(collect, 24, 0, 0x3f)
	back := step(both, 8, 0, 0x1f)
	step(back, 16, 0, 0x0f)
	step(released, 24, 0, 0x3f)

	// A synchronized, collecting Partner cannot override link loss,
	// waiting, cancellation, or an invalid binding.
	loss := request(both, 24, 1)
	loss[19] = 0
	held := released
	held[10], held[11] = 3, 1
	down := reply(loss, held, 0)
	up := request(down, 24, 1)
	up[23] = 2
	held[10] = 1
	wait := reply(up, held, 0)
	last := request(wait, 24, 1)
	last[23] = 1
	restored := reply(last, both, 1)

	// The other member has a distinct attempt, Actor byte, and WTR.
	peer := mux{0, 7, 0, 0, 0, 3, 1, 5}
	second := step(peer, 8, 1, 0x3d)
	fail := request(second, 8, 1)
	fail[19], fail[21] = 0, 2
	secondDown := reply(fail, mux{0, 7, 0, 0, 0, 3, 1, 5, 1, 0, 2, 1}, 0)
	recoverLink := request(secondDown, 8, 1)
	recoverLink[21], recoverLink[23] = 2, 2
	secondRestored := reply(recoverLink, second, 1)
	checkLACPAvailability(t, c, state, both, down, wait, collect, restored, second, secondDown, secondRestored)

	last[18] = 0
	held[10] = 0
	reply(last, held, 0)
	for _, i := range []int{3, 17} {
		req := request(both, 24, 1)
		req[i] = 1
		out := rstpHeader(state, true)
		out.buf = append(out.buf, 2, 0)
		off := mux{5: 2, 7: 7, 8: 1}
		out.buf = append(out.buf, off[:]...)
		checkRSTPReply(t, c, req, append(out.buf, 0))
	}
	for _, i := range []int{2, 4, 11} {
		req := request(released, 24, 1)
		req[i] = 0
		checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
	}
	bad := request(both, 24, 2)
	checkRSTPReply(t, c, bad, []byte{2})
	checkRSTPReply(t, c, bad[:26], []byte{2})
	checkRSTPReply(t, c, append(request(both, 24, 0), 0), []byte{2})

	// Index by coupled control and the Partner's two relevant wire bits.
	modes := [2][4]byte{{8, 24, 8, 56}, {8, 56, 8, 56}}
	count := 0
	for mode, table := range modes {
		for peer := range 256 {
			target := table[peer>>3&3]
			for actor := range 256 {
				for pending := range 2 {
					m := mux(released)
					m[7], m[8] = byte(actor), byte(pending)
					want := m
					want[7] = m[7]&^0x38 | target
					if m[7]&0x38 != target {
						want[8] = 1
					}
					reply(request(m, byte(peer), byte(mode)), want, 1)
					count++
				}
			}
		}
	}
	t.Logf("LACP operation checked %d samples, direct entry, fallback, WTR and cancellation", count)
}
