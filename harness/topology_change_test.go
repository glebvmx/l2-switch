// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

type tcInput struct {
	observation
	hello                                 uint16
	edge, wasActive, received, propagated bool
}

type tcSignal struct {
	active, detected, propagate, newInfo bool
	timer                                uint32
}

func (x tcInput) appendTo(req *encoder) {
	x.observation.appendTo(req)
	req.short(x.hello)
	req.flag(x.edge)
	req.flag(x.wasActive)
	req.flag(x.received)
	req.flag(x.propagated)
}

func tcRequest(bridge uint64, rows []clockRow, seconds uint32, x tcInput) []byte {
	req := encoder{buf: timerRequest(bridge, rows, seconds)}
	req.buf[0] = 15
	x.appendTo(&req)
	return req.buf
}

func checkTopologyChange(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	check := func(rows []clockRow, s uint32, x tcInput, d tcSignal) tcSignal {
		t.Helper()
		want := rstpHeader(state, true)
		n := len(want.buf)
		want.flag(d.active)
		want.flag(d.detected)
		want.flag(d.propagate)
		want.flag(d.newInfo)
		want.word(d.timer)
		got := checkRSTPReply(t, c, tcRequest(bridge, rows, s, x), want.buf)[n:]
		return tcSignal{got[0] == 1, got[1] == 1, got[2] == 1, got[3] == 1, be.Uint32(got[4:])}
	}
	reject := func(rows []clockRow, s uint32, x tcInput) {
		t.Helper()
		checkRSTPReply(t, c, tcRequest(bridge, rows, s, x), rstpHeader(state, false).buf)
	}

	// Keep a BPDU with TC set in storage. Only the receipt event is fresh.
	packet[4] |= 1
	rows := make([]clockRow, 5)
	for i := range rows {
		rows[i].rolePort = rolePort{advertisement{packet, 0x8001 + uint16(i), uint32(i + 1)}, true, true}
		rows[i].values[3] = 1536
	}
	be.PutUint32(rows[2].pdu[13:17], 30000)
	be.PutUint64(rows[3].pdu[17:25], bridge)
	rows[4].stored, rows[4].enabled, rows[4].values[3] = false, false, 0
	for i, role := range []byte{1, 3, 2, 4, 0} {
		for bits := range 1 << 9 {
			set := func(k int) bool { return bits&(1<<k) != 0 }
			o := observation{rows[i].local, role, set(0), set(1), set(2), set(3)}
			x := tcInput{o, 513, set(4), set(5), set(6), set(7)}
			rows[i].values[1] = 256 + uint32(bits>>8)
			switch {
			case !x.selected || x.updating || x.forward && !x.learn:
				reject(rows, 1, x)
			case i != 0 && i != 2 || x.edge || !x.forward:
				check(rows, 1, x, tcSignal{})
			default:
				// Index by (already active, propagated onto this port).
				// A fresh receipt only affects propagation to peers.
				timer := uint32(1)
				if !set(8) {
					timer = [4]uint32{769, 769, 0, 769}[(bits>>4)&2|(bits>>7)&1]
				}
				want := tcSignal{true, !x.wasActive, !x.wasActive || x.received, !x.wasActive || timer == 769, timer}
				check(rows, 1, x, want)
			}
		}
	}

	// Carry the actual replies across entry, repeated propagation, expiry,
	// receipt without a stored BPDU, loss of active state and re-entry.
	p := clockRow{rolePort: rolePort{advertisement{packet, 0x8001, 1}, true, false}}
	x := tcInput{observation: observation{p.local, 2, true, false, true, true}, hello: 512}
	for _, step := range []struct {
		seconds              uint32
		received, prop, edge bool
		want                 tcSignal
	}{
		{0, false, false, false, tcSignal{true, true, true, true, 768}},
		{1, false, true, false, tcSignal{true, false, false, false, 512}},
		{2, true, false, false, tcSignal{true, false, true, false, 0}},
		{0, false, true, false, tcSignal{true, false, false, true, 768}},
		{0, true, true, true, tcSignal{}},
		{0, false, false, false, tcSignal{true, true, true, true, 768}},
	} {
		x.received, x.propagated, x.edge = step.received, step.prop, step.edge
		got := check([]clockRow{p}, step.seconds, x, step.want)
		x.wasActive, p.values[1] = got.active, got.timer
	}

	rows[0].values[3], rows[1].values[3] = 256, 257
	rows[0].values[1], rows[1].values[1] = 256, 257
	x.local, x.role, x.propagated = rows[1].local, 3, true
	reject(rows[:2], 1, x)
	x.role = 1
	check(rows[:2], 1, x, tcSignal{true, false, false, false, 1})
	x.local, x.role, x.hello = rows[0].local, 2, 65535
	check(rows[:2], 1, x, tcSignal{true, false, false, true, 65791})
	x.hello, p.values[1] = 256, 0xffffffff
	check([]clockRow{p}, 0, x, tcSignal{true, false, false, false, 0xffffffff})
	check([]clockRow{p}, 0xffffffff, x, tcSignal{true, false, false, true, 512})
	reject(nil, 0, x)
	reject([]clockRow{p, p}, 0, x)
	x.local ^= 0x1000
	reject([]clockRow{p}, 0, x)
	x.local, x.hello = p.local, 255
	reject([]clockRow{p}, 0, x)

	many := make([]clockRow, 256)
	for i := range many {
		many[i] = p
		many[i].local += uint16(i)
	}
	x.local, x.hello = many[254].local, 256
	check(many[:255], 0, x, tcSignal{true, false, false, false, 0xffffffff})
	reject(many, 0, x)
	x.local = p.local
	req := tcRequest(bridge, []clockRow{p}, 0, x)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	for i := range 4 {
		req[len(req)-1-i] = 2
		checkRSTPReply(t, c, req, []byte{2})
		req[len(req)-1-i] = 0
	}
	t.Log("RSTP TC checked 2560 combinations, entry, receipt, propagation and tcWhile expiry")
}
