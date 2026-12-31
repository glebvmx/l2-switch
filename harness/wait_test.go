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
	expect := func(req []byte, next []clockRow, target int, hold byte, hello uint16, mask []byte, rootFlags byte) []byte {
		t.Helper()
		ports := make([]rolePort, len(next))
		for i, row := range next {
			ports[i] = row.rolePort
		}
		report := roleReport(bridge, ports)
		x := &next[target]
		ready := mask != nil && !slices.Contains(mask, 1)
		send := ready && (target != 0 || rootFlags != 0x68) && x.values[0] != 0 && x.values[8] < uint32(hold)
		want := rstpHeader(state, true)
		want.flag(send)
		frameStart := len(want.buf)
		if send {
			// In all sending fixtures port zero is Root and advertises age 1s.
			p := next[0].pdu
			p[4] = 0x44
			if target == 0 {
				p[4] = rootFlags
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
		got := checkRSTPReply(t, c, req, want.buf)
		if send {
			return got[frameStart : frameStart+60]
		}
		return nil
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
		expect(req, next, target, hold, hello, mask, 0x78)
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

	// Opcode 26 has no separate transmit observation. Use the same wire
	// oracle with explicitly specified timer service and final Root flags.
	exchange := func(input []clockRow, target int, initial []observation, steps ...poll) []byte {
		e := encoder{buf: request(input, target, 0, rstFrame(input[target].pdu), initial, steps...)}
		e.buf[0] = 26
		e.buf = append(e.buf, src[:]...)
		e.short(22 * 256)
		e.short(384)
		e.short(16 * 256)
		e.octet(3)
		return e.buf
	}
	mixed := func(input []clockRow, target int, initial []observation, mask []byte, flags byte, reloadAt int, steps ...poll) []byte {
		t.Helper()
		next := slices.Clone(input)
		next[target].values[3] = lifetime(input[target].rolePort)
		for i, step := range steps {
			for j, x := range next {
				next[j] = x.after(step.seconds, nil, ignored)
			}
			if i == reloadAt {
				next[target].values[0] = 384
			}
		}
		return expect(exchange(input, target, initial, steps...), next, target, 3, 384, mask, flags)
	}
	xs = slices.Clone(rows)
	xs[1].values[0], xs[1].values[8] = 0, 3
	// Poll, service Hello, wait for budget. A regression during the wait
	// can require another poll before release, even when the budget opens.
	mixed(xs, 1, busy, ready, 0x78, -1, now)
	mixed(xs, 1, busy, ready, 0x78, 1, now, now)
	alternateReply := mixed(xs, 1, busy, ready, 0x78, 1, now, now, tick)
	mixed(xs, 1, busy, []byte{0, 0, 1}, 0x78, 1, now, now, poll{1, busy})
	mixed(xs, 1, busy, ready, 0x78, 1, now, now, poll{1, busy}, now)
	mixed(xs, 1, busy, nil, 0x78, 1, now, now, poll{1, nil})
	mixed(xs, 1, busy, nil, 0x78, -1, poll{6, quiet})
	reject(exchange(xs, 1, busy, now, now, poll{1, nil}, now))
	reject(exchange(xs, 1, busy, poll{6, quiet}, now))
	reject(exchange(xs, 1, busy, now, tick))
	reject(exchange(xs, 1, busy, now, now, tick, now))
	reject(exchange(xs, 1, nil, now))
	reject(exchange(moved, 1, quiet, poll{1, changed}, now))

	// The Root is forwarding initially. Toggle both bits independently
	// on the last wait. Forwarding alone is invalid for transmission.
	xs[1].values[3] = 1536
	xs[0].values[0], xs[0].values[8] = 256, 3
	for bits := byte(0); bits < 4; bits++ {
		last := slices.Clone(quiet)
		last[0].learn, last[0].forward = bits&1 != 0, bits&2 != 0
		mixed(xs, 0, busy, ready, 0x48|bits<<4, 1, now, poll{1, last})
	}
	xs[0].values[8] = 1
	mixed(xs, 0, quiet, ready, 0x78, -1)

	// Start without stored information on the target. Both link types
	// must record the Proposal, reload its timer and elect the new Root.
	input := slices.Clone(xs)
	input[0].stored, input[0].values[3] = false, 0
	input[0].values[0] = 512
	link := func(pointToPoint byte, initial []observation, steps ...poll) []byte {
		req := exchange(input, 0, initial, steps...)
		req[0] = 46
		return append(req, pointToPoint)
	}
	forwarding := slices.Clone(quiet)
	forwarding[1].learn, forwarding[1].forward = true, true
	fresh := slices.Clone(input)
	fresh[0].stored, fresh[0].values[3] = true, 1536
	for _, initial := range [][]observation{quiet, forwarding} {
		expect(link(0, initial), slices.Clone(fresh), 0, 3, 384, nil, 0)
	}
	reject(link(0, forwarding, tick))
	bad := link(2, quiet)
	checkRSTPReply(t, c, bad, []byte{2})
	checkRSTPReply(t, c, bad[:len(bad)-1], []byte{2})
	for _, req := range [][]byte{exchange(input, 0, quiet), link(1, quiet)} {
		expect(req, slices.Clone(fresh), 0, 3, 384, ready, 0x78)
	}
	expect(link(1, forwarding), slices.Clone(fresh), 0, 3, 384, []byte{0, 1, 0}, 0x78)
	for i, row := range fresh {
		fresh[i] = row.after(1, nil, ignored)
	}
	rootReply := expect(link(1, forwarding, tick), fresh, 0, 3, 384, ready, 0x78)
	checkReceipt(t, c, state, xs[0].pdu, rootReply, alternateReply)
	t.Log("RSTP-HANDSHAKE checked shared reception, delayed discard, loss and late replies")
	mixed(xs, 0, busy, ready, 0x78, -1, now)
	mixed(xs, 0, busy, nil, 0x78, -1, poll{0, quiet[:2]})
	mixed(root, 0, quiet[:1], []byte{0}, 0x78, -1)
	long := make([]poll, 257)
	for i := range long {
		long[i] = poll{0, busy}
	}
	long[255] = now
	mixed(xs, 0, busy, ready, 0x78, -1, long[:256]...)
	checkRSTPReply(t, c, exchange(xs, 0, busy, long...), []byte{2})
	req = exchange(xs, 0, busy, now)
	for i := len(req) - 13; i < len(req); i++ {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP exchange checked mixed samples, final Root flags, cancellation and 256 steps")
}
