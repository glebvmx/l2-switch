// SPDX-License-Identifier: Apache-2.0
//go:build linux && amd64

package integration

import (
	"encoding/binary"
	"maps"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/glebvmx/rattler-switch/harness"
)

const disabled uint16 = 5

func profile() []harness.Port {
	access := func(id, vid uint16) harness.Port {
		return harness.Port{ID: id, Admin: true, VLAN: harness.VLAN{
			PVID: harness.U16(vid), Allowed: []uint16{vid},
		}}
	}
	trunk := func(id uint16, pvid *uint16) harness.Port {
		return harness.Port{ID: id, Admin: true, VLAN: harness.VLAN{
			Trunk: true, PVID: pvid, Allowed: []uint16{1, 10, 20, 4094},
		}}
	}
	return []harness.Port{
		access(1, 10), access(2, 10), trunk(3, nil), access(4, 20),
		access(disabled, 10), trunk(6, harness.U16(20)),
	}
}

type key struct {
	vid uint16
	mac uint64
}

type fdb map[key]uint16

func (f fdb) add(t *testing.T, k key, port uint16) {
	t.Helper()
	if _, exists := f[k]; exists {
		t.Fatalf("duplicate FDB entry %+v", k)
	}
	f[k] = port
}

func linuxFDB(t *testing.T) fdb {
	t.Helper()
	entries := fdb{}
	raw := run(t, "bridge", "fdb", "show", "br", "br0")
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		var dev, vlan, master string
		local := false
		for i, field := range fields {
			switch field {
			case "permanent", "self", "static":
				local = true
			case "dev", "vlan", "master":
				if i+1 >= len(fields) {
					t.Fatalf("malformed FDB row: %s", line)
				}
				switch field {
				case "dev":
					dev = fields[i+1]
				case "vlan":
					vlan = fields[i+1]
				case "master":
					master = fields[i+1]
				}
			}
		}
		if local {
			continue
		}
		mac, err := net.ParseMAC(fields[0])
		if err != nil || len(mac) != 6 || master != "br0" || !strings.HasPrefix(dev, "sw") {
			t.Fatalf("unexpected dynamic FDB row: %s", line)
		}
		p, perr := strconv.ParseUint(dev[2:], 10, 16)
		v, verr := strconv.ParseUint(vlan, 10, 16)
		if perr != nil || verr != nil {
			t.Fatalf("missing bridge port or VLAN: %s", line)
		}
		entries.add(t, key{uint16(v), binary.BigEndian.Uint64(append([]byte{0, 0}, mac...))}, uint16(p))
	}
	return entries
}

func checkFDB(t *testing.T, client *harness.Client, want fdb) {
	t.Helper()
	snapshot, err := client.Snapshot()
	if err != nil || !snapshot.Accepted {
		t.Fatalf("snapshot rejected: %v", err)
	}
	got := fdb{}
	for _, entry := range snapshot.FDB {
		got.add(t, key{entry.VID, entry.MAC}, entry.Port)
	}
	linux := linuxFDB(t)
	if !maps.Equal(want, got) || !maps.Equal(want, linux) {
		t.Fatalf("FDB mismatch: driver=%v linux=%v expected=%v", got, linux, want)
	}
}

type output struct {
	port uint16
	tag  uint16 // zero means untagged
}

type step struct {
	name       string
	input, tag uint16
	src, dst   uint64
	learn      uint16 // zero means deny at ingress
	want       []output
}

func (s step) frame(seq byte, tag uint16, size int) []byte {
	b := make([]byte, 12, 18+size)
	for i := range 6 {
		b[i] = byte(s.dst >> (40 - 8*i))
		b[i+6] = byte(s.src >> (40 - 8*i))
	}
	if tag != 0 {
		b = binary.BigEndian.AppendUint16(b, 0x8100)
		b = binary.BigEndian.AppendUint16(b, tag)
	}
	b = binary.BigEndian.AppendUint16(b, 0x88b5)
	for i := range size {
		b = append(b, seq^byte(i*37))
	}
	return b
}

func trace() []step {
	const (
		a         = 0x020000000001
		b         = 0x020000000002
		c         = 0x020000000003
		d         = 0x020000000004
		e         = 0x020000000005
		f         = 0x020000000006
		unknown   = 0x0200000000ff
		broadcast = 0xffffffffffff
		multicast = 0x01005e112233
	)
	return []step{
		{"unknown unicast flood", 1, 0, a, unknown, 10, []output{{2, 0}, {3, 10}, {6, 10}}},
		{"learned unicast", 2, 0, b, a, 10, []output{{1, 0}}},
		{"tagged broadcast", 3, 10, c, broadcast, 10, []output{{1, 0}, {2, 0}, {6, 10}}},
		{"learned trunk", 1, 0, a, c, 10, []output{{3, 10}}},
		{"move MAC from access to trunk", 3, 10, b, a, 10, []output{{1, 0}}},
		{"follow moved MAC", 1, 0, a, b, 10, []output{{3, 10}}},
		{"same port learns without hairpin", 3, 10, d, b, 10, nil},
		{"same MAC in another VLAN", 4, 0, a, b, 20, []output{{3, 20}, {6, 20}}},
		{"untagged trunk PVID", 6, 0, e, a, 20, []output{{4, 0}}},
		{"PVID egress stays tagged", 4, 0, a, e, 20, []output{{6, 20}}},
		{"VLAN 20 broadcast", 3, 20, c, broadcast, 20, []output{{4, 0}, {6, 20}}},
		{"explicit tag overrides PVID", 6, 10, e, a, 10, []output{{1, 0}}},
		{"multicast flood", 1, 0, a, multicast, 10, []output{{2, 0}, {3, 10}, {6, 10}}},
		{"forbidden trunk VLAN", 3, 30, f, a, 0, nil},
		{"trunk without PVID", 3, 0, f, a, 0, nil},
		{"wrong access VLAN", 2, 20, f, a, 0, nil},
		{"disabled ingress", disabled, 0, f, a, 0, nil},
		{"disabled source not learned", 2, 0, d, f, 10, []output{{1, 0}, {3, 10}, {6, 10}}},
	}
}

func TestLinuxBridge(t *testing.T) {
	requireGuest(t)
	client, err := harness.Start(os.Getenv("RATTLER_DRIVER"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("driver shutdown: %v", err)
		}
	})
	reset, err := client.Reset()
	if err != nil || !reset.Accepted {
		t.Fatalf("reset rejected: %v", err)
	}
	ports := profile()
	cfg, err := client.ApplyConfig(reset.Generation, harness.Config{Ports: ports, Capacity: 64, TTL: 300})
	if err != nil || !cfg.Accepted {
		t.Fatalf("configuration rejected: %v", err)
	}
	links := make([]harness.Link, 0, len(ports))
	for _, p := range ports {
		link := harness.Link{ID: p.ID, Mode: harness.Forward}
		if p.ID == disabled {
			link.Mode = harness.Discard
		}
		links = append(links, link)
	}
	stp, err := client.UpdateSTP(cfg.Generation, cfg.Sequence+1, links)
	if err != nil || !stp.Accepted {
		t.Fatalf("static link states rejected: %v", err)
	}
	ends := setup(t, ports)
	learned := fdb{}
	checkFDB(t, client, learned)
	var seq byte
	comparePayload := func(event step, size int) {
		t.Helper()
		seq++
		t.Logf("%02d %s (TCI %#04x, payload %d)", seq, event.name, event.tag, size)
		in := ends[event.input]
		frame := event.frame(seq, event.tag, size)
		ingress := in.tapInput(t, frame)
		got, err := client.Receive(event.input, ingress)
		if err != nil || got.Accepted != (event.learn != 0) {
			t.Fatalf("driver ingress accepted=%v: %v", got.Accepted, err)
		}
		for _, out := range got.Outputs {
			to, ok := ends[out.Port]
			if !ok {
				t.Fatalf("invalid driver port %d", out.Port)
			}
			n, err := syscall.Write(to.tap, out.Bytes)
			if err != nil || n != len(out.Bytes) {
				t.Fatalf("TAP write %d/%d: %v", n, len(out.Bytes), err)
			}
		}
		in.linux.inject(t, frame)
		tap, linux := observe(t, ends)
		var want []harness.Output
		for _, out := range event.want {
			want = append(want, harness.Output{Port: out.port, Bytes: event.frame(seq, out.tag, size)})
		}
		checkFrames(t, "driver", got.Outputs, want)
		checkFrames(t, "TAP", tap, want)
		checkFrames(t, "Linux bridge", linux, want)
		if event.learn != 0 {
			learned[key{event.learn, event.src}] = event.input
		}
		checkFDB(t, client, learned)
	}
	compare := func(event step) {
		t.Helper()
		comparePayload(event, 46)
	}
	for _, event := range trace() {
		compare(event)
	}

	// A controller flushes one trunk. The guest kernel is the reference for
	// the FDB operation, not for RSTP signalling or the sequence fence.
	flushed, err := client.FlushPort(cfg.Generation, stp.Sequence+1, 3)
	if err != nil || !flushed.Accepted || flushed.Sequence != stp.Sequence+1 || len(flushed.Outputs) != 0 {
		t.Fatalf("port flush %+v: %v", flushed, err)
	}
	run(t, "bridge", "fdb", "flush", "dev", "sw3", "master", "dynamic")
	maps.DeleteFunc(learned, func(_ key, port uint16) bool { return port == 3 })
	if len(learned) != 5 {
		t.Fatalf("expected five entries away from port 3, got %v", learned)
	}
	checkFDB(t, client, learned)
	const a, c, d = 0x020000000001, 0x020000000003, 0x020000000004
	compare(step{"flushed VLAN 10 floods", 1, 0, a, c, 10, []output{{2, 0}, {3, 10}, {6, 10}}})
	compare(step{"flushed VLAN 20 floods", 4, 0, a, c, 20, []output{{3, 20}, {6, 20}}})
	compare(step{"moved MAC retained on access", 1, 0, a, d, 10, []output{{2, 0}}})
	compare(step{"relearn on flushed trunk", 3, 10, c, a, 10, []output{{1, 0}}})
	compare(step{"relearned destination", 1, 0, a, c, 10, []output{{3, 10}}})

	// On a two-port VLAN a flood and a unicast hit can have identical
	// outputs. A same-port hit must suppress the copy to the other trunk.
	for _, vid := range []uint16{1, 4094} {
		tag := uint16(0xf000) | vid // PCP 7, DEI 1
		compare(step{"edge VID broadcast", 3, vid, a, 0xffffffffffff, vid, []output{{6, vid}}})
		comparePayload(step{"priority to learned trunk", 6, tag, c, a, vid, []output{{3, tag}}}, 1499)
		comparePayload(step{"maximum payload", 3, tag, a, c, vid, []output{{6, tag}}}, 1500)
		compare(step{"same trunk suppressed", 3, vid, c, a, vid, nil})
	}
	t.Logf("compared %d frames, one port flush, %d dynamic entries", seq, len(learned))
}
