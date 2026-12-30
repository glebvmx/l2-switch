// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"testing"
)

type rolePort struct {
	advertisement
	enabled, stored bool
}

func (p rolePort) appendPort(req *encoder) {
	req.flag(p.enabled)
	if p.stored {
		p.appendTo(req)
	} else {
		req.short(p.local)
		req.word(p.cost)
		req.short(0)
	}
}

func roleRequest(bridge uint64, ports []rolePort) []byte {
	var req encoder
	req.octet(11)
	req.wide(bridge)
	req.short(uint16(len(ports)))
	for _, p := range ports {
		p.appendPort(&req)
	}
	return req.buf
}

// Sort path keys for election, then compare just the four advertised fields
// as octets. A reflected message never needs a representable path cost.
func roleReport(bridge uint64, ports []rolePort) []byte {
	if len(ports) > 255 {
		return nil
	}
	var ads []advertisement
	var prev uint16
	for _, p := range ports {
		n := p.local & 4095
		if n <= prev || p.enabled && p.cost == 0 || !p.enabled && p.stored {
			return nil
		}
		prev = n
		if p.stored {
			ads = append(ads, p.advertisement)
		}
	}
	report := rootKey(bridge, ads)
	if report == nil {
		return nil
	}
	be := binary.BigEndian
	rootPort := be.Uint16(report[22:24])
	ours := be.AppendUint64(bytes.Clone(report[:12]), bridge)
	for _, p := range ports {
		var role byte
		switch {
		case !p.enabled:
			role = 0
		case p.local == rootPort:
			role = 1
		case !p.stored || bytes.Compare(be.AppendUint16(ours, p.local), p.pdu[5:27]) < 0:
			role = 2
		case bytes.Equal(ours[14:20], p.pdu[19:25]) && (be.Uint16(p.pdu[25:27])^p.local)&4095 != 0:
			role = 4
		default:
			role = 3
		}
		report = append(report, role)
	}
	return report
}

func checkRoles(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	check := func(ports ...rolePort) {
		t.Helper()
		report := roleReport(bridge, ports)
		want := rstpHeader(state, report != nil)
		checkRSTPReply(t, c, roleRequest(bridge, ports), append(want.buf, report...))
	}
	port := func(id uint16, advertised, metric uint32) rolePort {
		p := rolePort{advertisement{packet, id, metric}, true, true}
		be.PutUint32(p.pdu[13:17], advertised)
		return p
	}
	check()
	a, b, d := port(0x8001, 10, 10), port(0x8002, 15, 100), port(0x8003, 21, 1)
	r := port(0x8004, 1, 0xffffffff)
	be.PutUint64(r.pdu[17:25], bridge^(1<<60))
	empty, off := port(5, 0, 1), port(6, 0, 0)
	empty.stored, off.stored, off.enabled = false, false, false
	all := []rolePort{a, b, d, r, empty, off}
	if got := roleReport(bridge, all); len(got) != 30 || !bytes.Equal(got[24:], []byte{1, 3, 2, 4, 2, 0}) {
		t.Fatalf("unexpected reference roles %x", got)
	}
	check(all...)
	check(empty, off)
	check(r)
	be.PutUint16(r.pdu[25:27], 0x1004) // Same physical port, different priority.
	check(a, r)
	be.PutUint16(r.pdu[25:27], 0x8001)
	be.PutUint32(r.pdu[13:17], 21) // Local advertisement wins over a reflection.
	check(a, r)
	r.pdu[24] ^= 1
	check(a, r) // Overflow now rejects the entire snapshot.
	equal := port(0x8004, 20, 1)
	be.PutUint64(equal.pdu[17:25], bridge)
	be.PutUint16(equal.pdu[25:27], equal.local)
	check(a, equal) // Equality is insufficient for Designated.
	b = a
	a.local, b.local = 0xf001, 0x8002
	check(a, b)
	check(b, a)
	off.local = 0x8005
	check(empty, off)
	off.local = 0x8000
	check(off)
	empty.cost = 0
	check(a, empty)
	b.enabled = false
	check(a, b)
	b.enabled = true
	b.pdu[4] = 8
	check(a, b)
	b.pdu[4] = packet[4]
	b.pdu[35] = 1
	check(a, b)

	req := roleRequest(bridge, all)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[11] = 2
	checkRSTPReply(t, c, req, []byte{2})

	rows := make([]rolePort, 256)
	for i := range rows {
		rows[i].local = uint16(i + 1)
	}
	check(rows[:255]...)
	check(rows...)
	for i := range rows {
		rows[i] = port(uint16(i+1), 10, uint32(256-i))
	}
	check(rows[:255]...)
	rng := rand.New(rand.NewPCG(17, 25))
	for range 512 {
		ps := rows[:rng.IntN(33)]
		for i := range ps {
			id := uint16(rng.IntN(16)<<12 | (i + 1))
			p := port(id, rng.Uint32()>>1, (rng.Uint32()>>1)+1)
			p.enabled = rng.IntN(5) != 0
			p.stored = p.enabled && rng.IntN(4) != 0
			be.PutUint64(p.pdu[5:13], bridge-2+uint64(rng.IntN(4)))
			if rng.IntN(4) == 0 {
				be.PutUint64(p.pdu[17:25], bridge)
			}
			ps[i] = p
		}
		check(ps...)
	}
	t.Log("RSTP local roles checked all five roles, rejection, 255 ports and 512 generated snapshots")
}
