// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"slices"
	"testing"
)

type peerView struct {
	id, stamp, generation, sequence uint64
	ports                           []Port
	links                           []Link
}

type cable struct {
	a, b uint64
	p, q uint16
}

func encodeGraphLinks(e *encoder, links []Link) {
	e.short(uint16(len(links)))
	for _, l := range links {
		e.short(l.ID)
		e.octet(l.Mode)
		e.flag(l.Blocked)
	}
}

func encodeGraphSnapshots(e *encoder, peers []peerView) {
	e.short(uint16(len(peers)))
	for _, v := range peers {
		e.wide(v.id)
		e.wide(v.stamp)
		e.wide(v.generation)
		e.wide(v.sequence)
		e.word(32)
		e.wide(300)
		e.short(uint16(len(v.ports)))
		for _, p := range v.ports {
			e.port(p)
		}
		encodeGraphLinks(e, v.links)
	}
}

func graphRequest(s Response, vid uint16, local, stamp uint64, peers []peerView, cs ...cable) []byte {
	var e encoder
	e.octet(36)
	e.short(vid)
	e.wide(stamp)
	e.wide(local)
	e.wide(s.Generation)
	e.wide(s.Sequence)
	encodeGraphSnapshots(&e, peers)
	e.short(uint16(len(cs)))
	for _, x := range cs {
		e.wide(x.a)
		e.short(x.p)
		e.wide(x.b)
		e.short(x.q)
	}
	return e.buf
}

func stagedRequest(s Response, op byte, release bool, vid uint16, round uint64, live, old, goal []peerView, cs ...cable) []byte {
	e := encoder{buf: graphRequest(s, vid, live[0].id, live[0].stamp, live[1:], cs...)}
	e.buf[0] = op
	if op == 38 {
		e.flag(release)
	}
	e.wide(round)
	e.wide(round + 1)
	e.wide(round + 2)
	e.short(uint16(len(old)))
	for i, v := range old {
		e.wide(v.id)
		e.wide(v.generation)
		e.wide(v.sequence)
		encodeGraphLinks(&e, v.links)
		encodeGraphLinks(&e, goal[i].links)
	}
	return e.buf
}

// Compare the entire batch before returning the driver's actual command bodies.
func checkStageBatch(t *testing.T, c *Client, s Response, req []byte, live, want []peerView) [][]byte {
	t.Helper()
	e := rstpHeader(s, true)
	e.short(uint16(len(live)))
	type span struct{ start, end int }
	spans := make([]span, len(live))
	for i, v := range live {
		e.wide(v.id)
		spans[i].start = len(e.buf)
		e.octet(updateSTP)
		e.wide(v.generation)
		e.wide(v.sequence + 1)
		encodeGraphLinks(&e, want[i].links)
		spans[i].end = len(e.buf)
	}
	got := checkRSTPReply(t, c, req, e.buf)
	commands := make([][]byte, len(live))
	for i, b := range spans {
		commands[i] = got[b.start:b.end]
	}
	return commands
}

func checkPortGraph(t *testing.T, c *Client) {
	t.Helper()
	const local, b, d, round = 1, 1<<48 + 1, 1<<63 + 1, 1<<56 + 7
	request := func(s Response, vid uint16, peers []peerView, cs ...cable) []byte {
		return graphRequest(s, vid, local, round, peers, cs...)
	}
	var s Response // TestDriverStream has just reset this bridge.
	reject := func(req []byte) { t.Helper(); checkRSTPReply(t, c, req, rstpHeader(s, false).buf) }
	check := func(req []byte, ws ...wire) {
		t.Helper()
		want := rstpHeader(s, true)
		want.flag(acyclic(ws))
		want.short(uint16(len(ws)))
		for _, w := range ws {
			want.wide(w.a)
			want.wide(w.b)
		}
		checkRSTPReply(t, c, req, want.buf)
	}
	apply := func(v peerView) {
		t.Helper()
		r, err := c.ApplyConfig(s.Generation, Config{Capacity: 32, TTL: 300, Ports: v.ports})
		if err != nil || !r.Accepted {
			t.Fatalf("config %+v (%v)", r, err)
		}
		s = r
		reject(request(s, 10, nil)) // no link snapshot
		s, err = c.UpdateSTP(s.Generation, v.sequence, v.links)
		if err != nil || !s.Accepted {
			t.Fatalf("links %+v (%v)", s, err)
		}
	}
	view := func(id uint64, n int) peerView {
		v := peerView{id: id, stamp: round, generation: 9, sequence: 1<<40 + 11}
		allowed := []uint16{10, 20}
		if n&1 != 0 {
			allowed = []uint16{20}
		}
		for _, port := range []uint16{7, 53} {
			v.ports = append(v.ports, Port{ID: port, Admin: n&2 == 0, VLAN: VLAN{Trunk: true, Allowed: allowed}})
			v.links = append(v.links, Link{ID: port, Mode: uint8(n / 8), Blocked: n&4 != 0})
		}
		return v
	}
	ab := cable{local, b, 7, 53}
	reject(request(s, 10, nil))
	for i := range 24 {
		apply(view(local, i))
		for j := range 24 {
			req := request(s, 10, []peerView{view(b, j)}, ab)
			// In this enumeration 16 alone enables VLAN 10, admin up,
			// role unblocked and forwarding mode simultaneously.
			if i == 16 && j == 16 {
				check(req, wire{local, b})
			} else {
				check(req)
			}
		}
	}
	a := view(local, 16)
	apply(a)
	peer := view(b, 16)
	peers := []peerView{peer, view(d, 16)}
	bc, ca := cable{b, d, 7, 53}, cable{d, local, 7, 53}
	check(request(s, 10, peers, ab, bc, ca), wire{local, b}, wire{b, d}, wire{d, local})
	check(request(s, 20, peers, ab, cable{b, local, 7, 53}), wire{local, b}, wire{b, local})
	check(request(s, 10, nil, cable{local, local, 7, 53}), wire{local, local})
	check(request(s, 30, peers, ab, bc, ca))
	peers[1].links[0].Blocked = true
	check(request(s, 10, peers, ab, bc, ca), wire{local, b}, wire{b, d})
	reject(request(s, 10, peers, ab, ca, cable{d, b, 7, 7})) // reused blocked endpoint
	reject(request(s, 10, peers, ab, bc, cable{d, local, 7, 99}))
	reject(request(s, 10, peers, ab, cable{b, b, 7, 7}))
	reject(request(s, 10, peers, ab, cable{b, local, 7, 7}))
	reject(request(s, 10, peers, cable{local, 88, 53, 7}))
	reject(request(s, 10, []peerView{peer, peer}, ab))
	reject(request(s, 10, []peerView{a}, ab))
	reject(request(s, 4095, peers))
	for _, mutate := range []func(*peerView){
		func(v *peerView) { v.stamp-- }, func(v *peerView) { v.generation = 0 }, func(v *peerView) { v.sequence = 0 },
		func(v *peerView) { v.links = v.links[:1] }, func(v *peerView) { v.links[1].ID = 7 },
		func(v *peerView) { v.links[0].Mode = 3 }, func(v *peerView) { v.ports[0].VLAN.Allowed = nil },
		func(v *peerView) { v.ports[1].Hairpin = true },
	} {
		v := view(b, 16)
		mutate(&v)
		reject(request(s, 10, []peerView{v}, ab))
	}
	access := VLAN{PVID: U16(10), Allowed: []uint16{10}}
	peer.ports[1].VLAN = access
	reject(request(s, 10, []peerView{peer}, ab))
	old := request(s, 10, []peerView{peer}, ab)
	a.ports[0].VLAN = access
	apply(a)
	reject(old)
	good := request(s, 10, []peerView{peer}, ab)
	check(good, wire{local, b})
	for i := range good {
		checkRSTPReply(t, c, good[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(slices.Clone(good), 0), []byte{2})
	a.links[0].Blocked = true
	var err error
	s, err = c.UpdateSTP(s.Generation, s.Sequence+1, a.links)
	if err != nil || !s.Accepted {
		t.Fatalf("block %+v (%v)", s, err)
	}
	reject(good)
	check(request(s, 10, []peerView{peer}, ab))
	// A blocked endpoint must not hide a forbidden hairpin on either side.
	peer.ports[1].Hairpin = true
	reject(request(s, 10, []peerView{peer}, ab))
	peer.ports[1].Hairpin = false
	a.ports[0].Hairpin = true
	apply(a)
	reject(request(s, 10, []peerView{peer}, ab))
	transition := func(old, next []peerView, end uint64, cs ...cable) []byte {
		e := encoder{buf: request(s, 10, old, cs...)}
		e.buf[0] = 37
		e.wide(end)
		encodeGraphSnapshots(&e, next)
		return e.buf
	}
	triangle := func(bits int, stamp uint64) []peerView {
		vs := []peerView{view(local, 16), view(b, 16), view(d, 16)}
		for i := range vs {
			vs[i].stamp = stamp
			for j := range vs[i].links {
				vs[i].links[j].Blocked = bits&(1<<(2*i+j)) == 0
			}
		}
		return vs
	}
	const end = round + 1
	// Enumerate every intermediate snapshot independently of the driver.
	// In particular 0b010101 -> 0b101010 has two empty graphs but can
	// temporarily forward on every cable.
	for from := range 64 {
		start := triangle(from, round)
		apply(start[0])
		for to := range 64 {
			var seen [3]bool
			cycle := false
			for changed := range 64 {
				mask := from&^changed | to&changed
				for i, pair := range []int{1<<0 | 1<<3, 1<<2 | 1<<5, 1<<4 | 1<<1} {
					seen[i] = seen[i] || mask&pair == pair
				}
				cycle = cycle || mask == 63
			}
			var want []wire
			for i, x := range []cable{ab, bc, ca} {
				if seen[i] {
					want = append(want, wire{x.a, x.b})
				}
			}
			if acyclic(want) == cycle {
				t.Fatalf("cycle mismatch %d -> %d", from, to)
			}
			check(transition(start[1:], triangle(to, end), end, ab, bc, ca), want...)
		}
	}
	start, next := triangle(63, round)[1:], triangle(63, end)
	req := transition(start, next, end, ab)
	check(req, wire{local, b})
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(slices.Clone(req), 0), []byte{2})
	reject(transition(start, triangle(63, round), round, ab))
	reject(transition(start, triangle(63, round-1), round-1, ab))
	reject(transition(start, next[1:], end, ab))
	reject(transition(start, next, end, ab, ab))
	reject(transition(start, append(slices.Clone(next), next[1]), end, ab))
	check(transition(start, next, end, ab, cable{b, local, 7, 53}), wire{local, b}, wire{b, local})
	next[1].stamp--
	reject(transition(start, next, end, ab))
	next[1].stamp++
	next[1].ports[1].Hairpin = true
	reject(transition(start, next, end, ab))
	next[1].ports[1].Hairpin = false
	// Both snapshots are valid, but switching just one end changes tagging.
	next[0].ports[0].VLAN, next[1].ports[1].VLAN = access, access
	reject(transition(start, next, end, ab))
	apply(view(local, 16))
	reject(req)
	stageOn := func(vid uint16, release bool, live, old, goal []peerView, cs ...cable) []byte {
		return stagedRequest(s, 38, release, vid, round, live, old, goal, cs...)
	}
	finish := func(live, old, goal []peerView) []byte {
		return stagedRequest(s, 39, false, 10, round, live, old, goal, ab, bc, ca)
	}
	stage := func(release bool, live, old, goal []peerView) []byte {
		return stageOn(10, release, live, old, goal, ab, bc, ca)
	}
	batch := func(req []byte, live, want []peerView) {
		t.Helper()
		checkStageBatch(t, c, s, req, live, want)
	}
	// An independently numbered UpdateSTP is required even on bridges
	// with no changes. Only the intersection survives the blocking phase.
	for from := range 64 {
		for to := range 64 {
			old := triangle(from, round)
			mid := triangle(from&to, round+1)
			goal := triangle(to, round+2)
			apply(old[0])
			old[0].generation, mid[0].generation = s.Generation, s.Generation
			for i := range mid {
				mid[i].sequence++
			}
			block := stage(false, old, old, goal)
			if from == 63 || to == 63 {
				reject(block)
				continue
			}
			batch(block, old, mid)
			if from == 21 && to == 42 {
				reject(stage(true, mid, old, goal))
			}
			s, err = c.UpdateSTP(s.Generation, s.Sequence+1, mid[0].links)
			if err != nil || !s.Accepted {
				t.Fatalf("phase one %+v (%v)", s, err)
			}
			release := stage(true, mid, old, goal)
			batch(release, mid, goal)
			if from != 21 || to != 42 {
				continue
			}
			for i := range release {
				checkRSTPReply(t, c, release[:i], []byte{2})
			}
			checkRSTPReply(t, c, append(slices.Clone(release), 0), []byte{2})
			reject(stage(true, mid, old[:2], goal))
			for _, mutate := range []func(*peerView){
				func(v *peerView) { v.sequence-- }, func(v *peerView) { v.sequence++ },
				func(v *peerView) { v.generation++ }, func(v *peerView) { v.stamp-- },
				func(v *peerView) { v.links[0].Blocked = false }, func(v *peerView) { v.links[1].Mode = 1 },
				func(v *peerView) { v.links = v.links[:1] },
				func(v *peerView) { v.links = append(v.links, Link{ID: 99}) },
				func(v *peerView) { v.links[1].ID = 99 },
			} {
				bad := slices.Clone(mid)
				bad[2].links = slices.Clone(mid[2].links)
				mutate(&bad[2])
				reject(stage(true, bad, old, goal))
			}
			old[2].sequence = ^uint64(0) - 1
			mid[2].sequence = ^uint64(0)
			reject(stage(true, mid, old, goal))
			old[2].sequence--
			mid[2].sequence--
			batch(stage(true, mid, old, goal), mid, goal)
			s, err = c.UpdateSTP(s.Generation, s.Sequence+1, goal[0].links)
			if err != nil || !s.Accepted {
				t.Fatalf("phase two %+v (%v)", s, err)
			}
			reject(release)
			reject(stage(true, mid, old, goal))

			// The last bridge has just used its final available sequence.
			final := triangle(to, round+2)
			for i := range final {
				final[i].sequence = old[i].sequence + 2
			}
			confirmed := finish(final, old, goal)
			checkRSTPReply(t, c, confirmed, rstpHeader(s, true).buf)
			// The local counters still match, but the actual port mode does not.
			wrong := slices.Clone(goal)
			wrong[0].links = slices.Clone(goal[0].links)
			wrong[0].links[1].Mode = 1
			reject(finish(final, old, wrong))
			for i := range confirmed {
				checkRSTPReply(t, c, confirmed[:i], []byte{2})
			}
			checkRSTPReply(t, c, append(slices.Clone(confirmed), 0), []byte{2})
			reject(finish(final[:2], old, goal))
			reject(finish(final, old[:2], goal))
			reject(finish(append(slices.Clone(final), final[2]), old, goal))
			reject(finish([]peerView{final[0], final[2], final[1]}, old, goal))
			reject(finish(final, nil, nil))
			for _, mutate := range []func(*peerView){
				func(v *peerView) { v.id++ }, func(v *peerView) { v.generation++ },
				func(v *peerView) { v.stamp-- }, func(v *peerView) { v.sequence-- },
				func(v *peerView) { v.links[1].ID++ }, func(v *peerView) { v.links[1].Mode = 1 },
				func(v *peerView) { v.links[1].Blocked = true },
				func(v *peerView) { v.links = v.links[:1] },
				func(v *peerView) { v.links = append(v.links, Link{ID: 99}) },
			} {
				bad := slices.Clone(final)
				bad[2].links = slices.Clone(final[2].links)
				mutate(&bad[2])
				reject(finish(bad, old, goal))
			}
			final[1].sequence++
			reject(finish(final, old, goal))
			final[1].sequence--
			old[2].sequence++
			final[2].sequence = 0
			reject(finish(final, old, goal))
			checkRSTPReply(t, c, confirmed, rstpHeader(s, true).buf)
			apply(view(local, 16))
			reject(confirmed)
		}
	}
	// VLAN 10 always misses one endpoint. VLAN 20 closes the triangle
	// only when all six ports carry it. Check both directions and phases.
	for mask := range 64 {
		for _, from := range []int{0, 63} {
			old := triangle(from, round)
			mid := triangle(0, round+1)
			goal := triangle(63-from, round+2)
			for i := range old {
				mid[i].sequence++
				for j := range old[i].ports {
					bit := 2*i + j
					ids := []uint16{10}
					if bit == 0 {
						ids = []uint16{1}
					}
					if mask&(1<<bit) != 0 {
						ids = append(ids, 20)
					}
					old[i].ports[j].VLAN.Allowed = ids
					mid[i].ports[j].VLAN.Allowed = ids
				}
			}
			apply(old[0])
			old[0].generation, mid[0].generation = s.Generation, s.Generation
			block := stage(false, old, old, goal)
			if mask == 63 {
				reject(block)
			} else {
				batch(block, old, mid)
			}
			// Inject the checkpoint even for a rejected plan to exercise
			// independent revalidation of both graphs at release.
			s, err = c.UpdateSTP(s.Generation, s.Sequence+1, mid[0].links)
			if err != nil || !s.Accepted {
				t.Fatalf("checkpoint %+v (%v)", s, err)
			}
			enable := stage(true, mid, old, goal)
			if mask == 63 {
				reject(enable)
			} else {
				batch(enable, mid, goal)
			}
			// Confirm the actual local bridge, including unchanged ports.
			// A matching target must still fail for an unsafe plan.
			for i := range goal {
				goal[i].ports = old[i].ports
				goal[i].sequence = old[i].sequence + 2
			}
			reject(finish(goal, old, goal))
			s, err = c.UpdateSTP(s.Generation, s.Sequence+1, goal[0].links)
			if err != nil || !s.Accepted {
				t.Fatalf("final %+v (%v)", s, err)
			}
			checkRSTPReply(t, c, finish(goal, old, goal), rstpHeader(s, mask != 63).buf)
			goal[0].stamp--
			reject(finish(goal, old, goal))
		}
	}
	// A second parallel cable closes a cycle only in a VLAN absent
	// from the local bridge. The request VID cannot hide or clear it.
	original, goal := triangle(0, round), triangle(63, round+2)
	for i, v := range original {
		for j := range v.ports {
			if i == 0 {
				v.ports[j].VLAN.Allowed = []uint16{10}
			} else {
				v.ports[j].VLAN.Allowed = []uint16{10, 4094}
			}
		}
	}
	original[2].ports[0].VLAN.Allowed = []uint16{4094}
	apply(original[0])
	original[0].generation = s.Generation
	db := cable{d, b, 7, 53}
	for _, vid := range []uint16{10, 1, 4094} {
		reject(stageOn(vid, false, original, original, goal, bc, db))
		batch(stageOn(vid, false, original, original, goal, bc), original, original)
	}
	reject(stageOn(0, false, original, original, goal, bc))
	reject(stageOn(4095, false, original, original, goal, bc))
	original[2].ports[0].VLAN = VLAN{PVID: U16(4094), Allowed: []uint16{4094}}
	reject(stageOn(10, false, original, original, goal, db))
	t.Log("Completion checked 128 plans, full target reports, stale counters and final sequence")
	t.Log("All VLANs checked 128 triangle plans, remote-only VID 4094, parallel cables and mixed tagging")
	t.Log("Staged changes checked 4096 triangle plans, exact blocking confirmations, stale reports and sequence exhaustion")
	t.Log("Port transition checked 4096 pairs of snapshots and 64 endpoint choices each")
	t.Log("Port graph checked 576 endpoint pairs, VLANs, parallel links, stale snapshots and ambiguous wiring")
}
