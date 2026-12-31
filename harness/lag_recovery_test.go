// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"os"
	"testing"
)

// Port 7 is a two-member LAG, 9 the alternate path and 99 an edge host.
// Only the two non-edge ports participate in the synchronization round.
func TestLAGRecovery(t *testing.T) {
	path := os.Getenv("RATTLER_DRIVER")
	if path == "" {
		t.Skip("set RATTLER_DRIVER to the verified executable")
	}
	c, err := Start(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}()
	ok := func(r Response, err error) Response {
		t.Helper()
		if err != nil || !r.Accepted {
			t.Fatalf("unexpected rejection %+v (%v)", r, err)
		}
		return r
	}
	trunk := VLAN{Trunk: true, Allowed: []uint16{20, 30}}
	state := ok(c.ApplyConfig(0, Config{Capacity: 64, TTL: 300, Ports: []Port{
		{ID: 7, Admin: true, VLAN: VLAN{Trunk: true, Allowed: []uint16{20}}},
		{ID: 9, Admin: true, VLAN: trunk},
		{ID: 99, Admin: true, VLAN: trunk},
	}}))
	links := []Link{{ID: 7, Mode: Forward}, {ID: 9}, {ID: 99, Mode: Forward}}
	type mux [12]byte
	members := [2]mux{{1: 7, 5: 1, 6: 1, 7: 7}, {1: 7, 5: 2, 6: 1, 7: 7}}
	operate := func(i int, up, elapsed, partner, actor, left, hold, eligible byte) {
		t.Helper()
		m := members[i]
		req := append([]byte{55, 0, 7, 2, 1}, m[:]...)
		req = append(req, 0, 1, up, 0, 2, 0, elapsed, 0, partner, 0)
		want := rstpHeader(state, true)
		want.buf = append(want.buf, 0, 1)
		m[7], m[8], m[10], m[11] = actor, 1, left, hold
		want.buf = append(want.buf, m[:]...)
		got := checkRSTPReply(t, c, req, append(want.buf, eligible))
		members[i] = mux(got[len(got)-13 : len(got)-1])
	}
	appendMembers := func(e *encoder) {
		e.short(2)
		for i, m := range members {
			e.short(uint16(41 + i))
			e.buf = append(e.buf, m[:]...)
		}
	}

	const bridge = uint64(0x9000020000000009)
	packet := [36]byte{0, 0, 2, 2, 0x0c, 0x80, 0, 2, 0, 0, 0, 0, 1, 0, 0, 0x4e, 0x20,
		0x90, 0, 2, 0, 0, 0, 0, 2, 0x81, 0, 1, 0, 20, 0, 2, 0, 15, 0, 0}
	a := clockRow{rolePort: rolePort{advertisement{packet, 0x8007, 1}, true, true}}
	a.values[3] = lifetime(a.rolePort)
	b := a
	b.local, b.cost = 0x8009, 2
	rows := []clockRow{a, b}
	var wire encoder
	for _, x := range rows {
		x.appendRow(&wire)
	}
	var roles [2]byte
	timed := func(op byte, seconds uint32) encoder {
		e := encoder{buf: []byte{op}}
		e.wide(bridge)
		e.word(seconds)
		e.short(2)
		e.buf = append(e.buf, wire.buf...)
		return e
	}
	// The Go oracle predicts complete replies. Carry the driver's actual
	// rows, including BPDU bytes and timers, straight into the next request.
	report := func(req, want encoder, suffix ...byte) []byte {
		t.Helper()
		start := len(want.buf)
		want.buf = append(want.buf, roleReport(bridge, []rolePort{rows[0].rolePort, rows[1].rolePort})...)
		for _, x := range rows {
			x.appendRow(&want)
		}
		got := checkRSTPReply(t, c, req.buf, append(want.buf, suffix...))
		roles = [2]byte(got[start+24 : start+26])
		wire.buf = got[start+26 : len(got)-len(suffix)]
		return got
	}
	commit := func() {
		t.Helper()
		var e encoder
		e.wide(state.Generation)
		e.wide(state.Sequence + 1)
		e.short(3)
		for i, l := range links {
			e.short(l.ID)
			e.octet(l.Mode)
			e.flag(i < 2 && (roles[i] == 0 || roles[i] >= 3))
		}
		e.short(7)
		e.flag(true)
		appendMembers(&e)
		next := ok(c.call(57, &e))
		if next.Sequence != state.Sequence+1 || next.Generation != state.Generation {
			t.Fatalf("wrong bridge fence %+v", next)
		}
		state = next
	}

	var generation uint64 = 100
	sample := func(e *encoder, reported uint64, obs observation) {
		e.word(0)
		e.wide(generation)
		e.wide(reported)
		obs.appendTo(e)
	}
	elect := func(seconds uint32, up bool) {
		t.Helper()
		generation++
		e := timed(58, seconds)
		e.short(a.local)
		e.short(7)
		e.flag(true)
		e.flag(true)
		e.short(512)
		e.wide(generation)
		appendMembers(&e)
		edge := rows[0].enabled != up
		for i, x := range rows {
			rows[i] = x.after(seconds, nil, ignored)
		}
		want := rstpHeader(state, true)
		want.flag(edge)
		if edge {
			rows[0].enabled, rows[0].stored = up, false
			rows[0].values[3] = 0
		}
		// Preview the read-only election, then supply the observation
		// from the accepted bridge update to that same election.
		preview := e
		preview.short(0)
		got := report(preview, want)
		discard := got[len(rstpHeader(state, true).buf)] == 1
		if discard {
			links[0].Mode = Discard
		}
		commit()
		if discard {
			e.short(1)
			sample(&e, generation, observation{local: a.local, role: roles[0], selected: true,
				learn: links[0].Mode != Discard, forward: links[0].Mode == Forward})
			rows[0].values[2] = 512
			want = rstpHeader(state, true)
			want.buf = append(want.buf, 1, 1, 0)
			report(e, want)
		}
	}

	retained := stagedFrame(90, 20)
	copy(retained[:6], stagedFrame(0, 20)[6:12])
	source := 0
	// Probe both directions with fresh source addresses. Distinguish real
	// learning from acceptance, and check exact tagged bytes on every copy.
	probe := func(stage string, lagMode, backupMode byte) []observation {
		t.Helper()
		rx := func(in uint16, data []byte, accept bool, out uint16) bool {
			t.Helper()
			r, err := c.Receive(in, data)
			if err != nil || r.Accepted != accept || out == 0 && len(r.Outputs) != 0 ||
				out != 0 && (len(r.Outputs) != 1 || r.Outputs[0].Port != out || !bytes.Equal(r.Outputs[0].Bytes, data)) {
				t.Fatalf("%s ingress %d want accepted=%t out=%d, got %+v (%v)", stage, in, accept, out, r, err)
			}
			return len(r.Outputs) != 0
		}
		var lag, backup uint16
		if lagMode == Forward {
			lag = 7
		}
		if backupMode == Forward {
			backup = 9
		}
		rx(99, stagedFrame(90, 20), true, lag+backup) // At most one forwarding path.
		rx(99, stagedFrame(90, 30), true, backup)
		rx(7, stagedFrame(80, 30), false, 0)
		obs := make([]observation, 2)
		var mac [2]uint64
		modes := [2]byte{lagMode, backupMode}
		for i, mode := range modes {
			data := stagedFrame(source, 20)
			source++
			mac[i] = 0x020100000000 + uint64(data[11])
			var host uint16
			if mode == Forward {
				host = 99
			}
			obs[i] = observation{local: rows[i].local, role: roles[i], selected: true}
			obs[i].forward = rx(links[i].ID, data, mode != Discard, host)
		}
		// A blocked hit must not flood to the backup. With only one
		// forwarding path, the output alone cannot establish retention.
		rx(99, retained, true, lag)
		fdb := make(map[uint64]uint16)
		for _, entry := range ok(c.Snapshot()).FDB {
			if entry.Port == 7 && entry.VID != 20 {
				t.Fatalf("%s LAG learned forbidden VLAN %+v", stage, entry)
			}
			if entry.VID == 20 {
				fdb[entry.MAC] = entry.Port
			}
		}
		if fdb[0x020100000001] != 7 {
			t.Fatalf("%s lost first LAG destination in VLAN 20: %v", stage, fdb)
		}
		for i, mode := range modes {
			port, learned := fdb[mac[i]]
			if learned != (mode != Discard) || learned && port != links[i].ID {
				t.Fatalf("%s port %d mode %d learned=%t on %d", stage, links[i].ID, mode, learned, port)
			}
			obs[i].learn = learned
		}
		return obs
	}

	// Preview the command with an old report. Only the matching confirmation
	// permits the controller to publish the requested phase to the bridge.
	phase := func(i int, target byte, stale bool) {
		t.Helper()
		generation++
		before := links[i].Mode
		obs := observation{local: rows[i].local, role: roles[i], selected: true, learn: before == Learn}
		e := timed(29, 0)
		e.flag(false)
		obs.appendTo(&e)
		e.short(512)
		e.buf = append(e.buf, 0, 0, 0, 1, 1)
		e.wide(0)
		e.wide(0)
		e.short(0)
		e.wide(generation)
		obs.learn, obs.forward = true, target == Forward
		var delay uint32
		if target == Learn {
			delay = 512
		}
		want := rstpHeader(state, true)
		want.buf = append(want.buf, 0, 0, roles[i], target)
		want.word(delay)
		if stale {
			preview := e
			preview.short(1)
			sample(&preview, generation-1, obs)
			want.buf = append(want.buf, 0, 1)
			report(preview, want)
			probe("stale confirmation", Discard, Discard)
			e.short(2)
			sample(&e, generation-1, obs)
		} else {
			e.short(1)
		}
		sample(&e, generation, obs)
		want.buf = append(want.buf, 1, 0)
		rows[i].values[2] = delay
		got := report(e, want)
		if got[len(want.buf)-2] == 1 { // Last sample confirmed.
			links[i].Mode = got[len(rstpHeader(state, true).buf)+3]
			commit()
		}
	}

	operate(0, 1, 0, 24, 63, 0, 0, 1)
	operate(1, 1, 0, 24, 63, 0, 0, 1)
	elect(0, true)
	probe("both active", Forward, Discard)
	operate(0, 0, 0, 0, 7, 2, 1, 0)
	elect(0, true)
	probe("one survivor", Forward, Discard)
	operate(1, 0, 0, 0, 7, 2, 1, 0)
	elect(0, false)
	probe("last loss", Discard, Discard)
	phase(1, Learn, false)
	probe("backup learning", Discard, Learn)
	phase(1, Forward, false)
	probe("backup root", Discard, Forward)
	operate(0, 1, 1, 24, 7, 1, 1, 0)
	elect(1, false)
	probe("WTR", Discard, Forward)
	operate(0, 1, 1, 8, 31, 0, 0, 1)
	elect(1, false)
	probe("collecting only", Discard, Forward)
	operate(0, 1, 0, 24, 63, 0, 0, 1)
	elect(0, true)
	obs := probe("restored without Proposal", Discard, Forward)

	// A fresh Proposal changes the root. Apply the actual discard mask
	// before rechecking synchronization with the resulting observations.
	e := timed(20, 0)
	e.short(a.local)
	packet[4] |= 2 // A new Proposal on the restored port.
	frame := rstFrame(packet)
	e.short(uint16(len(frame)))
	e.buf = append(e.buf, frame...)
	obs[0].role, obs[1].role = 1, 3 // Expected post-Proposal roles.
	e.short(2)
	for _, o := range obs {
		o.appendTo(&e)
	}
	rows[0] = rows[0].after(0, frame, recorded)
	want := rstpHeader(state, true)
	want.octet(recorded)
	got := report(e, want, 1, 0, 0, 1)
	mask := got[len(got)-2:]
	for i, discard := range mask {
		if discard == 1 {
			links[i].Mode = Discard
		}
	}
	commit()
	obs = probe("synchronizing", Discard, Discard)
	ports := []rolePort{rows[0].rolePort, rows[1].rolePort}
	ready := rstpHeader(state, true)
	checkRSTPReply(t, c, syncRequest(bridge, ports, a.local, obs), append(ready.buf, 1, 0, 0))
	phase(0, Learn, true)
	probe("learning", Learn, Discard)
	phase(0, Forward, false)
	probe("recovered", Forward, Discard)
	t.Log("LAG recovery E2E checked Mux, failover, WTR, Proposal sync, phase confirmation, VLAN and FDB")
}
