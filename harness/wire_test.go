// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestListPresence(t *testing.T) {
	var e encoder
	e.policy(Policy{})
	e.policy(Policy{Rules: []Rule{}, IPv4: []IPRule{}})
	want := []byte{255, 255, 255, 255, 0, 0, 0, 0}
	if e.err != nil || !bytes.Equal(e.buf, want) {
		t.Fatalf("policy encoding %x (%v)", e.buf, e.err)
	}
}

func TestSnapshotWire(t *testing.T) {
	packet, err := hex.DecodeString("01" + "0000000000000001" + "0000000000000002" +
		"0000000000000003" + "0000" + "00000001" +
		"0014" + "0000021122334455" + "0004" + "0000000000000003")
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode(snapshot, packet)
	want := Entry{VID: 20, MAC: 0x021122334455, Port: 4, Seen: 3}
	if err != nil || !got.Accepted || got.Generation != 1 || got.Sequence != 2 ||
		got.Now != 3 || len(got.FDB) != 1 || got.FDB[0] != want {
		t.Fatalf("snapshot %+v (%v)", got, err)
	}
	for n := range len(packet) {
		if _, err := decode(snapshot, packet[:n]); err == nil {
			t.Fatalf("accepted snapshot truncated to %d bytes", n)
		}
	}
	if _, err := decode(snapshot, append(packet, 0)); err == nil {
		t.Fatal("accepted trailing data")
	}
}

func TestRequestBounds(t *testing.T) {
	// Local rejections cannot consume an event or require an open process.
	var c Client
	if _, err := c.Receive(1, make([]byte, maxFrame+1)); err != errLimit {
		t.Fatalf("oversized frame returned %v", err)
	}
	if _, err := c.ApplyConfig(0, Config{Ports: make([]Port, maxPorts+1)}); err != errLimit {
		t.Fatalf("oversized config returned %v", err)
	}
	for _, n := range []uint32{0, maxReplay + 1} {
		if _, err := c.Replay(1, nil, n); err != errLimit {
			t.Fatalf("replay count %d returned %v", n, err)
		}
	}
}
