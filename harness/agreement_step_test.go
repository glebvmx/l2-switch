// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

type stepSample struct {
	control
	epoch, captured uint64
	p2p, open       bool
	frame           []byte
}

// Build the proposing bridge's election from a separate upstream port.
// The target is the second row and has a different timer from the first.
func checkAgreementStep(t *testing.T, c *Client, state Response, sent proposalPort, offer [36]byte, root, alternate []byte) {
	t.Helper()
	be := binary.BigEndian
	up := clockRow{rolePort{advertisement{offer, 0x8001, 1}, true, true},
		[9]uint32{511, 512, 0, 1536, 0, 257, 256, 0xffffffff, 3}}
	be.PutUint64(up.pdu[17:], sent.root)
	be.PutUint32(up.pdu[13:], sent.cost-1)
	up.pdu[4] = 0x0c
	target := clockRow{rolePort{advertisement{offer, sent.obs.local, 2}, true, false},
		[9]uint32{257, 0, 257, 0, 257, 0, 99, 128, 2}}
	rows := []clockRow{up, target}
	current := stepSample{control{observation: sent.obs, delay: 512, rapid: true}, sent.epoch, sent.epoch, true, true, root}
	request := func(xs []clockRow, seconds uint32, a stepSample) []byte {
		e := encoder{buf: timerRequest(sent.bridge, xs, seconds)}
		e.buf[0] = 28
		e.flag(a.open)
		if a.open {
			sent.appendTo(&e)
			wire := rstFrame(offer)
			e.short(uint16(len(wire)))
			e.buf = append(e.buf, wire...)
		}
		a.observation.appendTo(&e)
		e.short(a.delay)
		e.flag(a.sync)
		e.flag(a.disputed)
		e.flag(a.reRoot)
		e.flag(a.rapid)
		e.flag(a.p2p)
		e.wide(a.epoch)
		e.wide(a.captured)
		e.short(uint16(len(a.frame)))
		return append(e.buf, a.frame...)
	}
	check := func(xs []clockRow, seconds uint32, a stepSample, agreed, pending bool) {
		t.Helper()
		next := slices.Clone(xs)
		ports := make([]rolePort, len(xs))
		for i, x := range xs {
			next[i] = x.after(seconds, nil, ignored)
			ports[i] = next[i].rolePort
		}
		report := roleReport(sent.bridge, ports)
		role := report[25]
		if agreed && (role != 2 || be.Uint64(report) != sent.root || be.Uint32(report[8:]) != sent.cost) {
			t.Fatal("invalid Agreement fixture")
		}
		a.agreed = agreed
		timers := next[1].values
		d := change{role, 0, uint32(a.delay)}
		if a.role == role {
			d = phaseTable(a.control, timers[2], timers[4] != 0, next[0].values[4] != 0, timers[5] != 0)
		}
		want := rstpHeader(state, true)
		want.flag(agreed)
		want.flag(pending)
		want.octet(d.role)
		want.octet(d.phase)
		want.word(d.fd)
		want.buf = append(want.buf, report...)
		for _, x := range next {
			x.appendRow(&want)
		}
		checkRSTPReply(t, c, request(xs, seconds, a), want.buf)
	}

	// At 257 ticks the first second leaves one tick. At 256 the ordinary
	// transition can advance without any receipt. Vetoes always take priority.
	for _, fd := range []uint32{256, 257} {
		rows[1].values[2] = fd
		for bits := range 256 {
			set := func(i int) bool { return bits&(1<<i) != 0 }
			a := current
			a.learn, a.forward = set(0), set(1)
			a.sync, a.disputed, a.reRoot = set(2), set(3), set(4)
			a.rapid, a.p2p, a.open = set(5), set(6), set(7)
			live := a.open && a.rapid && a.p2p && (!a.forward || a.learn)
			check(rows, 1, a, live, false)
			a.captured--
			check(rows, 1, a, false, live)
			a.epoch++
			check(rows, 1, a, false, false)
		}
	}

	learning := current
	learning.learn = true
	learning.frame = alternate
	check(rows, 1, learning, true, false)
	for _, bad := range [][]byte{nil, root[:52], rstFrame(offer)} {
		a := learning
		a.frame = bad
		check(rows, 1, a, false, true)
	}
	for _, change := range []func(*stepSample){
		func(a *stepSample) { a.role = 1 },
		func(a *stepSample) { a.selected = false },
		func(a *stepSample) { a.updating = true },
		func(a *stepSample) { a.epoch++ },
	} {
		a := learning
		change(&a)
		check(rows, 1, a, false, false)
	}
	// The target stays Designated but the root changes at the exact tick.
	expiring := slices.Clone(rows)
	expiring[0].values[3] = 256
	check(expiring, 0, learning, true, false)
	check(expiring, 1, learning, false, false)
	different := slices.Clone(rows)
	different[0].cost++
	check(different, 1, learning, false, false)
	// Same elected vector, but the target is Alternate until its own
	// information expires. The Designated observation alone is insufficient.
	other := slices.Clone(rows)
	other[1].stored = true
	other[1].pdu = up.pdu
	other[1].values[3] = 256
	check(other, 0, learning, false, false)
	// Feed the cancelled state back when the port returns to Designated.
	cancelled := learning
	cancelled.open = false
	check(other, 1, cancelled, false, false)
	recovered := learning
	recovered.epoch++
	check(other, 1, recovered, false, false)
	other[1].enabled, other[1].stored, other[1].values[3] = false, false, 0
	check(other, 1, learning, false, false)
	// Root acceleration remains independent of the received Agreement.
	other[1] = up
	other[1].local = sent.obs.local
	other[1].values[2], other[1].values[5] = 257, 0
	other[0].cost = 2
	asRoot := learning
	asRoot.role = 1
	check(other, 1, asRoot, false, false)

	reject := func(xs []clockRow, a stepSample) {
		t.Helper()
		checkRSTPReply(t, c, request(xs, 1, a), rstpHeader(state, false).buf)
	}
	a := current
	a.delay = 255
	reject(rows, a)
	a = current
	a.local ^= 0x1000
	reject(rows, a)
	reject(rows[:1], current)
	bad := slices.Clone(rows)
	bad[1].values[3] = 1
	reject(bad, current)
	req := request(rows, 1, current)
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkConfirmation(t, c, state, sent.bridge, rows, current, request)
	t.Log("RSTP Agreement step checked 1536 guard cases, stale epochs, expiry and reelection")
}
