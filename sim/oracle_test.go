// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"encoding/binary"
	"slices"

	h "github.com/glebvmx/rattler-switch/harness"
)

// Use direct keyed lookups and a logical write counter. The counter lets the
// oracle reconstruct the observable FDB order even across equal ticks.
type key struct {
	vid uint16
	mac [6]byte
}

type binding struct {
	port  uint16
	seen  uint64
	write uint64
}

type oracle struct {
	generation, sequence, now, writes uint64
	cfg                               h.Config
	ports                             map[uint16]h.Port
	active                            map[uint16]uint8
	db                                map[key]binding
}

func (o *oracle) snapshot() []h.Entry {
	keys := make([]key, 0, len(o.db))
	for k := range o.db {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int {
		switch {
		case o.db[a].write < o.db[b].write:
			return -1
		case o.db[a].write > o.db[b].write:
			return 1
		}
		return 0
	})
	var entries []h.Entry
	for _, k := range keys {
		v := o.db[k]
		var mac uint64
		for _, b := range k.mac {
			mac = mac<<8 | uint64(b)
		}
		entries = append(entries, h.Entry{VID: k.vid, MAC: mac, Port: v.port, Seen: v.seen})
	}
	return entries
}

func validType(typ uint16) bool {
	return typ >= 0x600 && typ != 0x8100 && typ != 0x88a8
}

func validPolicy(p h.Policy) bool {
	if p.Rules == nil {
		return p.IPv4 == nil
	}
	for _, r := range p.Rules {
		if r.VID != nil && (*r.VID < 1 || *r.VID > 4094) {
			return false
		}
		if r.EtherType != nil && !validType(*r.EtherType) {
			return false
		}
		if r.Action == h.IPv4 && (p.IPv4 == nil || r.EtherType != nil && *r.EtherType != 0x800) {
			return false
		}
	}
	for _, r := range p.IPv4 {
		if r.SrcPrefix > 32 || r.DstPrefix > 32 {
			return false
		}
		switch r.Protocol {
		case 1:
			if r.SportLo != 0 || r.DportLo != 0 || r.SportHi != 65535 || r.DportHi != 65535 {
				return false
			}
		case 6, 17:
			if r.SportLo > r.SportHi || r.DportLo > r.DportHi {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validConfig(c h.Config) bool {
	if len(c.Ports) == 0 || len(c.Ports) > 255 || c.Capacity == 0 || c.Capacity > 65535 || c.TTL == 0 {
		return false
	}
	for i, p := range c.Ports {
		if p.ID == 0 || i > 0 && c.Ports[i-1].ID >= p.ID || !validPolicy(p.Ingress) || !validPolicy(p.Egress) {
			return false
		}
		v := p.VLAN
		if len(v.Allowed) == 0 || !v.Trunk && (v.PVID == nil || len(v.Allowed) != 1) {
			return false
		}
		if v.PVID != nil && !slices.Contains(v.Allowed, *v.PVID) {
			return false
		}
		for j, id := range v.Allowed {
			if id == 0 || id >= 4095 || j > 0 && v.Allowed[j-1] >= id {
				return false
			}
		}
	}
	return true
}

func (o *oracle) configure(g uint64, c h.Config) bool {
	if g != o.generation || g == ^uint64(0) || !validConfig(c) {
		return false
	}
	*o = oracle{
		generation: g + 1, now: o.now, cfg: c,
		ports: make(map[uint16]h.Port), db: make(map[key]binding),
	}
	for _, p := range c.Ports {
		o.ports[p.ID] = p
	}
	return true
}

func (o *oracle) update(g, seq uint64, links []h.Link) bool {
	if g == 0 || g != o.generation || seq <= o.sequence || len(links) != len(o.cfg.Ports) {
		return false
	}
	active := make(map[uint16]uint8)
	for i, l := range links {
		p := o.cfg.Ports[i]
		if l.ID != p.ID || l.Mode > h.Forward {
			return false
		}
		if p.Admin && !l.Blocked {
			active[l.ID] = l.Mode
		}
	}
	o.sequence, o.active = seq, active
	return true
}

func (o *oracle) flush(g, seq uint64, port uint16) bool {
	// An installed snapshot covers every configured port, even a blocked one.
	if _, exists := o.ports[port]; !exists || o.active == nil || g != o.generation || seq <= o.sequence {
		return false
	}
	for k, entry := range o.db {
		if entry.port == port {
			delete(o.db, k)
		}
	}
	o.sequence = seq
	return true
}

func (o *oracle) advance(t uint64) bool {
	if t < o.now {
		return false
	}
	o.now = t
	for k, b := range o.db {
		if t-b.seen >= o.cfg.TTL {
			delete(o.db, k)
		}
	}
	return true
}

var be = binary.BigEndian

// The ACL profile supports an unfragmented fixed IPv4 header. Ethernet
// padding is allowed beyond total length and is not part of the transport.
func permitIP(rules []h.IPRule, b []byte) bool {
	if len(b) < 28 || b[0] != 0x45 || be.Uint16(b[6:])&^0x4000 != 0 {
		return false
	}
	total := int(be.Uint16(b[2:]))
	if total < 28 || total > len(b) {
		return false
	}
	var sport, dport uint16
	switch b[9] {
	case 1:
	case 6:
		if total < 40 || b[32]>>4 < 5 || int(b[32]>>4)*4 > total-20 {
			return false
		}
		sport, dport = be.Uint16(b[20:]), be.Uint16(b[22:])
	case 17:
		if int(be.Uint16(b[24:])) != total-20 {
			return false
		}
		sport, dport = be.Uint16(b[20:]), be.Uint16(b[22:])
	default:
		return false
	}
	src, dst := be.Uint32(b[12:]), be.Uint32(b[16:])
	for _, r := range rules {
		if r.Protocol == b[9] && (src^r.Src)>>(32-r.SrcPrefix) == 0 &&
			(dst^r.Dst)>>(32-r.DstPrefix) == 0 && r.SportLo <= sport && sport <= r.SportHi &&
			r.DportLo <= dport && dport <= r.DportHi {
			return r.Permit
		}
	}
	return false
}

type packet struct {
	src, dst      [6]byte
	vid, priority uint16
	body          []byte // EtherType followed by the original payload, including padding
}

func parse(v h.VLAN, b []byte) (packet, bool) {
	var f packet
	if len(b) < 14 {
		return f, false
	}
	f.src, f.dst = [6]byte(b[6:12]), [6]byte(b[:6])
	if f.src[0]&1 != 0 || f.src == [6]byte{} ||
		[5]byte(b[:5]) == [5]byte{1, 0x80, 0xc2} && b[5] <= 15 {
		return f, false
	}
	f.body = b[12:]
	if be.Uint16(f.body) == 0x8100 {
		if len(b) < 18 {
			return f, false
		}
		tci := be.Uint16(b[14:])
		f.vid, f.priority = tci&0xfff, tci&0xf000
		f.body = b[16:]
	}
	if !validType(be.Uint16(f.body)) || len(f.body) > 1502 {
		return f, false
	}
	if f.vid == 0 {
		if v.PVID == nil {
			return f, false
		}
		f.vid = *v.PVID
	} else if !v.Trunk {
		return f, false
	}
	return f, slices.Contains(v.Allowed, f.vid)
}

func (f packet) permit(p h.Policy) bool {
	typ := be.Uint16(f.body)
	for _, r := range p.Rules {
		if r.Src != nil && *r.Src != f.src || r.Dst != nil && *r.Dst != f.dst ||
			r.EtherType != nil && *r.EtherType != typ || r.VID != nil && *r.VID != f.vid {
			continue
		}
		return r.Action == h.Permit || r.Action == h.IPv4 && typ == 0x800 && permitIP(p.IPv4, f.body[2:])
	}
	return p.Rules == nil
}

func (f packet) forPort(p h.Port) h.Output {
	b := make([]byte, 0, 16+len(f.body))
	b = append(b, f.dst[:]...)
	b = append(b, f.src[:]...)
	if p.VLAN.Trunk {
		b = be.AppendUint16(b, 0x8100)
		b = be.AppendUint16(b, f.priority|f.vid)
	}
	return h.Output{Port: p.ID, Bytes: append(b, f.body...)}
}

func (o *oracle) receive(id uint16, b []byte) (bool, []h.Output) {
	in := o.ports[id]
	f, ok := parse(in.VLAN, b)
	if !ok || o.active[id] == h.Discard || !f.permit(in.Ingress) {
		return false, nil
	}
	k := key{f.vid, f.src}
	if _, exists := o.db[k]; exists || len(o.db) < int(o.cfg.Capacity) {
		o.writes++
		o.db[k] = binding{id, o.now, o.writes}
	}
	if o.active[id] == h.Learn {
		return true, nil
	}
	dest, hit := o.db[key{f.vid, f.dst}]
	candidates := o.cfg.Ports
	if hit && f.dst[0]&1 == 0 {
		candidates = []h.Port{o.ports[dest.port]}
	}
	var out []h.Output
	for _, p := range candidates {
		if o.active[p.ID] == h.Forward && (id != p.ID || in.Hairpin) && !(in.Isolated && p.Isolated) &&
			slices.Contains(p.VLAN.Allowed, f.vid) && f.permit(p.Egress) {
			out = append(out, f.forPort(p))
		}
	}
	return true, out
}
