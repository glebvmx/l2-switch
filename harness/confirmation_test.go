// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"slices"
	"testing"
)

func checkConfirmation(t *testing.T, c *Client, state Response, bridge uint64, rows []clockRow,
	initial stepSample, request func([]clockRow, uint32, stepSample) []byte) {
	t.Helper()
	const generation uint64 = 1<<48 + 23
	type poll struct {
		seconds           uint32
		current, reported uint64
		observation
	}
	encode := func(xs []clockRow, a stepSample, polls ...poll) []byte {
		e := encoder{buf: request(xs, 0, a)}
		e.buf[0] = 29
		e.wide(generation)
		e.short(uint16(len(polls)))
		for _, p := range polls {
			e.word(p.seconds)
			e.wide(p.current)
			e.wide(p.reported)
			p.observation.appendTo(&e)
		}
		return e.buf
	}
	// Compare the complete final snapshot even for rejection and replay.
	// Only a successful write may override the target's normal countdown.
	type event struct {
		poll
		confirmed, pending bool
	}
	check := func(xs []clockRow, a stepSample, agreed bool, d change, hold bool, events ...event) {
		t.Helper()
		want := rstpHeader(state, true)
		want.flag(agreed)
		want.flag(false)
		want.octet(d.role)
		want.octet(d.phase)
		want.word(d.fd)
		next := slices.Clone(xs)
		var polls []poll
		for _, e := range events {
			polls = append(polls, e.poll)
			want.flag(e.confirmed)
			want.flag(e.pending)
			for i, x := range next {
				next[i] = x.after(e.seconds, nil, ignored)
			}
			if e.confirmed && !hold {
				next[1].values[2] = d.fd
			}
		}
		want.buf = append(want.buf, roleReport(bridge, []rolePort{next[0].rolePort, next[1].rolePort})...)
		for _, x := range next {
			x.appendRow(&want)
		}
		checkRSTPReply(t, c, encode(xs, a, polls...), want.buf)
	}

	// All five reported roles, four phase bit pairs and selection states,
	// matching or distinct full IDs, command generations and report stamps.
	base := poll{0, generation, generation, initial.observation}
	for phase, d := range []change{{2, 0, 512}, {2, 1, 512}, {2, 2, 0}} {
		a := initial
		a.sync, a.learn = phase == 0, phase == 2
		for role := range byte(5) {
			for bits := range 128 {
				set := func(i int) bool { return bits&(1<<i) != 0 }
				p := base
				p.seconds = 1
				p.role, p.learn, p.forward = role, set(0), set(1)
				p.selected, p.updating = set(2), set(3)
				if set(4) {
					p.local ^= 0x1000
				}
				if set(5) {
					p.reported ^= 1 << 48
				}
				if set(6) {
					p.current++
				}
				foreign := set(4) || set(5)
				match := []int{0, 1, 3}[phase] == bits&3 && bits&12 == 4
				ok := !set(6) && !foreign && role == 2 && match
				wait := !set(6) && (foreign || role == 2 && !match)
				check(rows, a, true, d, false, event{p, ok, wait})
			}
		}
	}

	learn := base
	learn.learn = true
	old := learn
	old.reported--
	old.role = 1
	applied := event{learn, true, false}
	duplicate := event{learn, false, false}
	duplicate.seconds = 1
	promote := change{2, 1, 512}
	check(rows, initial, true, promote, false, event{old, false, true}, applied, duplicate)
	for _, cancelled := range []poll{
		{0, generation + 1, generation, learn.observation},
		{0, generation, generation, observation{local: learn.local, role: 1, selected: true}},
	} {
		check(rows, initial, true, promote, false, event{cancelled, false, false}, duplicate)
	}

	// Election changes on expiry even though the observation still says Alternate.
	expiry := slices.Clone(rows)
	expiry[1].stored = true
	expiry[1].pdu = expiry[0].pdu
	expiry[1].values[3] = 256
	alternate := base
	alternate.role = 3
	discard := change{3, 0, 512}
	check(expiry, initial, false, discard, false, event{alternate, true, false})
	alternate.seconds = 1
	check(expiry, initial, false, discard, false, event{alternate, false, false}, duplicate)

	// An eligible hold keeps the live delay, even when it equals the reload
	// at issuance. A sync veto from the same initial phase must reload it.
	same := slices.Clone(rows)
	same[1].values[2] = 512
	for _, learning := range []bool{false, true} {
		a := initial
		a.open, a.learn = false, learning
		p := base
		p.learn, p.seconds = learning, 1
		d := change{2, 0, 512}
		if learning {
			d.phase = 1
		}
		check(same, a, false, d, true, event{p, true, false})
	}
	var many []event
	for range 255 {
		many = append(many, event{old, false, true})
	}
	check(rows, initial, true, promote, false, append(many, applied)...)
	req := encode(rows, initial, learn)
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkRSTPReply(t, c, encode(rows, initial, make([]poll, 257)...), []byte{2})
	t.Log("RSTP confirmation checked 1920 report cases, expiry, cancellation, replay and 256 samples")
}
