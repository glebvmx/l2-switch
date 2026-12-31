// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"slices"
	"testing"
)

const stagedHost = 99

type stagedEnd struct {
	bridge int
	port   uint16
}

func stagedWiring(t *testing.T, ids []uint64, cables []cable) map[stagedEnd]stagedEnd {
	t.Helper()
	peers := make(map[stagedEnd]stagedEnd)
	for _, c := range cables {
		a := stagedEnd{slices.Index(ids, c.a), c.p}
		b := stagedEnd{slices.Index(ids, c.b), c.q}
		_, usedA := peers[a]
		_, usedB := peers[b]
		if a.bridge < 0 || b.bridge < 0 || a == b || usedA || usedB || a.port == stagedHost || b.port == stagedHost {
			t.Fatalf("invalid staged cable %+v", c)
		}
		peers[a], peers[b] = b, a
	}
	return peers
}

// Expected ingress port by source (rows) and accepting bridge (columns),
// both in A, B, D order. Zero means unreachable. These paths come from
// the intended command order, independently of driver outputs.
func stagedPaths(t *testing.T, current []peerView) [3][3]uint16 {
	t.Helper()
	bClosed, dClosed := current[1].links[0].Blocked, current[2].links[0].Blocked
	switch {
	case !bClosed && dClosed: // A-B-D
		return [3][3]uint16{{stagedHost, 53, 53}, {7, stagedHost, 53}, {7, 7, stagedHost}}
	case bClosed && dClosed: // A-B, D isolated
		return [3][3]uint16{{stagedHost, 53, 0}, {7, stagedHost, 0}, {0, 0, stagedHost}}
	case bClosed && !dClosed: // B-A-D
		return [3][3]uint16{{stagedHost, 53, 7}, {7, stagedHost, 7}, {53, 53, stagedHost}}
	default:
		t.Fatal("both paths to D are open")
		return [3][3]uint16{}
	}
}

func stagedFrame(source int, vid uint16) []byte {
	return []byte{255, 255, 255, 255, 255, 255, 2, 1, 0, 0, 0, byte(source + 1),
		0x81, 0, byte(vid >> 8), byte(vid), 0x88, 0xb5, byte(source)}
}

func relayFlood(t *testing.T, clients [3]*Client, peers map[stagedEnd]stagedEnd, source int, vid uint16, frame []byte, want [3]uint16) int {
	t.Helper()
	type hop struct {
		to    stagedEnd
		frame []byte
	}
	queue := []hop{{stagedEnd{source, stagedHost}, frame}}
	var ingress [3]uint16
	var hosts [3]bool
	delivered := 0
	for i := 0; i < len(queue); i++ {
		h := queue[i]
		n := h.to.bridge
		r, err := clients[n].Receive(h.to.port, h.frame)
		if err != nil {
			t.Fatal(err)
		}
		// A cable can deliver a frame to a blocked peer, even when
		// the same bridge accepts it on a different port.
		if !r.Accepted {
			if len(r.Outputs) != 0 {
				t.Fatalf("blocked ingress %+v emitted frames", h.to)
			}
			continue
		}
		if ingress[n] != 0 || want[n] != h.to.port {
			t.Fatalf("VID %d source %d unexpected or repeated ingress %+v, prior %v, want %v", vid, source, h.to, ingress, want)
		}
		ingress[n] = h.to.port
		emitted := make(map[uint16]bool)
		for _, out := range r.Outputs {
			if !bytes.Equal(out.Bytes, frame) {
				t.Fatalf("VID %d bridge %d changed frame %x", vid, n, out.Bytes)
			}
			if out.Port == stagedHost {
				if n == source || hosts[n] {
					t.Fatalf("VID %d source %d loopback or duplicate at host %d", vid, source, n)
				}
				hosts[n] = true
				delivered++
				continue
			}
			if emitted[out.Port] {
				t.Fatalf("VID %d duplicate cable output %d/%d", vid, n, out.Port)
			}
			emitted[out.Port] = true
			next, ok := peers[stagedEnd{n, out.Port}]
			if !ok {
				t.Fatalf("unwired output %d/%d", n, out.Port)
			}
			queue = append(queue, hop{next, out.Bytes})
		}
	}
	if ingress != want {
		t.Fatalf("VID %d source %d ingress %v, want %v", vid, source, ingress, want)
	}
	for n, got := range hosts {
		if got != (n != source && want[n] != 0) {
			t.Fatalf("VID %d source %d host deliveries %v, expected paths %v", vid, source, hosts, want)
		}
	}
	return delivered
}
