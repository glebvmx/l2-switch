// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"slices"
	"testing"
)

type tcEvent struct {
	issue bool
	control
	elapsed                   uint32
	issued, current, reported uint64
	report                    observation
	pending, confirmed        bool
	stamp                     uint64
	ports                     []targetPort
	propagate                 bool
}

func checkConfirmedTc(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = 0x9000020000000009
	const generation = 1<<48 + 77
	type event = tcEvent
	rows := []clockRow{
		{rolePort{advertisement{packet, 0x8001, 1}, true, false}, [9]uint32{421, 0, 0, 0, 0, 0, 0, 0, 5}},
		{rolePort{advertisement{packet, 0x9002, 2}, true, false}, [9]uint32{765, 0, 0, 0, 0, 0, 0, 99, 9}},
	}
	command := func(i int, role byte, active bool, g uint64) event {
		o := observation{rows[i].local, role, true, false, true, false}
		a := control{observation: o, delay: 256, sync: !active, rapid: true}
		o.learn, o.forward = active, active
		return event{issue: true, control: a, issued: g, current: g, reported: g, report: o, confirmed: true}
	}
	encode := func(xs []clockRow, initial uint32, hello uint16, events []event) []byte {
		e := encoder{buf: timerRequest(bridge, xs, initial)}
		e.buf[0] = 30
		e.short(hello)
		e.short(uint16(len(events)))
		for _, p := range events {
			e.flag(p.issue)
			if p.issue {
				e.wide(p.issued)
				p.observation.appendTo(&e)
				e.short(p.delay)
				e.flag(p.sync)
				e.flag(p.disputed)
				e.flag(p.reRoot)
				e.flag(p.rapid)
				e.flag(true)
				e.wide(0)
				e.wide(0)
			}
			e.word(p.elapsed)
			e.wide(p.current)
			e.wide(p.reported)
			p.report.appendTo(&e)
			if p.ports != nil {
				e.buf[0] = 31
				if p.propagate {
					e.buf[0] = 32
				}
				e.wide(p.stamp)
				e.short(uint16(len(p.ports)))
				for _, port := range p.ports {
					e.wide(port.stamp)
					port.observation.appendTo(&e)
					e.flag(port.edge)
				}
			}
		}
		return e.buf
	}
	// The oracle uses a map keyed by full ID. Only a confirmed sample
	// updates activity. Compare every event and the entire final snapshot.
	oracle := func(state Response, ids []uint16, xs []clockRow, initial uint32, hello uint16, events ...event) []byte {
		t.Helper()
		next := slices.Clone(xs)
		for i, x := range next {
			next[i] = x.after(initial, nil, ignored)
		}
		active := map[uint16]bool{}
		want := rstpHeader(state, true)
		flush := func(ports []uint16) {
			if ids != nil {
				want.wide(state.Generation)
				want.short(uint16(len(ports)))
				for _, id := range ports {
					want.short(id)
				}
			}
		}
		for _, p := range events {
			for i, x := range next {
				next[i] = x.after(p.elapsed, nil, ignored)
			}
			want.flag(p.pending)
			want.flag(p.confirmed)
			if !p.confirmed {
				want.buf = append(want.buf, make([]byte, len(p.ports))...)
				if p.propagate {
					want.buf = append(want.buf, make([]byte, len(p.ports))...)
				}
				flush(nil)
				continue
			}
			id := p.report.local
			i := slices.IndexFunc(next, func(x clockRow) bool { return x.local == id })
			timers := &next[i].values
			on := p.report.forward
			entry := on && !active[id]
			active[id] = on
			if on {
				timers[2] = 0
				if entry && timers[1] == 0 {
					timers[1] = uint32(hello) + 256
				}
			} else {
				timers[2] = 256
				timers[1] = 0
			}
			want.flag(on)
			want.flag(entry)
			want.flag(entry)
			want.flag(entry)
			want.word(timers[1])
			var starts []byte
			var ports []uint16
			for j, port := range p.ports {
				eligible := (port.role == 1 || port.role == 2) && !port.edge && port.forward
				selected := entry && i != j && eligible
				want.flag(selected)
				if selected && ids != nil {
					ports = append(ports, ids[j])
				}
				if p.propagate {
					var request byte
					if selected && next[j].values[1] == 0 {
						next[j].values[1] = uint32(hello) + 256
						request = 1
					}
					starts = append(starts, request)
				}
			}
			want.buf = append(want.buf, starts...)
			flush(ports)
		}
		ports := make([]rolePort, len(next))
		for i, x := range next {
			ports[i] = x.rolePort
		}
		want.buf = append(want.buf, roleReport(bridge, ports)...)
		for _, x := range next {
			x.appendRow(&want)
		}
		return want.buf
	}
	checkAt := func(xs []clockRow, initial uint32, hello uint16, events ...event) {
		t.Helper()
		checkRSTPReply(t, c, encode(xs, initial, hello, events), oracle(state, nil, xs, initial, hello, events...))
	}

	check := func(xs []clockRow, hello uint16, events ...event) {
		t.Helper()
		checkAt(xs, 0, hello, events...)
	}

	// All five-command traces over two ports and two activity states.
	// A duplicate report advances time after each command so the delay
	// expires before another promotion. The TC timer can expire separately.
	for bits := range 1024 {
		var events []event
		for i := range 5 {
			k := bits >> (2 * i)
			e := command(k&1, 2, k&2 != 0, generation+uint64(i))
			replay := e
			replay.issue, replay.confirmed, replay.elapsed = false, false, 1
			events = append(events, e, replay)
		}
		check(rows, 512, events...)
	}
	first := command(1, 2, true, generation)
	// An old command cannot be revived by a report matching the current
	// generation. The initial interval and poll interval tick separately.
	superseded := first
	superseded.issued--
	superseded.confirmed = false
	check(rows, 512, superseded, first)
	timed := slices.Clone(rows)
	timed[1].values[1], timed[1].values[2] = 513, 256
	oneSecond := first
	oneSecond.elapsed = 1
	checkAt(timed, 1, 512, oneSecond)
	again := command(1, 2, true, generation+1)
	again.elapsed = 3
	// A failed discard must not re-arm detection. A later valid report
	// for the same command can complete it exactly once.
	discard := command(1, 2, false, generation+1)
	retry := discard
	retry.issue = false
	after := command(1, 2, true, generation+2)
	for _, alter := range []func(*event){
		func(p *event) { p.reported ^= 1 << 48 },
		func(p *event) { p.report.local ^= 0x1000 },
		func(p *event) { p.report.updating = true },
		func(p *event) { p.report.learn = true },
	} {
		wait := discard
		alter(&wait)
		wait.confirmed, wait.pending = false, true
		check(rows, 256, first, wait, after)
		check(rows, 256, first, wait, retry)
	}
	for _, roleChange := range []bool{false, true} {
		stale := retry
		stale.confirmed = false
		if roleChange {
			stale.report.role = 1
		} else {
			stale.current++
		}
		wait := discard
		wait.pending, wait.confirmed, wait.reported = true, false, generation
		closed := retry
		closed.confirmed = false
		check(rows, 512, first, wait, stale, closed, after)
	}
	check(rows, 512, first, again)
	learning := discard
	learning.sync, learning.learn, learning.report.learn = false, false, true
	check(rows, 512, first, learning)
	// Expiry changes the elected role on the exact confirmation tick.
	root := slices.Clone(rows)
	root[0].stored = true
	root[0].values[3] = 256
	lead := command(0, 1, true, generation)
	check(root, 65535, lead)
	lead.elapsed, lead.confirmed = 1, false
	check(root, 512, lead)
	for _, left := range []uint32{256, 257} {
		initial := slices.Clone(rows)
		initial[1].values[1] = left
		p := first
		p.elapsed = 1
		check(initial, 65535, p)
	}
	var long []event
	for i := range 256 {
		long = append(long, command(i%2, 2, true, generation+uint64(i)))
	}
	check(rows, 512, long...)
	reject := func(hello uint16, events ...event) {
		t.Helper()
		checkRSTPReply(t, c, encode(rows, 0, hello, events), rstpHeader(state, false).buf)
	}
	reject(255, first)
	bad := first
	bad.rapid = false
	reject(512, first, bad)
	bad = first
	bad.local ^= 0x1000
	reject(512, bad)
	req := encode(rows, 0, 512, []event{first, again})
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkRSTPReply(t, c, encode(rows, 0, 512, nil), []byte{2})
	checkRSTPReply(t, c, encode(rows, 0, 512, append(long, first)), []byte{2})
	checkConfirmedTargets(t, c, state, packet, first, check, encode)
	checkFlushMap(t, c, state, packet, first, encode, oracle)
	t.Log("RSTP confirmed TC checked 1024 two-port traces, stale reports, expiry and 256 samples")
}
