// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

type poll struct {
	seconds uint32
	obs     []observation
}

func checkPending(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	request := func(rows []clockRow, target int, seconds uint32, frame []byte, initial []observation, polls ...poll) []byte {
		e := encoder{buf: arrivalRequest(bridge, rows, seconds, rows[target].local, frame)}
		e.buf[0] = 21
		appendObs := func(obs []observation) {
			e.short(uint16(len(obs)))
			for _, o := range obs {
				o.appendTo(&e)
			}
		}
		appendObs(initial)
		e.short(uint16(len(polls)))
		for _, p := range polls {
			e.word(p.seconds)
			appendObs(p.obs)
		}
		return e.buf
	}
	packet[4] = 0x0e
	frame := rstFrame(packet)
	a := clockRow{rolePort{advertisement{packet, 0xf001, 1}, true, true},
		[9]uint32{511, 256, 257, 1536, 255, 512, 1024, 0xffffffff, 3}}
	b, d := a, a
	b.local, b.cost, b.values[3] = 0x8002, 2, 1
	d.local, d.cost = 3, 3
	rows := []clockRow{a, b, d}
	quiet := []observation{{local: a.local, role: 1, selected: true, learn: true, forward: true},
		{local: b.local, role: 3, selected: true}, {local: d.local, role: 3, selected: true}}
	busy := slices.Clone(quiet)
	busy[1].learn, busy[2].forward = true, true
	part := slices.Clone(quiet)
	part[2].forward = true

	// The oracle refreshes just once, then advances by the sum of all
	// intervals and independently sorts the resulting path keys.
	checkRound := func(input []clockRow, target int, seconds uint32, capture []byte, action byte, initial []observation, mask []byte, polls ...poll) {
		t.Helper()
		var elapsed uint64
		for _, p := range polls {
			elapsed += uint64(p.seconds)
		}
		next := slices.Clone(input)
		ports := make([]rolePort, len(next))
		for i, x := range next {
			if i == target {
				x = x.after(seconds, capture, action)
			} else {
				x = x.after(seconds, nil, ignored)
			}
			next[i] = x.after(uint32(min(elapsed, 0xffffffff)), nil, ignored)
			ports[i] = next[i].rolePort
		}
		report := roleReport(bridge, ports)
		if report == nil {
			t.Fatal("invalid pending fixture")
		}
		result := encoder{buf: report}
		for _, x := range next {
			x.appendRow(&result)
		}
		req := request(input, target, seconds, capture, initial, polls...)
		ready := mask != nil && !slices.Contains(mask, 1)
		for _, opcode := range []byte{21, 22} {
			req[0] = opcode
			want := rstpHeader(state, true)
			if opcode == 22 {
				want.flag(ready)
				if ready {
					want.wide(bridge)
					want.short(input[target].local)
					want.buf = append(want.buf, report[:24]...)
				}
				want.flag(false) // Second take on the returned round.
			}
			want.buf = append(want.buf, result.buf...)
			present := mask != nil && !(opcode == 22 && ready)
			want.flag(present)
			if present {
				want.flag(ready)
				want.buf = append(want.buf, mask...)
			}
			checkRSTPReply(t, c, req, want.buf)
		}
		last := initial
		if len(polls) != 0 {
			last = polls[len(polls)-1].obs
		}
		checkAgreementFrame(t, c, state, req, result.buf, next, target, last, mask)
	}
	check := func(input []clockRow, target int, mask []byte, polls ...poll) {
		t.Helper()
		checkRound(input, target, 0, frame, repeated, busy, mask, polls...)
	}
	ready := []byte{0, 0, 0}
	// For the Alternate the receiving ID is 0x8002, but root.local is 0xf001.
	checkRound(rows, 0, 0, frame, repeated, quiet, ready)
	checkRound(rows, 1, 0, frame, repeated, quiet, ready)
	checkRound(rows, 1, 0, frame[:52], ignored, quiet, nil)
	without := packet
	without[4] &^= 2
	checkRound(rows, 1, 0, rstFrame(without), repeated, quiet, nil)
	check(rows, 1, []byte{0, 1, 1})
	check(rows, 1, []byte{0, 0, 1}, poll{1, part})
	check(rows, 1, ready, poll{1, part}, poll{1, quiet})
	check(rows, 1, ready, poll{0, quiet})
	check(rows, 1, ready, poll{5, quiet})
	check(rows, 1, nil, poll{5, part}, poll{1, quiet})
	check(rows, 1, nil, poll{1, part}, poll{0xffffffff, quiet})
	// Use opposing budgets on Root and Alternate. One elapsed second
	// decrements the count by one and consumes 256 Hello timer ticks.
	limited := slices.Clone(rows)
	limited[0].values[0], limited[0].values[8] = 0, 10
	for _, hello := range []uint32{0, 1, 256, 257, 0xffffffff} {
		for _, count := range []uint32{0, 1, 3, 9, 10, 11, 256, 0xffffffff} {
			limited[1].values[0], limited[1].values[8] = hello, count
			checkRound(limited, 1, 0, frame, repeated, quiet, ready)
			check(limited, 1, ready, poll{1, quiet})
		}
	}
	limited[0], limited[1] = a, b
	limited[1].values[0], limited[1].values[8] = 0, 10
	checkRound(limited, 1, 0, frame, repeated, quiet, ready)
	checkRound(limited, 0, 0, frame, repeated, quiet, ready)
	// The Alternate supplies TC while root timing comes from another row.
	timed := slices.Clone(rows)
	timed[1].values[1] = 257
	be := binary.BigEndian
	be.PutUint16(timed[0].pdu[29:], 18*256)
	be.PutUint16(timed[0].pdu[33:], 14*256)
	for _, age := range []uint16{383, 384, 16*256 + 127, 16*256 + 128} {
		be.PutUint16(timed[0].pdu[27:], age)
		check(timed, 1, ready, poll{1, quiet})
		check(timed, 1, ready, poll{2, quiet})
	}
	// A peer advertises our root ID at zero cost. Our own path wins
	// after adding the local metric, but the peer wins on this segment.
	self := b
	be.PutUint64(self.pdu[5:], bridge)
	be.PutUint32(self.pdu[13:], 0)
	checkRound([]clockRow{self}, 0, 0, rstFrame(self.pdu), repeated, quiet[1:2], []byte{0})
	for first := range 6 {
		for last := range 7 {
			var mask []byte
			if first+last < 6 {
				mask = ready
			}
			check(rows, 1, mask, poll{uint32(first), busy}, poll{uint32(last), quiet})
		}
	}

	// A still-live Alternate becomes Root. Even accurate new observations
	// cannot finish the round started under the old roles.
	moved := slices.Clone(rows)
	moved[0].values[3] = 256
	changed := slices.Clone(quiet)
	changed[0].role, changed[0].learn, changed[0].forward = 2, false, false
	changed[1].role = 1
	// Expiry during arrival establishes a new root vector. Expiry during
	// polling invalidates the old round even with the same observations.
	checkRound(moved, 1, 1, frame, recorded, changed, ready)
	check(moved, 1, nil, poll{1, changed})
	check(moved, 1, nil, poll{1, quiet})
	// Only a neighbor changes role. The target is still Root.
	neighbor := slices.Clone(quiet)
	neighbor[1].role = 2
	check(rows, 0, nil, poll{1, neighbor})
	// An already Designated neighbor's inferior message can expire
	// without changing any role or invalidating the Root's Proposal.
	stable := slices.Clone(rows)
	stable[1].pdu[5] = 0xa0
	busy[1].role = 2
	check(stable, 0, ready, poll{1, neighbor})
	busy[1].role = 3
	check(rows, 1, nil, poll{1, quiet[:2]})
	for i := range quiet {
		bad := slices.Clone(quiet)
		bad[i].updating = true
		check(rows, 1, nil, poll{0, bad})
		bad[i] = quiet[i]
		bad[i].local ^= 0x1000
		check(rows, 1, nil, poll{0, bad})
	}

	// A terminal result cannot be polled again, even at zero elapsed time.
	withTx := func(req []byte) []byte {
		return agreementFrameRequest(req, [6]byte{2, 10, 20, 30, 40, 50}, quiet[1], 22*256, 384, 16*256)
	}
	again := poll{0, quiet}
	for _, req := range [][]byte{
		request(rows, 1, 0, frame, quiet, again),
		request(rows, 1, 0, frame[:52], busy, again),
		request(rows, 1, 0, frame, busy, again, again),
		request(rows, 1, 0, frame, busy, poll{6, quiet}, again),
		request(moved, 1, 0, frame, busy, poll{1, changed}, again),
	} {
		checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
		req[0] = 22
		checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
		checkRSTPReply(t, c, withTx(req), rstpHeader(state, false).buf)
		checkRSTPReply(t, c, releaseRequest(withTx(req), 6), rstpHeader(state, false).buf)
	}
	polls := make([]poll, 257)
	for i := range polls {
		polls[i] = poll{0, busy}
	}
	check(rows, 1, []byte{0, 1, 1}, polls[:256]...)
	// Only the last poll advances time and completes discard.
	polls[255] = poll{1, quiet}
	check(rows, 1, ready, polls[:256]...)
	overflow := request(rows, 1, 0, frame, busy, polls...)
	checkRSTPReply(t, c, withTx(overflow), []byte{2})
	checkRSTPReply(t, c, releaseRequest(withTx(overflow), 6), []byte{2})
	req := request(rows, 1, 0, frame, busy, poll{1, quiet})
	for _, opcode := range []byte{21, 22} {
		req[0], overflow[0] = opcode, opcode
		checkRSTPReply(t, c, overflow, []byte{2})
		for n := range len(req) {
			checkRSTPReply(t, c, req[:n], []byte{2})
		}
		checkRSTPReply(t, c, append(req, 0), []byte{2})
	}
	t.Log("RSTP pending Proposal checked discard, cancellation, 42 interval pairs and 256 polls")
	t.Log("RSTP Agreement checked early and repeated takes, Root, Alternate and final election")
	t.Log("RSTP Agreement frame checked Root, Alternate, self, age rounding, TC and rejection")
	t.Log("RSTP transmit checked hold limits, Hello expiry, target accounting and deferred plans")
	checkWait(t, c, state, bridge, rows, quiet, request)
}
