// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"os"
	"testing"
)

func TestDriverStream(t *testing.T) {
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
	accepted := func(r Response, err error) Response {
		t.Helper()
		if err != nil || !r.Accepted {
			t.Fatalf("unexpected rejection %+v (%v)", r, err)
		}
		return r
	}
	access := VLAN{PVID: U16(20), Allowed: []uint16{20}}
	trunk := VLAN{Trunk: true, Allowed: []uint16{20}}
	src := [6]byte{2, 0, 0, 0, 0, 1}
	ingress := Policy{
		Rules: []Rule{{Src: &src, VID: U16(20), EtherType: U16(0x0800), Action: IPv4}},
		IPv4: []IPRule{{
			Src: 0xc0000200, SrcPrefix: 24, Dst: 0xc6336401, DstPrefix: 32,
			Protocol: 17, SportHi: 65535, DportLo: 53, DportHi: 53, Permit: true,
		}},
	}
	cfg := Config{Capacity: 64, TTL: 300, Ports: []Port{
		{ID: 1, Admin: true, VLAN: trunk, Ingress: ingress},
		{ID: 2, Admin: true, VLAN: access},
	}}
	start := accepted(c.ApplyConfig(0, cfg))
	if start.Generation != 1 || start.Sequence != 0 {
		t.Fatalf("unexpected initial state %+v", start)
	}
	links := []Link{{ID: 1, Mode: Forward}, {ID: 2, Mode: Forward}}
	accepted(c.UpdateSTP(1, 1, links))
	accepted(c.AdvanceTime(7))
	frame := []byte{
		2, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 1, 0x81, 0, 0, 20, 8, 0,
		0x45, 0, 0, 28, 0, 0, 0x40, 0, 64, 17, 0, 0,
		192, 0, 2, 1, 198, 51, 100, 1, 0x04, 0xd2, 0, 53, 0, 8, 0, 0,
	}
	want := append(append([]byte{}, frame[:12]...), frame[16:]...)
	got := accepted(c.Receive(1, frame))
	if len(got.Outputs) != 1 || got.Outputs[0].Port != 2 || !bytes.Equal(got.Outputs[0].Bytes, want) {
		t.Fatalf("unexpected VLAN conversion %+v", got.Outputs)
	}
	if stale, err := c.ApplyConfig(0, cfg); err != nil || stale.Accepted {
		t.Fatalf("stale configuration %+v (%v)", stale, err)
	}
	batch := accepted(c.Replay(1, frame, 3))
	var sum uint64
	for range 3 {
		sum = (sum*31+2)*31 + uint64(len(want))
		for _, x := range want {
			sum = sum*31 + uint64(x)
		}
	}
	if batch.Frames != 3 || batch.Checksum != sum {
		t.Fatalf("replay %+v, expected three frames and checksum %d", batch, sum)
	}
	s := accepted(c.Snapshot())
	entry := Entry{VID: 20, MAC: 0x020000000001, Port: 1, Seen: 7}
	if len(s.FDB) != 1 || s.FDB[0] != entry || s.Sequence != 1 || s.Generation != 1 || s.Now != 7 {
		t.Fatalf("unexpected snapshot %+v", s)
	}
	checkRSTP(t, c, s)
	checkLACP(t, c, s)
	checkLLDP(t, c, s)
	checkNeighbors(t, c, s)
	if after := accepted(c.Snapshot()); len(after.FDB) != 1 || after.FDB[0] != entry ||
		after.Generation != s.Generation || after.Sequence != s.Sequence || after.Now != s.Now {
		t.Fatalf("protocol inspection changed state %+v", after)
	}
	accepted(c.AdvanceTime(8))
	frame[41] = 54 // UDP destination no longer permitted
	if denied, err := c.Receive(1, frame); err != nil || denied.Accepted || len(denied.Outputs) != 0 {
		t.Fatalf("denied packet %+v (%v)", denied, err)
	}
	if s := accepted(c.Snapshot()); len(s.FDB) != 1 || s.FDB[0] != entry {
		t.Fatalf("denied packet changed FDB %+v", s.FDB)
	}
	// Bypass the encoder to send truncated and trailing fields. A complete
	// malformed record must not clear entries or consume the next sequence.
	var flush encoder
	flush.wide(1)
	flush.wide(2)
	flush.short(1)
	for _, bad := range [][]byte{flush.buf[:17], append(flush.buf, 0)} {
		if _, err := c.exchange(flushPort, bad); err != errWire {
			t.Fatalf("malformed flush returned %v", err)
		}
		if s := accepted(c.Snapshot()); s.Sequence != 1 || len(s.FDB) != 1 || s.FDB[0] != entry {
			t.Fatalf("malformed flush changed state %+v", s)
		}
	}
	accepted(c.FlushPort(1, 2, 1))
	if s := accepted(c.Snapshot()); s.Sequence != 2 || len(s.FDB) != 0 {
		t.Fatalf("flush left state %+v", s)
	}
	accepted(c.Reset())
	if s := accepted(c.Snapshot()); s.Generation != 0 || s.Now != 0 || len(s.FDB) != 0 {
		t.Fatalf("reset left state %+v", s)
	}
	checkPortGraph(t, c)
	checkLagLink(t, c)
}
