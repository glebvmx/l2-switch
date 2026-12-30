// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"math/rand"
	"slices"

	h "github.com/glebvmx/rattler-switch/harness"
)

var broadcast = [6]byte{255, 255, 255, 255, 255, 255}

func host(id byte) [6]byte { return [6]byte{2, 0, 0, 0, 0, id} }

func frame(src, dst [6]byte, tag *uint16, typ uint16, payload []byte) []byte {
	b := append([]byte{}, dst[:]...)
	b = append(b, src[:]...)
	if tag != nil {
		b = be.AppendUint16(b, 0x8100)
		b = be.AppendUint16(b, *tag)
	}
	return append(be.AppendUint16(b, typ), payload...)
}

func access(id, vid uint16) h.Port {
	return h.Port{ID: id, Admin: true, VLAN: h.VLAN{PVID: h.U16(vid), Allowed: []uint16{vid}}}
}

func trunk(id uint16, pvid *uint16, vids ...uint16) h.Port {
	return h.Port{ID: id, Admin: true, VLAN: h.VLAN{Trunk: true, PVID: pvid, Allowed: vids}}
}

func forwarding(cfg h.Config) []h.Link {
	links := make([]h.Link, len(cfg.Ports))
	for i, p := range cfg.Ports {
		links[i] = h.Link{ID: p.ID, Mode: h.Forward}
	}
	return links
}

// Explicit Ethernet fallback makes resuming the scan after a failed IPv4
// decision observable. The first IPv4 rule denies one address in a permitted prefix.
func ipPolicy() h.Policy {
	return h.Policy{
		Rules: []h.Rule{{Action: h.IPv4}, {Action: h.Permit}},
		IPv4: []h.IPRule{
			{Protocol: 6, Src: 0x0a000007, SrcPrefix: 32, SportHi: 65535, DportHi: 65535},
			{Protocol: 6, Src: 0x0a0000ee, SrcPrefix: 24, Dst: 0xc0000201, DstPrefix: 32,
				SportLo: 1024, SportHi: 65535, DportLo: 80, DportHi: 443, Permit: true},
			{Protocol: 17, SportHi: 65535, DportLo: 53, DportHi: 53, Permit: true},
			{Protocol: 1, SportHi: 65535, DportHi: 65535, Permit: true},
		},
	}
}

func ipv4(proto byte, dport uint16) []byte {
	size := 28
	if proto == 6 {
		size = 40
	}
	b := make([]byte, size)
	b[0], b[8], b[9] = 0x45, 64, proto
	be.PutUint16(b[2:], uint16(size))
	be.PutUint32(b[12:], 0x0a000006)
	be.PutUint32(b[16:], 0xc0000201)
	if proto != 1 {
		be.PutUint16(b[20:], 1024)
		be.PutUint16(b[22:], dport)
	}
	if proto == 6 {
		b[32] = 0x50
	}
	if proto == 17 {
		be.PutUint16(b[24:], 8)
	}
	return b
}

func configuration(r *rand.Rand) h.Config {
	ports := []h.Port{
		access(1, 10), trunk(2, h.U16(10), 10, 20), access(3, 10), access(4, 20),
		trunk(5, nil, 10, 20, 4094), access(65535, 10),
	}
	ports[0].Hairpin = r.Intn(2) == 1
	ports[0].Isolated = r.Intn(2) == 1
	ports[2].Isolated = true
	ports[5].Admin = false
	denied := host(byte(1 + r.Intn(5)))
	ports[2].Ingress = h.Policy{Rules: []h.Rule{
		{Src: &denied, VID: h.U16(10), Action: h.Deny}, {Action: h.Permit},
	}}
	ports[3].Egress = h.Policy{Rules: []h.Rule{{EtherType: h.U16(0x806), Action: h.Permit}}}
	ports[4].Ingress = ipPolicy()
	if r.Intn(2) == 1 {
		ports[1].Egress = h.Policy{Rules: []h.Rule{{Dst: &denied, Action: h.Deny}, {Action: h.Permit}}}
	}
	return h.Config{TTL: uint64(1 + r.Intn(10)), Capacity: uint32(1 + r.Intn(6)), Ports: ports}
}

func randomReceive(r *rand.Rand) event {
	port := []uint16{1, 1, 2, 2, 3, 4, 5, 65535, 99}[r.Intn(9)]
	src := host(byte(1 + r.Intn(6)))
	dst := host(byte(1 + r.Intn(6)))
	switch r.Intn(10) {
	case 0, 1:
		dst = broadcast
	case 2:
		dst = [6]byte{1, 0, 0x5e, 0, 0, 7}
	case 3:
		dst = src
	case 4:
		dst = [6]byte{1, 0x80, 0xc2, 0, 0, byte(r.Intn(18))}
	}
	var tag *uint16
	if port == 2 || port == 5 || r.Intn(3) == 0 {
		vid := []uint16{0, 0, 10, 10, 20, 30, 4094, 4095}[r.Intn(8)]
		tag = h.U16(uint16(r.Intn(16))<<12 | vid)
	}
	typ := uint16(0x806)
	body := make([]byte, r.Intn(48))
	_, _ = r.Read(body)
	if port == 5 || r.Intn(4) == 0 {
		typ = 0x800
		body = ipv4([]byte{1, 6, 17, 47}[r.Intn(4)], []uint16{53, 79, 80, 443, 444}[r.Intn(5)])
		if r.Intn(5) == 0 {
			body[6] = 0x20
		}
	}
	b := frame(src, dst, tag, typ, body)
	switch r.Intn(18) {
	case 0:
		b = b[:r.Intn(14)]
	case 1:
		b[6] |= 1
	case 2:
		b = frame(src, dst, h.U16(10), 0x8100, b[12:])
	}
	return rx(port, b)
}

func generate(s int64) []event {
	r := rand.New(rand.NewSource(s))
	cfg := configuration(r)
	a := host(byte(1 + r.Intn(6)))
	initial := frame(a, broadcast, nil, 0x806, []byte{1, 2, 3})
	events := []event{
		apply(0, cfg), rx(1, initial), update(1, 1, forwarding(cfg)), rx(1, initial),
		rx(2, frame(host(9), a, h.U16(0xa00a), 0x806, nil)),
		tick(1), rx(2, frame(a, host(9), h.U16(10), 0x806, nil)),
		rx(1, frame(host(9), a, nil, 0x806, nil)),
	}
	var now, gen, seq uint64 = 1, 1, 1
	for i := 0; i < 40; i++ {
		if i == 20 {
			cfg = configuration(r)
			events = append(events, apply(gen, cfg), update(gen, seq+1, forwarding(cfg)))
			gen++
			seq = 1
			events = append(events, update(gen, seq, forwarding(cfg)))
		}
		var e event
		switch r.Intn(16) {
		case 0, 1:
			now += []uint64{0, 1, cfg.TTL - 1, cfg.TTL, cfg.TTL + 1}[r.Intn(5)]
			e = tick(now)
		case 2:
			e = tick(now - 1)
		case 3, 4:
			ls := forwarding(cfg)
			j := r.Intn(len(ls))
			ls[j].Mode = uint8(r.Intn(3))
			ls[j].Blocked = r.Intn(2) == 1
			seq++
			e = update(gen, seq, ls)
		case 5:
			ls := forwarding(cfg)
			switch r.Intn(4) {
			case 0:
				e = update(gen, seq, ls)
			case 1:
				ls[0], ls[1] = ls[1], ls[0]
				e = update(gen, seq+1, ls)
			case 2:
				e = update(gen, seq+1, ls[1:])
			case 3:
				ls[len(ls)-1].Mode = 3
				e = update(gen, seq+1, ls)
			}
		case 6:
			bad := cfg
			bad.Ports = slices.Clone(cfg.Ports)
			switch r.Intn(4) {
			case 0:
				bad.Capacity = 65536
			case 1:
				bad.Ports[1].VLAN.Allowed = []uint16{20, 10}
			case 2:
				bad.Ports[3].ID = bad.Ports[2].ID
			case 3:
				bad.Ports[4].Egress = h.Policy{Rules: []h.Rule{{Action: h.Permit}, {VID: h.U16(0)}}}
			}
			e = apply(gen, bad)
		case 7:
			e = apply(gen-1, cfg)
		case 8:
			seq++
			e = flush(gen, seq, cfg.Ports[r.Intn(len(cfg.Ports))].ID)
		default:
			e = randomReceive(r)
		}
		events = append(events, e)
	}
	return events
}
