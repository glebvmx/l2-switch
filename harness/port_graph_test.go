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

func checkPortGraph(t *testing.T, c *Client) {
	t.Helper()
	const local, b, d, round = 1, 1<<48 + 1, 1<<63 + 1, 1<<56 + 7
	snapshots := func(e *encoder, peers []peerView) {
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
			e.short(uint16(len(v.links)))
			for _, l := range v.links {
				e.short(l.ID)
				e.octet(l.Mode)
				e.flag(l.Blocked)
			}
		}
	}
	request := func(s Response, vid uint16, peers []peerView, cs ...cable) []byte {
		var e encoder
		e.octet(36)
		e.short(vid)
		e.wide(round)
		e.wide(local)
		e.wide(s.Generation)
		e.wide(s.Sequence)
		snapshots(&e, peers)
		e.short(uint16(len(cs)))
		for _, x := range cs {
			e.wide(x.a)
			e.short(x.p)
			e.wide(x.b)
			e.short(x.q)
		}
		return e.buf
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
		snapshots(&e, next)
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
	t.Log("Port transition checked 4096 pairs of snapshots and 64 endpoint choices each")
	t.Log("Port graph checked 576 endpoint pairs, VLANs, parallel links, stale snapshots and ambiguous wiring")
}
