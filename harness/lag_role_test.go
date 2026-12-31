// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

func checkLagRole(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	const local = 0x8007
	const epoch = 1<<48 + 7
	packet[4] = 0x0e
	a := clockRow{rolePort{advertisement{packet, local, 1}, true, true},
		[9]uint32{300, 0, 19, 1536, 0, 0, 1024, 0, 2}}
	b := a
	b.local, b.cost = 0x8009, 2
	rows := []clockRow{a, b}
	type mux [12]byte
	live := mux{1: 7, 5: 1, 6: 1, 7: 0x3f}
	wait := mux{1: 7, 5: 1, 6: 1, 7: 7, 10: 2, 11: 1}
	bad := live
	bad[11] = 1
	type poll struct {
		current, reported uint64
		role              byte
		busy, ok, pending bool
	}
	request := func(xs []clockRow, seconds uint32, admin, enabled bool, members []mux, polls ...poll) []byte {
		e := encoder{buf: timerRequest(bridge, xs, seconds)}
		e.buf[0] = 58
		e.short(local)
		e.short(7)
		e.flag(admin)
		e.flag(enabled)
		e.short(512)
		if xs[0].enabled {
			e.wide(epoch - 1)
		} else {
			e.wide(epoch)
		}
		e.short(uint16(len(members)))
		for i, m := range members {
			e.short(uint16(i + 41))
			e.buf = append(e.buf, m[:]...)
		}
		e.short(uint16(len(polls)))
		for _, p := range polls {
			e.word(0)
			e.wide(p.current)
			e.wide(p.reported)
			observation{local: local, role: p.role, selected: true, learn: p.busy, forward: p.busy}.appendTo(&e)
		}
		return e.buf
	}

	check := func(xs []clockRow, seconds uint32, admin, enabled, up bool, members []mux, polls ...poll) []clockRow {
		t.Helper()
		want := rstpHeader(state, true)
		want.flag(xs[0].enabled != up)
		next := []clockRow{xs[0].after(seconds, nil, ignored), xs[1].after(seconds, nil, ignored)}
		next[0].enabled = up
		if !up || !xs[0].enabled {
			next[0].stored, next[0].values[3] = false, 0
		}
		for _, p := range polls {
			want.flag(p.ok)
			want.flag(p.pending)
			if p.ok {
				next[0].values[2] = 512
			}
		}
		roles := roleReport(bridge, []rolePort{next[0].rolePort, next[1].rolePort})
		want.buf = append(want.buf, roles...)
		for _, x := range next {
			x.appendRow(&want)
		}
		checkRSTPReply(t, c, request(xs, seconds, admin, enabled, members, polls...), want.buf)
		return next
	}

	partial := check(rows, 1, true, true, true, []mux{wait, live})
	lost := check(partial, 0, true, true, false, []mux{wait, wait},
		poll{epoch - 1, epoch - 1, 0, true, false, true}, poll{epoch - 1, epoch - 1, 0, false, true, false})
	for _, flags := range []int{0, 1, 2} {
		check(rows, 0, flags&1 != 0, flags&2 != 0, false, []mux{live})
	}
	check(rows, 0, true, true, false, []mux{live, bad})
	check(lost, 0, true, true, false, nil)
	check(lost, 1, true, true, true, []mux{live}, poll{epoch + 1, epoch, 2, false, false, false})
	check(lost, 1, true, true, true, []mux{live}, poll{epoch, epoch, 1, false, false, false})
	restored := check(lost, 1, true, true, true, []mux{live},
		poll{epoch, epoch - 1, 2, false, false, true}, poll{epoch, epoch, 2, false, true, false},
		poll{epoch, epoch, 2, false, false, false})

	// The former Root is Designated on return. A fresh Proposal can
	// make it Root again, but its old alternate must finish discarding.
	frame := rstFrame(packet)
	for _, busy := range []bool{true, false} {
		e := encoder{buf: arrivalRequest(bridge, restored, 0, local, frame)}
		e.buf[0] = 20
		e.short(2)
		observation{local: local, role: 1, selected: true}.appendTo(&e)
		observation{local: b.local, role: 3, selected: true, learn: busy, forward: busy}.appendTo(&e)
		want, _ := arrivalReport(t, state, bridge, restored, 0, 0, frame, recorded)
		want.flag(true)
		want.flag(!busy)
		want.flag(false)
		want.flag(busy)
		checkRSTPReply(t, c, e.buf, want.buf)
	}
	req := request(rows, 0, true, true, []mux{live})
	for _, change := range [][2]uint16{{0, 7}, {2, 0}, {6, 255}} {
		malformed := append([]byte(nil), req...)
		binary.BigEndian.PutUint16(malformed[len(timerRequest(bridge, rows, 0))+int(change[0]):], change[1])
		checkRSTPReply(t, c, malformed, rstpHeader(state, false).buf)
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP LAG checked partial loss, root loss, discard confirmation, stale reports and fresh Proposal")
}
