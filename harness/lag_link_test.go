// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"testing"
)

func checkLagLink(t *testing.T, c *Client) {
	t.Helper()
	type mux [12]byte
	live := mux{1: 7, 5: 2, 6: 1, 7: 0x3f}
	wait := mux{1: 7, 5: 2, 6: 1, 7: 7, 10: 2, 11: 1}
	collect := mux{1: 7, 5: 2, 6: 1, 7: 0x1f}
	foreign, invalid := live, live
	foreign[1], invalid[11] = 8, 1

	ordinary := VLAN{Trunk: true, Allowed: []uint16{20, 30}}
	cfg := Config{Capacity: 16, TTL: 30, Ports: []Port{
		{ID: 1, Admin: true, VLAN: ordinary},
		{ID: 7, Admin: true, VLAN: VLAN{Trunk: true, Allowed: []uint16{20}}},
		{ID: 9, Admin: true, VLAN: ordinary},
	}}
	links := []Link{{ID: 1, Mode: Forward}, {ID: 7, Mode: Forward}, {ID: 9, Mode: Forward}}
	request := func(g, seq uint64, id uint16, enabled bool, rows ...mux) *encoder {
		var e encoder
		e.wide(g)
		e.wide(seq)
		e.short(uint16(len(links)))
		for _, l := range links {
			e.short(l.ID)
			e.octet(l.Mode)
			e.flag(l.Blocked)
		}
		e.short(id)
		e.flag(enabled)
		e.short(uint16(len(rows)))
		for i, m := range rows {
			e.short(uint16(41 + i))
			e.buf = append(e.buf, m[:]...)
		}
		return &e
	}
	ok := func(r Response, err error) Response {
		t.Helper()
		if err != nil || !r.Accepted {
			t.Fatalf("LAG event rejected %+v (%v)", r, err)
		}
		return r
	}
	frame := func(port uint16, data []byte, admitted bool, outputs ...uint16) {
		t.Helper()
		r, err := c.Receive(port, data)
		if err != nil || r.Accepted != admitted || len(r.Outputs) != len(outputs) {
			t.Fatalf("ingress %d expected %t %v, got %+v (%v)", port, admitted, outputs, r, err)
		}
		for i, id := range outputs {
			if r.Outputs[i].Port != id || !bytes.Equal(r.Outputs[i].Bytes, data) {
				t.Fatalf("expected tagged frame on %d, got %+v", id, r.Outputs[i])
			}
		}
	}
	fromLag := stagedFrame(0, 20)
	toLag := stagedFrame(1, 20)
	copy(toLag[:6], fromLag[6:12])
	count := 0
	for _, sample := range []struct {
		rows []mux
		up   bool
	}{
		{nil, false}, {[]mux{live}, true}, {[]mux{wait, live}, true},
		{[]mux{wait, collect}, false}, {[]mux{foreign}, false}, {[]mux{live, invalid}, false},
	} {
		for bits := range 8 {
			admin, enabled, blocked := bits&1 != 0, bits&2 != 0, bits&4 != 0
			for mode := Discard; mode <= Forward; mode++ {
				ok(c.Reset())
				cfg.Ports[1].Admin = admin
				ok(c.ApplyConfig(0, cfg))
				links[1] = Link{ID: 7, Mode: mode, Blocked: blocked}
				ok(c.call(57, request(1, 1, 7, enabled, sample.rows...)))
				learn := admin && enabled && !blocked && sample.up && mode != Discard
				var out []uint16
				if learn && mode == Forward {
					out = []uint16{1, 9}
				}
				frame(7, fromLag, learn, out...)
				s := ok(c.Snapshot())
				if s.Sequence != 1 || len(s.FDB) != 0 && !learn ||
					learn && (len(s.FDB) != 1 || s.FDB[0].Port != 7 || s.FDB[0].VID != 20) {
					t.Fatalf("mode %d bits %d members %v snapshot %+v", mode, bits, sample.rows, s)
				}
				if len(out) != 0 {
					frame(1, toLag, true, 7)
				} else {
					frame(1, stagedFrame(1, 20), true, 9)
				}
				count++
			}
		}
	}

	// Keep a learned unicast across member loss. A blocked hit must not
	// become a miss that floods to port 9. A flush deliberately changes it.
	ok(c.Reset())
	cfg.Ports[1].Admin = true
	ok(c.ApplyConfig(0, cfg))
	links[1] = Link{ID: 7, Mode: Forward}
	update := func(seq uint64, members ...mux) { ok(c.call(57, request(1, seq, 7, true, members...))) }
	update(1, live, live)
	frame(7, fromLag, true, 1, 9)
	frame(7, stagedFrame(0, 30), false)
	frame(1, stagedFrame(1, 30), true, 9)
	update(2, wait, live)
	frame(1, toLag, true, 7)
	update(3, wait, wait)
	frame(1, toLag, true)
	for _, bad := range []*encoder{
		request(1, 3, 7, true, live), request(2, 4, 7, true, live), request(1, 4, 8, true, live),
	} {
		if r, err := c.call(57, bad); err != nil || r.Accepted || r.Sequence != 3 {
			t.Fatalf("bad update %+v (%v)", r, err)
		}
	}
	links[1].Mode = 3
	if r, err := c.call(57, request(1, 4, 7, true, wait)); err != nil || r.Accepted || r.Sequence != 3 {
		t.Fatalf("invalid mode hidden by LAG gate %+v (%v)", r, err)
	}
	links[1].Mode = Forward
	req := request(1, 4, 7, true, live).buf
	for _, bad := range [][]byte{req[:len(req)-1], append(req, 0)} {
		if _, err := c.exchange(57, bad); err != errWire {
			t.Fatalf("malformed LAG update returned %v", err)
		}
	}
	frame(1, toLag, true)
	update(4, live)
	frame(1, toLag, true, 7)
	update(5, live, invalid)
	frame(1, toLag, true)
	ok(c.FlushPort(1, 6, 7))
	frame(1, toLag, true, 9)
	update(7, live)
	frame(1, toLag, true, 7, 9)
	ok(c.Reset())
	t.Logf("LAG link checked %d snapshots, VLAN isolation, loss, stale updates, FDB retention and flush", count)
}
