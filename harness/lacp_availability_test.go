// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPAvailability(t *testing.T, c *Client, state Response,
	first, down, wait, collect, restored, second, secondDown, secondRestored [12]byte) {
	t.Helper()
	type mux [12]byte
	request := func(enabled bool, rows ...mux) []byte {
		e := encoder{buf: []byte{56, 0, 7}}
		e.flag(enabled)
		e.short(uint16(len(rows)))
		for i, row := range rows {
			e.short(uint16(i + 1))
			e.buf = append(e.buf, row[:]...)
		}
		return e.buf
	}
	check := func(req []byte, up bool) {
		t.Helper()
		want := rstpHeader(state, true)
		want.flag(up)
		checkRSTPReply(t, c, req, want.buf)
	}
	reject := func(req []byte) { checkRSTPReply(t, c, req, rstpHeader(state, false).buf) }

	// Replay committed opcode 55 samples. The survivor sustains the LAG.
	// The last loss removes service until one member can do both jobs.
	check(request(true, first, second), true)
	check(request(true, down, second), true)
	check(request(true, down, secondDown), false)
	check(request(true, wait, secondDown), false)
	check(request(true, collect, secondDown), false)
	check(request(true, restored, secondDown), true)
	check(request(true, restored, secondRestored), true)
	check(request(false, restored, second), false)
	check(request(true), false)
	other := second
	other[1] = 8
	pending := mux{1: 7, 5: 1}
	check(request(true, mux{}, pending, other, collect), false)

	// Only four patterns of the three Mux bits can come from a live port.
	valid := func(actor byte) bool {
		switch actor & 0x38 {
		case 0, 8, 24, 56:
			return true
		}
		return false
	}
	count := 0
	for a := range 256 {
		for b := range 256 {
			x, y := first, second
			x[7], y[7] = byte(a), byte(b)
			for _, enabled := range []bool{false, true} {
				req := request(enabled, x, y)
				if !valid(x[7]) || !valid(y[7]) {
					reject(req)
				} else {
					check(req, enabled && (a&56 == 56 || b&56 == 56))
				}
				count++
			}
		}
	}

	// A valid first row must never hide an inconsistent tail.
	for _, change := range [][2]byte{{1, 0}, {5, 0}, {6, 0}, {9, 1}, {11, 1}} {
		bad := second
		bad[change[0]] = change[1]
		reject(request(true, first, bad))
	}
	for _, bad := range []mux{{1: 7}, {1: 7, 5: 1, 11: 1}, {7: 8}, {10: 1}, {1: 7, 5: 1, 6: 1, 9: 128}} {
		reject(request(true, first, bad))
	}
	for _, change := range [][2]byte{{2, 0}, {7, 0}, {21, 1}, {7, 3}} {
		bad := request(true, first, second)
		bad[change[0]] = change[1]
		reject(bad)
	}
	rows := make([]mux, 256)
	rows[254] = restored
	check(request(true, rows[:255]...), true)
	reject(request(true, rows...))
	for _, i := range []int{3, 14, 16, 19} {
		bad := request(true, first)
		bad[i] = 2
		checkRSTPReply(t, c, bad, []byte{2})
	}
	req := request(true, first)
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP availability checked %d pairs, member loss, last loss, recovery and invalid inventories", count)
}
