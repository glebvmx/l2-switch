// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"slices"
	"testing"
)

func checkFlushEffect(t *testing.T, c *Client, selectPlan func(*Client, Response, []uint16) []byte) {
	t.Helper()
	accepted := func(r Response, err error) Response {
		t.Helper()
		if err != nil || !r.Accepted {
			t.Fatalf("unexpected rejection %+v (%v)", r, err)
		}
		return r
	}
	cfg := Config{Capacity: 16, TTL: 300}
	var links []Link
	for _, id := range []uint16{10, 20, 30} {
		cfg.Ports = append(cfg.Ports, Port{ID: id, Admin: true, VLAN: VLAN{Trunk: true, Allowed: []uint16{10, 20}}})
		links = append(links, Link{ID: id, Mode: Forward})
	}
	configure := func(seq uint64) Response {
		t.Helper()
		old := accepted(c.Snapshot())
		current := accepted(c.ApplyConfig(old.Generation, cfg))
		return accepted(c.UpdateSTP(current.Generation, seq, links))
	}
	s := configure(41)
	learn := func(port uint16, vid, host byte) Entry {
		t.Helper()
		frame := []byte{255, 255, 255, 255, 255, 255, 2, 0, 0, 0, 0, host, 0x81, 0, 0, vid, 8, 6}
		accepted(c.Receive(port, frame))
		return Entry{VID: uint16(vid), MAC: 0x020000000000 + uint64(host), Port: port, Seen: s.Now}
	}
	snapshot := func(want ...Entry) {
		t.Helper()
		got := accepted(c.Snapshot())
		if got.Generation != s.Generation || got.Sequence != s.Sequence || got.Now != s.Now || !slices.Equal(got.FDB, want) {
			t.Fatalf("snapshot %+v, want generation %d sequence %d time %d FDB %+v", got, s.Generation, s.Sequence, s.Now, want)
		}
	}
	s = accepted(c.AdvanceTime(5))
	a := learn(30, 10, 1)
	b := learn(30, 20, 1)
	keep := learn(20, 10, 2)
	learn(30, 20, 3)
	learn(20, 20, 2)
	s = accepted(c.AdvanceTime(9))
	movedOut := learn(20, 20, 3)
	movedIn := learn(10, 20, 2)
	// The same MAC can be removed on one VLAN and retained on another.
	// Only the latest location of each (VID, MAC) matters.
	plan := selectPlan(c, s, []uint16{30, 20, 10})
	bodies := checkCommands(t, c, s, plan, []uint16{30, 10}, true)
	snapshot(a, b, keep, movedOut, movedIn)
	first, last := bodies[:19], bodies[19:]
	s.Sequence++
	checkRSTPReply(t, c, first, rstpHeader(s, true).buf)
	snapshot(keep, movedOut, movedIn)
	s.Sequence++
	checkRSTPReply(t, c, last, rstpHeader(s, true).buf)
	snapshot(keep, movedOut)

	s = accepted(c.AdvanceTime(17))
	x := learn(30, 10, 1)
	y := learn(10, 20, 2)
	retry := func(want ...Entry) {
		t.Helper()
		for _, body := range [][]byte{last, first, last} {
			checkRSTPReply(t, c, body, rstpHeader(s, false).buf)
			snapshot(want...)
		}
	}
	snapshot(keep, movedOut, x, y)
	retry(keep, movedOut, x, y)
	// Both old numbers are ahead of the new counter. Only the generation
	// fence can protect the freshly learned entries in this configuration.
	s = configure(1)
	x = learn(30, 10, 1)
	y = learn(10, 20, 2)
	retry(x, y)
	t.Log("RSTP flush effect checked two VLANs, MAC moves, relearning and replay across generations")
}
