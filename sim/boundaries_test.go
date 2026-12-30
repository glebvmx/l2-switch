// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"slices"
	"testing"

	h "github.com/glebvmx/rattler-switch/harness"
)

func TestWire(t *testing.T) {
	cfg := h.Config{Capacity: 16, TTL: 300, Ports: []h.Port{
		trunk(1, h.U16(10), 10, 4094), access(2, 10), trunk(3, nil, 10, 4094),
	}}
	events := []event{apply(0, cfg), update(1, 1, forwarding(cfg))}
	add := func(b []byte) { events = append(events, rx(1, b)) }
	src := host(1)
	tagged := frame(src, broadcast, h.U16(10), 0x800, nil)
	for n := 0; n < len(tagged); n++ {
		add(tagged[:n])
	}
	for _, tag := range []*uint16{nil, h.U16(10)} {
		for _, typ := range []uint16{0, 1500, 1535, 1536, 0x8100, 0x88a8, 0xffff} {
			// With an outer tag these include nested 802.1Q and 802.1ad.
			add(frame(src, broadcast, tag, typ, []byte{0, 10, 8, 0, 1, 2, 3}))
		}
		for _, n := range []int{0, 1500, 1501} {
			add(frame(src, broadcast, tag, 0x806, make([]byte, n)))
		}
	}
	for _, tag := range []uint16{0, 0xf000, 10, 0xa00a, 4094, 4095, 0xffff} {
		b := frame(src, broadcast, h.U16(tag), 0x806, nil)
		events = append(events, rx(1, b), rx(2, b), rx(3, b))
	}
	for _, bad := range [][6]byte{{}, broadcast, {1, 2, 3, 4, 5, 6}} {
		add(frame(bad, broadcast, nil, 0x806, nil))
	}
	for i := byte(0); i <= 16; i++ {
		add(frame(src, [6]byte{1, 0x80, 0xc2, 0, 0, i}, nil, 0x806, nil))
	}
	verify(t, start(t), "wire", events)
}

func TestACL(t *testing.T) {
	cfg := h.Config{Capacity: 16, TTL: 300, Ports: []h.Port{
		access(1, 10), access(2, 10), access(3, 10), access(4, 10),
	}}
	cfg.Ports[0].Ingress = ipPolicy()
	cfg.Ports[1].Egress = ipPolicy()
	cfg.Ports[3].Egress = h.Policy{Rules: []h.Rule{}}
	events := []event{apply(0, cfg), update(1, 1, forwarding(cfg))}
	add := func(b []byte) {
		wire := frame(host(1), broadcast, nil, 0x800, b)
		events = append(events, rx(1, wire), rx(3, wire))
	}
	for _, port := range []uint16{79, 80, 443, 444} {
		add(ipv4(6, port))
	}
	for _, proto := range []byte{1, 6, 17, 47} {
		b := ipv4(proto, 53)
		if proto == 6 {
			b = ipv4(proto, 443)
		}
		add(b)
		add(append(slices.Clone(b), 0, 0, 0, 0))
		for _, n := range []int{0, 19, 20, 27, len(b) - 1} {
			add(b[:n])
		}
		for _, edit := range [][2]byte{
			{0, 0x46}, {0, 0x65}, {2, 1}, {3, 27}, {6, 0x40}, {6, 0x80},
			{6, 0x20}, {7, 1}, {15, 7}, {19, 2}, {20, 3}, {25, 9},
		} {
			mut := slices.Clone(b)
			mut[edit[0]] = edit[1]
			add(mut)
		}
	}
	for _, offset := range []byte{0x40, 0x60, 0xf0} {
		b := ipv4(6, 443)
		b[32] = offset
		add(b)
	}
	// A known destination denied by its own egress policy must not flood.
	events = append(events, rx(2, frame(host(2), broadcast, nil, 0x806, nil)),
		rx(3, frame(host(3), host(2), nil, 0x800, ipv4(6, 444))),
		rx(3, frame(host(3), host(2), nil, 0x800, ipv4(6, 443))))
	verify(t, start(t), "ACL", events)
}

func TestFDBCollisions(t *testing.T) {
	cfg := h.Config{Capacity: 4, TTL: 10, Ports: []h.Port{
		access(1, 1), access(2, 1), access(3, 258),
		trunk(4, nil, 1, 258), trunk(5, nil, 1, 258),
	}}
	// 02:00:00:00:00:01 is -1 modulo 257. Changing either the MAC
	// or the VID by 257 keeps slot zero. The adjacent MAC hits slot 256.
	a := host(1)
	b := [6]byte{2, 0, 0, 0, 1, 2}
	miss := [6]byte{2, 0, 0, 0, 2, 3}
	last := host(0)
	events := []event{
		apply(0, cfg), update(1, 1, forwarding(cfg)),
		rx(1, frame(a, broadcast, nil, 0x806, nil)),
		rx(2, frame(b, a, nil, 0x806, nil)),
		rx(3, frame(a, broadcast, nil, 0x806, nil)),
		rx(4, frame(last, b, h.U16(1), 0x806, nil)),
		rx(5, frame(miss, a, h.U16(258), 0x806, nil)), // full miss, hit VLAN 258
		rx(5, frame(miss, a, h.U16(1), 0x806, nil)),   // same MAC on VLAN 1
		rx(5, frame(miss, last, h.U16(1), 0x806, nil)),
		tick(1), rx(4, frame(a, miss, h.U16(1), 0x806, nil)), // move and flood
		rx(4, frame(miss, a, h.U16(1), 0x806, nil)), // suppressed hit
		rx(5, frame(miss, b, h.U16(1), 0x806, nil)),
		tick(10), // only the moved entry survives
		rx(2, frame(b, a, nil, 0x806, nil)),
		tick(11), rx(2, frame(b, a, nil, 0x806, nil)), // now a miss
		apply(1, cfg), update(2, 1, forwarding(cfg)),
		rx(1, frame(a, b, nil, 0x806, nil)),
	}
	verify(t, start(t), "FDB collisions", events)
}

func TestFlushPort(t *testing.T) {
	cfg := h.Config{Capacity: 8, TTL: 10, Ports: []h.Port{
		access(1, 10), access(2, 10), trunk(3, nil, 10, 20), access(4, 20),
	}}
	links := forwarding(cfg)
	blocked := slices.Clone(links)
	blocked[2].Blocked = true
	a := host(1)
	b := [6]byte{2, 0, 0, 0, 1, 2} // shares a chain with a in VLAN 10
	max := ^uint64(0)
	events := []event{
		flush(0, 1, 3), apply(0, cfg), flush(1, 1, 3), update(1, 1, links),
		rx(3, frame(a, broadcast, h.U16(10), 0x806, nil)),
		rx(3, frame(a, broadcast, h.U16(20), 0x806, nil)),
		rx(3, frame(b, broadcast, h.U16(10), 0x806, nil)),
		tick(1), rx(2, frame(b, a, nil, 0x806, nil)), // moved away from port 3
		update(1, 2, blocked), flush(1, 2, 3), flush(0, 3, 3), flush(1, 3, 99),
		flush(1, 3, 3), // remove a on both VLANs, retain moved b
		update(1, 3, links), rx(1, frame(host(4), a, nil, 0x806, nil)),
		rx(3, frame(a, b, h.U16(10), 0x806, nil)), // still blocked
		update(1, 4, links), rx(3, frame(a, b, h.U16(10), 0x806, nil)),
		flush(1, 3, 3), flush(1, 4, 3), // both stale after relearning
		flush(1, max, 4), flush(1, max, 3), update(1, 0, blocked),
		apply(1, cfg), flush(2, 1, 3), update(2, 1, links),
		rx(3, frame(a, b, h.U16(20), 0x806, nil)), flush(1, max, 3), flush(2, 2, 3),
	}
	verify(t, start(t), "port flush", events)
}

func TestManagementAndFDB(t *testing.T) {
	cfg := h.Config{Capacity: 2, TTL: 300, Ports: []h.Port{
		access(1, 10), access(2, 10), trunk(3, nil, 10, 20), access(4, 20),
	}}
	ls := forwarding(cfg)
	learning := slices.Clone(ls)
	learning[0].Mode = h.Learn
	blocked := slices.Clone(ls)
	blocked[1].Blocked = true
	a := frame(host(1), broadcast, nil, 0x806, nil)
	b := frame(host(2), host(1), nil, 0x806, nil)
	events := []event{
		update(0, 1, nil), rx(1, a), apply(0, cfg), rx(1, a),
		update(1, 1, learning), rx(1, a), rx(2, b),
		update(1, 2, ls), tick(1), rx(4, a), // full miss, same MAC in another VLAN
		rx(2, a), rx(1, b), // both move while full
		update(1, 3, blocked), rx(1, b), rx(2, a), // hit suppressed, blocked input
		update(1, 2, ls), update(1, 3, ls), update(0, 4, ls), update(1, 4, ls),
		tick(300), rx(1, b), tick(301), // exact expiration, refreshed entry remains
		rx(4, b), rx(3, frame(host(2), host(2), h.U16(20), 0x806, nil)),
	}
	for _, c := range []h.Config{
		{}, {Ports: cfg.Ports, Capacity: 1}, {Ports: cfg.Ports, TTL: 1},
		{Ports: cfg.Ports, Capacity: 65536, TTL: 1},
	} {
		events = append(events, apply(1, c))
	}
	for _, vlan := range []h.VLAN{
		{}, {PVID: h.U16(2), Allowed: []uint16{1}}, {Allowed: []uint16{1}},
		{PVID: h.U16(1), Allowed: []uint16{1, 2}}, {Trunk: true, Allowed: []uint16{1, 1}},
		{Trunk: true, Allowed: []uint16{0}}, {Trunk: true, Allowed: []uint16{4095}},
	} {
		bad := cfg
		bad.Ports = slices.Clone(cfg.Ports)
		bad.Ports[2].VLAN = vlan
		events = append(events, apply(1, bad))
	}
	for _, policy := range []h.Policy{
		{IPv4: []h.IPRule{}},
		{Rules: []h.Rule{{Action: h.IPv4}}},
		{Rules: []h.Rule{{Action: h.Permit}, {Action: h.Deny, EtherType: h.U16(0x8100)}}},
		{Rules: []h.Rule{}, IPv4: []h.IPRule{{Protocol: 1}}},
		{Rules: []h.Rule{}, IPv4: []h.IPRule{{Protocol: 6, SrcPrefix: 33}}},
	} {
		bad := cfg
		bad.Ports = slices.Clone(cfg.Ports)
		bad.Ports[3].Egress = policy
		events = append(events, apply(1, bad))
	}
	max := ^uint64(0)
	many := h.Config{TTL: max, Capacity: 65535}
	for id := uint16(1); id <= 256; id++ {
		many.Ports = append(many.Ports, access(id, 10))
	}
	events = append(events, apply(1, many))
	many.Ports = many.Ports[:255]
	events = append(events, apply(1, many), rx(1, a), update(1, 5, ls),
		update(2, max, forwarding(many)), update(2, max, forwarding(many)),
		rx(255, a), tick(max), tick(max-1), tick(max))
	verify(t, start(t), "management", events)
}
