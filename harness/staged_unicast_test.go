// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"slices"
	"testing"
)

// A sends to D. Both D and B send to A using the initial broadcast MACs.
func stagedUnicast(source int, vid uint16) []byte {
	frame := stagedFrame(source, vid)
	dst := 0
	if source == 0 {
		dst = 2
	}
	copy(frame[:6], stagedFrame(dst, vid)[6:12])
	return frame
}

// The expected path lists each bridge and its sole output. Zero means
// accepted ingress with no output, even to a local host.
func checkLearned(t *testing.T, clients [3]*Client, peers map[stagedEnd]stagedEnd, vid uint16, source int, path ...stagedEnd) {
	t.Helper()
	want := stagedUnicast(source, vid)
	frame := want
	in := stagedEnd{source, stagedHost}
	for i, out := range path {
		r, err := clients[in.bridge].Receive(in.port, frame)
		if in.bridge != out.bridge || err != nil || !r.Accepted {
			t.Fatalf("VID %d ingress %+v want path %v, got %+v (%v)", vid, in, path, r, err)
		}
		if out.port == 0 {
			if i != len(path)-1 || len(r.Outputs) != 0 {
				t.Fatalf("VID %d expected stop at %+v, got %+v", vid, in, r.Outputs)
			}
			return
		}
		if len(r.Outputs) != 1 || r.Outputs[0].Port != out.port || !bytes.Equal(r.Outputs[0].Bytes, want) {
			t.Fatalf("VID %d ingress %+v want %+v, got %+v", vid, in, out, r.Outputs)
		}
		if out.port == stagedHost && i == len(path)-1 {
			return
		}
		var ok bool
		in, ok = peers[out]
		if !ok {
			t.Fatalf("missing cable at %+v", out)
		}
		frame = r.Outputs[0].Bytes
	}
	t.Fatalf("unterminated learned path %v", path)
}

func recoverUnicast(t *testing.T, clients [3]*Client, peers map[stagedEnd]stagedEnd, vids []uint16) int {
	t.Helper()
	// D's stale entry for A stays in place until a frame moves it.
	checkAOnD := func(moved int) {
		t.Helper()
		s, err := clients[2].Snapshot()
		if err != nil || !s.Accepted {
			t.Fatalf("D snapshot %+v (%v)", s, err)
		}
		for i, vid := range vids {
			port := uint16(53)
			if i < moved {
				port = 7
			}
			if !slices.Contains(s.FDB, Entry{VID: vid, MAC: 0x020100000001, Port: port, Seen: s.Now}) {
				t.Fatalf("D expected A on VID %d port %d, got %+v", vid, port, s.FDB)
			}
		}
	}
	checkAOnD(0)
	for i, vid := range vids {
		// A misses D and floods to both B and D. D learns A on 7 instead
		// of 53. Its reply teaches A the direct path to D on 53.
		relayFlood(t, clients, peers, 0, vid, stagedUnicast(0, vid), [3]uint16{stagedHost, 53, 7})
		checkAOnD(i + 1)
		checkLearned(t, clients, peers, vid, 2, stagedEnd{2, 7}, stagedEnd{0, stagedHost})
		checkLearned(t, clients, peers, vid, 0, stagedEnd{0, 53}, stagedEnd{2, stagedHost})
	}
	return len(vids)
}
