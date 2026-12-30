// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

type observation struct {
	local              uint16
	role               byte
	selected, updating bool
	learn, forward     bool
}

func (o observation) appendTo(req *encoder) {
	req.short(o.local)
	req.octet(o.role)
	req.flag(o.selected)
	req.flag(o.updating)
	req.flag(o.learn)
	req.flag(o.forward)
}

func syncRequest(bridge uint64, ports []rolePort, target uint16, obs []observation) []byte {
	req := encoder{buf: roleRequest(bridge, ports)}
	req.buf[0] = 12
	req.short(target)
	req.short(uint16(len(obs)))
	for _, o := range obs {
		o.appendTo(&req)
	}
	return req.buf
}

func checkSync(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	packet[4] = 0x0e
	port := func(i uint16, metric uint32) rolePort {
		return rolePort{advertisement{packet, 0x8000 + i, metric}, true, true}
	}
	ports := []rolePort{port(1, 1), port(2, 2), port(3, 3), port(4, 4), port(5, 5), port(6, 6)}
	be.PutUint32(ports[2].pdu[13:17], 30000)
	be.PutUint64(ports[3].pdu[17:25], bridge)
	ports[4].stored, ports[5].stored, ports[5].enabled = false, false, false
	obs := make([]observation, len(ports))
	for i, role := range []byte{1, 3, 2, 4, 2, 0} {
		obs[i] = observation{local: ports[i].local, role: role, selected: true}
	}
	root, alt := obs[0].local, obs[1].local
	check := func(ps []rolePort, target uint16, os []observation, valid bool, busy int) {
		t.Helper()
		want := rstpHeader(state, valid)
		if valid {
			want.flag(busy == 0)
			for i := range os {
				want.flag(busy&(1<<i) != 0)
			}
		}
		checkRSTPReply(t, c, syncRequest(bridge, ps, target, os), want.buf)
	}

	// All actual learning/forwarding pairs across six ports. Only position
	// zero is exempt, even when the Proposal arrives on the Alternate port.
	for bits := range 1 << (2 * len(obs)) {
		busy := 0
		for i := range obs {
			pair := (bits >> (2 * i)) & 3
			obs[i].learn, obs[i].forward = pair&1 != 0, pair&2 != 0
			if i != 0 && pair != 0 {
				busy |= 1 << i
			}
		}
		check(ports, root, obs, true, busy)
		check(ports, alt, obs, true, busy)
	}
	for i := range obs {
		obs[i].learn, obs[i].forward = false, false
	}
	for i := range obs {
		x := slices.Clone(obs)
		x[i].selected = false
		check(ports, root, x, false, 0)
		x[i] = obs[i]
		x[i].updating = true
		check(ports, root, x, false, 0)
		x[i] = obs[i]
		x[i].role = (x[i].role + 1) % 5
		check(ports, root, x, false, 0)
		x[i] = obs[i]
		x[i].local ^= 0x1000
		check(ports, root, x, false, 0)
	}
	for _, id := range []uint16{0, root ^ 0x1000, 0x8003, 0x8004, 0x8005, 0x8006} {
		check(ports, id, obs, false, 0)
	}
	check(nil, root, nil, false, 0)
	check(ports, root, obs[:5], false, 0)
	check(ports, root, append(slices.Clone(obs), obs[0]), false, 0)
	ps := slices.Clone(ports)
	ps[0].pdu[4] &^= 2
	check(ps, root, obs, false, 0)
	ps[0] = ports[0]
	ps[0].cost = 10 // Election moved, observed roles are stale.
	check(ps, root, obs, false, 0)
	ps[0] = ports[0]
	be.PutUint64(ps[1].pdu[17:25], bridge^(1<<60))
	be.PutUint16(ps[1].pdu[25:27], alt^0x1000)
	check(ps, alt, obs, false, 0) // Reflection classified Alternate.
	ps[1].pdu[35] = 1
	check(ps, root, obs, false, 0)

	req := syncRequest(bridge, ports, root, obs)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[len(req)-5] = 5
	checkRSTPReply(t, c, req, []byte{2})
	req = syncRequest(bridge, ports, root, obs)
	req[len(req)-1] = 2
	checkRSTPReply(t, c, req, []byte{2})
	for len(ports) < 256 {
		p := port(uint16(len(ports)+1), 1)
		p.enabled, p.stored = false, false
		ports = append(ports, p)
		obs = append(obs, observation{local: p.local, selected: true})
	}
	check(ports[:255], root, obs[:255], true, 0)
	check(ports, root, obs, false, 0)
	t.Log("RSTP sync checked 8192 Proposal cases, stale roles, reflections and 255 ports")
}
