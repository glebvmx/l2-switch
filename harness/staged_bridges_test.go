// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"
)

// Snapshot exposes counters and FDB entries. In this fixture the only
// variable on each forwarding trunk is its blocked bit. Observe both
// ingress and egress with tagged broadcasts on each VLAN.
func readStagedBridge(t *testing.T, c *Client, want peerView, stamp uint64) (Response, peerView) {
	t.Helper()
	live := peerView{id: want.id, stamp: stamp, ports: want.ports}
	for i, p := range want.ports {
		link := Link{ID: p.ID, Mode: Forward}
		for _, vid := range p.VLAN.Allowed {
			frame := []byte{255, 255, 255, 255, 255, 255, 2, 0, 0, 0, 0, byte(p.ID),
				0x81, 0, byte(vid >> 8), byte(vid), 8, 0}
			r, err := c.Receive(p.ID, frame)
			link.Blocked = !r.Accepted
			if err != nil || link.Blocked != want.links[i].Blocked {
				t.Fatalf("bridge %d port %d VID %d ingress %+v (%v)", want.id, p.ID, vid, r, err)
			}
			// Check all eligible egress ports, including the host trunk.
			left := r.Outputs
			for _, dst := range want.links {
				if !r.Accepted || dst.ID == p.ID || dst.Blocked {
					continue
				}
				if len(left) == 0 || left[0].Port != dst.ID || !bytes.Equal(left[0].Bytes, frame) {
					t.Fatalf("bridge %d VID %d expected egress %d, got %+v", want.id, vid, dst.ID, r.Outputs)
				}
				left = left[1:]
			}
			if len(left) != 0 {
				t.Fatalf("bridge %d VID %d unexpected copies %+v", want.id, vid, left)
			}
		}
		live.links = append(live.links, link)
	}
	s, err := c.Snapshot()
	if err != nil || !s.Accepted || s.Generation != want.generation || s.Sequence != want.sequence {
		t.Fatalf("bridge %d want generation %d sequence %d, got %+v (%v)", want.id, want.generation, want.sequence, s, err)
	}
	live.generation, live.sequence = s.Generation, s.Sequence
	return s, live
}

func TestStagedBridges(t *testing.T) {
	path := os.Getenv("RATTLER_DRIVER")
	if path == "" {
		t.Skip("set RATTLER_DRIVER to the verified executable")
	}
	const a, b, d = 1, 1<<48 + 1, 1<<63 + 1
	ids := []uint64{a, b, d}
	cables := []cable{{a, b, 7, 53}, {b, d, 7, 53}, {d, a, 7, 53}}
	trunk := VLAN{Trunk: true, Allowed: []uint16{10, 4094}}
	cfg := Config{Capacity: 32, TTL: 300, Ports: []Port{
		{ID: 7, Admin: true, VLAN: trunk},
		{ID: 53, Admin: true, VLAN: trunk},
		{ID: stagedHost, Admin: true, VLAN: trunk},
	}}
	peers := stagedWiring(t, ids, cables)
	var clients [3]*Client
	var generations [3]uint64
	for i := range clients {
		c, err := Start(path)
		if err != nil {
			t.Fatal(err)
		}
		clients[i] = c
		t.Cleanup(func() {
			if err := c.Close(); err != nil {
				t.Error(err)
			}
		})
		// Distinct generations and sequences expose misrouted commands.
		for range i + 1 {
			r, err := c.ApplyConfig(generations[i], cfg)
			if err != nil || !r.Accepted {
				t.Fatalf("configure %d: %+v (%v)", ids[i], r, err)
			}
			generations[i] = r.Generation
		}
	}
	// Initially D blocks D-A. B must close B-D before D opens D-A.
	// A keeps both ports forwarding but still owes both confirmations.
	orders := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	round := uint64(1 << 56)
	completed, partial := 0, 0
	sent, delivered := 0, 0
	viaB, stopped, recovered := 0, 0, 0
	// For each blocking order, interrupt before and after delivery at
	// either bridge. The remaining two runs have no interruption.
	faults := []flushFault{{0, false}, {0, true}, {1, false}, {1, true}, {-1, false}, {-1, false}}
	var flushes flushStats
	for _, block := range orders {
		for j, enable := range orders {
			round += 4 // Two link updates and a flush follow initialization.
			t.Run(fmt.Sprintf("block%v_enable%v", block, enable), func(t *testing.T) {
				makePhase := func(phase uint64) []peerView {
					var result []peerView
					for i, id := range ids {
						seq := round + uint64(i)*1000 + phase
						stop := (id == d && phase < 2) || (id == b && phase > 0)
						result = append(result, peerView{id: id, stamp: round + phase, generation: generations[i], sequence: seq, ports: cfg.Ports,
							links: []Link{
								{ID: 7, Mode: Forward, Blocked: stop},
								{ID: 53, Mode: Forward},
								{ID: stagedHost, Mode: Forward},
							}})
					}
					return result
				}
				old, mid, goal := makePhase(0), makePhase(1), makePhase(2)
				// Restore D's block before B reopens B-D between cases.
				for _, i := range []int{2, 1, 0} {
					v := old[i]
					r, err := clients[i].UpdateSTP(v.generation, v.sequence, v.links)
					if err != nil || !r.Accepted {
						t.Fatalf("initialize %d: %+v (%v)", v.id, r, err)
					}
				}
				current := slices.Clone(old)
				observe := func(phase uint64) (Response, []byte) {
					t.Helper()
					var local Response
					var live []peerView
					for i, c := range clients {
						s, v := readStagedBridge(t, c, current[i], round+phase)
						if i == 0 {
							local = s
						}
						live = append(live, v)
					}
					paths := stagedPaths(t, current)
					for source := range clients {
						for _, vid := range trunk.Allowed {
							frame := stagedFrame(source, vid)
							if phase != 0 {
								// Only the initial broadcasts teach the unicast MACs.
								frame[7] = 2
							}
							delivered += relayFlood(t, clients, peers, source, vid, frame, paths[source])
							sent++
						}
					}
					for _, vid := range trunk.Allowed {
						if current[1].links[0].Blocked {
							// B retains the hit on blocked port 7 and must not flood.
							checkLearned(t, clients, peers, vid, 0, stagedEnd{0, 7}, stagedEnd{1, 0})
							stopped++
						} else {
							checkLearned(t, clients, peers, vid, 0, stagedEnd{0, 7}, stagedEnd{1, 7}, stagedEnd{2, stagedHost})
							viaB++
						}
					}
					op := byte(38)
					if phase == 2 {
						op = 39
					}
					return local, stagedRequest(local, op, phase == 1, 10, round, live, old, goal, cables...)
				}
				s, req := observe(0)
				commands := checkStageBatch(t, clients[0], s, req, old, mid)
				for phase, order := range [][3]int{block, enable} {
					want := mid
					if phase == 1 {
						want = goal
					}
					for step, i := range order {
						// Dispatch the returned opcode 3 body without re-encoding it.
						cmd := commands[i]
						r, err := clients[i].call(cmd[0], &encoder{buf: cmd[1:]})
						if err != nil || !r.Accepted {
							t.Fatalf("phase %d bridge %d: %+v (%v)", phase, ids[i], r, err)
						}
						current[i] = want[i]
						s, req = observe(uint64(phase + 1))
						if step < 2 {
							checkRSTPReply(t, clients[0], req, rstpHeader(s, false).buf)
							partial++
						}
					}
					if phase == 0 {
						commands = checkStageBatch(t, clients[0], s, req, mid, goal)
					} else {
						checkRSTPReply(t, clients[0], req, rstpHeader(s, true).buf)
						flushCommands := flushStagedPorts(t, clients, goal, trunk.Allowed, faults[j], &flushes)
						recovered += recoverUnicast(t, clients, peers, trunk.Allowed)
						checkFlushReplay(t, clients, peers, trunk.Allowed, flushCommands, &flushes)
						completed++
					}
				}
			})
		}
	}
	t.Logf("Staged flush checked %d undelivered commands, %d lost replies and %d rejected replays", flushes.undelivered, flushes.lost, flushes.replays)
	t.Logf("Staged unicast checked %d paths via B, %d stale stops and %d bidirectional recoveries", viaB, stopped, recovered)
	t.Logf("Staged relay checked %d tagged broadcasts and %d host deliveries on VLANs 10 and 4094", sent, delivered)
	t.Logf("Staged E2E checked %d bridge processes, %d dispatch orders and %d partial rounds", len(clients), completed, partial)
}
