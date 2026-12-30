// SPDX-License-Identifier: Apache-2.0

package harness

import "encoding/binary"

type encoder struct {
	buf []byte
	err error
}

func (e *encoder) octet(n byte)   { e.buf = append(e.buf, n) }
func (e *encoder) short(n uint16) { e.buf = binary.BigEndian.AppendUint16(e.buf, n) }
func (e *encoder) word(n uint32)  { e.buf = binary.BigEndian.AppendUint32(e.buf, n) }
func (e *encoder) wide(n uint64)  { e.buf = binary.BigEndian.AppendUint64(e.buf, n) }

func (e *encoder) flag(v bool) {
	if v {
		e.octet(1)
	} else {
		e.octet(0)
	}
}

func (e *encoder) count(n, limit int) bool {
	if e.err != nil {
		return false
	}
	if n > limit || len(e.buf) >= maxBody {
		e.err = errLimit
		return false
	}
	e.short(uint16(n))
	return true
}

func (e *encoder) optional(n *uint16) {
	e.flag(n != nil)
	if n != nil {
		e.short(*n)
	}
}

func (e *encoder) mac(a *[6]byte) {
	e.flag(a != nil)
	if a != nil {
		e.buf = append(e.buf, a[:]...)
	}
}

func (e *encoder) policy(p Policy) {
	if p.Rules == nil {
		e.short(0xffff)
	} else if e.count(len(p.Rules), maxList) {
		for _, rule := range p.Rules {
			e.mac(rule.Src)
			e.mac(rule.Dst)
			e.optional(rule.VID)
			e.optional(rule.EtherType)
			if rule.Action > IPv4 {
				e.err = errWire
				return
			}
			e.octet(rule.Action)
		}
	}
	if p.IPv4 == nil {
		e.short(0xffff)
	} else if e.count(len(p.IPv4), maxList) {
		for _, rule := range p.IPv4 {
			e.word(rule.Src)
			e.word(rule.Dst)
			e.octet(rule.SrcPrefix)
			e.octet(rule.DstPrefix)
			e.octet(rule.Protocol)
			e.short(rule.SportLo)
			e.short(rule.SportHi)
			e.short(rule.DportLo)
			e.short(rule.DportHi)
			e.flag(rule.Permit)
		}
	}
}

func (e *encoder) port(p Port) {
	e.short(p.ID)
	e.flag(p.Admin)
	e.flag(p.Isolated)
	e.flag(p.Hairpin)
	e.flag(p.VLAN.Trunk)
	e.optional(p.VLAN.PVID)
	if !e.count(len(p.VLAN.Allowed), maxList) {
		return
	}
	for _, vid := range p.VLAN.Allowed {
		e.short(vid)
	}
	e.policy(p.Ingress)
	e.policy(p.Egress)
}

func (e *encoder) frame(port uint16, frame []byte) {
	e.short(port)
	if e.count(len(frame), maxFrame) {
		e.buf = append(e.buf, frame...)
	}
}
