// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"bytes"
	"slices"
	"testing"

	h "github.com/glebvmx/rattler-switch/harness"
)

func TestEthernetAudit(t *testing.T) {
	cfg := h.Config{Capacity: 256, TTL: 10, Ports: []h.Port{
		trunk(1, h.U16(1), 1), access(2, 1), trunk(3, nil, 1),
	}}
	events := []event{apply(0, cfg), update(1, 1, forwarding(cfg))}
	for _, tag := range []*uint16{nil, h.U16(1)} {
		// Give every capture its own source so any unintended learning is visible.
		add := func(dst [6]byte, typ uint16, payload []byte) {
			b := frame(host(byte(len(events))), dst, tag, typ, payload)
			events = append(events, rx(1, b))
		}
		for typ := uint16(1500); typ <= 1536; typ++ {
			add(broadcast, typ, make([]byte, 1500))
		}
		header := len(frame(host(1), broadcast, tag, 0x800, nil))
		for _, capture := range []int{59, 60, 61} {
			ip := ipv4(17, 53)
			// The Total Length stays 28. A bridge preserves the captured tail.
			add(broadcast, 0x800, append(ip, bytes.Repeat([]byte{0xa5}, capture-header-len(ip))...))
		}
		for _, size := range []int{0, 1499, 1500, 1501} {
			add(broadcast, 0x88b5, bytes.Repeat([]byte{0x5a}, size))
		}
		for suffix := byte(0); suffix <= 0x10; suffix++ {
			add([6]byte{1, 0x80, 0xc2, 0, 0, suffix}, 0x88b5, make([]byte, 46))
		}
	}
	verify(t, start(t), "Ethernet capture", events)
	t.Logf("Ethernet checked %d tagged and untagged captures", len(events)-2)
}

func TestVLANAudit(t *testing.T) {
	cfg := h.Config{Capacity: 256, TTL: 10, Ports: []h.Port{
		access(1, 1), trunk(2, h.U16(4094), 1, 4094), trunk(3, nil, 1, 4094),
		access(4, 4094), access(5, 2), trunk(6, nil, 1, 2, 4094),
	}}
	events := []event{apply(0, cfg), update(1, 1, forwarding(cfg))}
	for id := uint16(1); id <= 3; id++ {
		add := func(tag *uint16) {
			b := frame(host(byte(len(events))), broadcast, tag, 0x88b5, []byte{0xde, 0xad})
			events = append(events, rx(id, b))
		}
		add(nil)
		for bits := uint16(0); bits < 16; bits++ {
			// VID 2 has valid egress members but no ingress membership.
			for _, vid := range []uint16{0, 1, 2, 4094, 4095} {
				add(h.U16(bits<<12 | vid))
			}
		}
	}
	verify(t, start(t), "VLAN priority and membership", events)
	t.Logf("VLAN checked %d captures on access and trunks with and without PVID", len(events)-2)
}

func TestFDBAudit(t *testing.T) {
	cfg := h.Config{Capacity: 2, TTL: 10, Ports: []h.Port{
		access(1, 1), access(2, 1), trunk(3, nil, 1, 4094), access(4, 4094),
	}}
	links := forwarding(cfg)
	blocked := slices.Clone(links)
	blocked[1].Blocked = true
	a, b := host(1), host(2)
	onAccess := frame(a, broadcast, nil, 0x88b5, nil)
	toA := frame(b, a, nil, 0x88b5, nil)
	events := []event{
		apply(0, cfg), update(1, 1, links),
		rx(1, onAccess), rx(3, frame(a, broadcast, h.U16(4094), 0x88b5, nil)),
		tick(9), rx(1, onAccess), rx(2, onAccess), // refresh then move while full
		update(1, 2, blocked), rx(1, toA), // full miss for b, no flood to port 3
		tick(10), tick(11), // only the other VID has expired
		update(1, 3, links), rx(1, toA), // hit moved a and learn b
		tick(18), rx(1, toA), tick(19), rx(1, toA), // hit before TTL, flood at TTL
		tick(20), rx(2, onAccess), flush(1, 3, 2), rx(1, toA),
		flush(1, 4, 2), rx(1, toA), // fresh flush turns the hit into a miss
		apply(1, cfg), update(2, 1, links), rx(2, onAccess),
		flush(1, 5, 2), rx(1, toA), // a late flush cannot erase the new binding
	}
	verify(t, start(t), "FDB expiry and flush", events)
	t.Logf("FDB checked %d events across capacity, expiry and generation changes", len(events))
}
