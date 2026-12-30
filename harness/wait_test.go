// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

func checkWait(t *testing.T, c *Client, state Response, bridge uint64, rows []clockRow, quiet []observation,
	request func([]clockRow, int, uint32, []byte, []observation, ...poll) []byte) {
	t.Helper()
	be := binary.BigEndian
	src := [6]byte{2, 10, 20, 30, 40, 50}
	body := func(xs []clockRow, target int, initial []observation, hold byte, hello uint16, steps ...poll) []byte {
		req := request(xs, target, 0, rstFrame(xs[target].pdu), initial, steps...)
		tx := agreementFrameRequest(req, src, quiet[target], 22*256, hello, 16*256)
		req = releaseRequest(tx, hold)
		req[0] = 25
		return req
	}
	// The fixture starts with a repeated Proposal and a ready plan. All
	// intermediate samples remain ready. Only the last can cancel or regress.
	check := func(xs []clockRow, target int, hold byte, hello uint16, mask []byte, steps ...poll) {
		t.Helper()
		req := body(xs, target, quiet[:len(xs)], hold, hello, steps...)
		next := slices.Clone(xs)
		next[target].values[3] = lifetime(xs[target].rolePort)
		ready := mask != nil && !slices.Contains(mask, 1)
		for i, step := range steps {
			for j, x := range next {
				next[j] = x.after(step.seconds, nil, ignored)
			}
			if (i+1 < len(steps) || ready) && next[target].values[0] == 0 {
				next[target].values[0] = uint32(hello)
			}
		}
		ports := make([]rolePort, len(xs))
		for i, row := range next {
			ports[i] = row.rolePort
		}
		report := roleReport(bridge, ports)
		x := &next[target]
		send := ready && x.values[0] != 0 && x.values[8] < uint32(hold)
		want := rstpHeader(state, true)
		want.flag(send)
		if send {
			// In all sending fixtures port zero is Root and advertises age 1s.
			p := xs[0].pdu
			p[4] = 0x44
			if target == 0 {
				p[4] = 0x78
			}
			if x.values[1] != 0 {
				p[4]++
			}
			copy(p[5:17], report[:12])
			be.PutUint64(p[17:], bridge)
			be.PutUint16(p[25:], x.local)
			be.PutUint16(p[27:], 512)
			be.PutUint16(p[31:], hello)
			wire := append(rstFrame(p), make([]byte, 7)...)
			copy(wire[6:12], src[:])
			want.buf = append(want.buf, wire...)
			x.values[0] = uint32(hello)
			x.values[8]++
		}
		want.flag(false)
		want.buf = append(want.buf, report...)
		for _, row := range next {
			row.appendRow(&want)
		}
		want.flag(mask != nil && !send)
		if mask != nil && !send {
			want.flag(ready)
			want.buf = append(want.buf, mask...)
		}
		checkRSTPReply(t, c, req, want.buf)
	}

	ready := []byte{0, 0, 0}
	now, tick := poll{0, quiet}, poll{1, quiet}
	xs := slices.Clone(rows)
	xs[0].values[0], xs[0].values[8] = 0, 0
	for _, hello := range []uint16{256, 384, 512} {
		for _, n := range []uint32{2, 3, 4} {
			xs[1].values[0], xs[1].values[8] = 0, n
			check(xs, 1, 3, hello, ready, now)
		}
		xs[1].values[8] = 0xffffffff
		check(xs, 1, 10, hello, ready, now, tick, tick)
		xs[1].values[8] = 4
		check(xs, 1, 3, hello, ready, now, tick, tick)
		for _, start := range []uint32{1, 256, 257, 0xffffffff} {
			xs[1].values[0] = start
			check(xs, 1, 3, hello, ready, tick)
		}
	}

	xs[1].values[0], xs[1].values[8] = 256, 3
	check(xs, 1, 3, 384, ready)
	check(xs, 1, 3, 384, ready, tick)
	check(xs, 1, 4, 384, ready)
	busy := slices.Clone(quiet)
	busy[2].forward = true
	check(xs, 1, 3, 384, []byte{0, 0, 1}, poll{1, busy})
	check(xs, 1, 3, 384, nil, poll{1, quiet[:2]})
	moved := slices.Clone(xs)
	moved[0].values[3] = 256
	changed := slices.Clone(quiet)
	changed[0].role, changed[0].learn, changed[0].forward, changed[1].role = 2, false, false, 1
	check(moved, 1, 3, 384, nil, poll{1, changed})
	expired := slices.Clone(xs)
	expired[1].values[8] = 5
	be.PutUint16(expired[1].pdu[31:], 256)
	neighbor := slices.Clone(quiet)
	neighbor[1].role = 2
	check(expired, 1, 3, 256, nil, tick, tick, poll{1, neighbor})

	reject := func(req []byte) { checkRSTPReply(t, c, req, rstpHeader(state, false).buf) }
	reject(body(xs, 1, busy, 3, 384, tick))
	reject(body(xs, 1, quiet, 3, 384, now))
	reject(body(xs, 1, quiet, 3, 384, poll{2, quiet}))
	reject(body(xs, 1, quiet, 3, 384, tick, tick))
	reject(body(xs, 1, quiet, 3, 384, poll{1, busy}, tick))
	reject(body(xs, 1, quiet, 3, 384, poll{1, nil}, tick))
	reject(body(xs, 1, quiet, 4, 384, tick))
	for _, h := range []uint16{255, 513} {
		reject(body(xs, 1, quiet, 3, h, tick))
	}
	xs[1].values[0] = 0
	reject(body(xs, 1, quiet, 3, 384, tick))
	reject(body(xs, 1, quiet, 3, 384, now, now))
	for _, hold := range []byte{0, 11, 255} {
		reject(body(xs, 1, quiet, hold, 384, now))
	}

	// The last allowed tick is the first with budget for a frame.
	root := slices.Clone(rows[:1])
	root[0].values[0], root[0].values[8] = 256, 256
	be.PutUint16(root[0].pdu[31:], 0xffff)
	steps := make([]poll, 257)
	for i := range steps {
		steps[i] = poll{1, quiet[:1]}
	}
	for _, n := range []int{255, 256} {
		check(root, 0, 1, 256, []byte{0}, steps[:n]...)
	}
	checkRSTPReply(t, c, body(root, 0, quiet[:1], 1, 256, steps...), []byte{2})
	req := body(xs, 1, quiet, 3, 384, now)
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP wait checked periodic Hello, budget, cancellation, retries and 256 steps")
}
