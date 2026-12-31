// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"testing"
)

func rstpHeader(s Response, accept bool) encoder {
	var e encoder
	e.flag(accept)
	e.wide(s.Generation)
	e.wide(s.Sequence)
	e.wide(s.Now)
	e.short(0)
	return e
}

func checkRSTPReply(t *testing.T, c *Client, body, want []byte) []byte {
	t.Helper()
	request := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	request = append(request, body...)
	if n, err := c.input.Write(request); err != nil || n != len(request) {
		t.Fatalf("RSTP write %d bytes, %v", n, err)
	}
	var size uint32
	if err := binary.Read(c.output, binary.BigEndian, &size); err != nil || int(size) != len(want) {
		t.Fatalf("RSTP %x reply size %d, want %d (%v)", body, size, len(want), err)
	}
	got := make([]byte, size)
	if _, err := io.ReadFull(c.output, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("RSTP %x reply %x, want %x (%v)", body, got, want, err)
	}
	return got
}

// Exercise the linked codec while the bridge holds an active configuration
// and a learned MAC. The guest client does not expose this test-only opcode.
func checkRSTP(t *testing.T, c *Client, state Response) {
	t.Helper()
	order := binary.BigEndian
	check := func(p []byte, accept bool) {
		t.Helper()
		var request encoder
		request.octet(8)
		request.short(uint16(len(p)))
		request.buf = append(request.buf, p...)
		want := rstpHeader(state, accept)
		if accept {
			want.wide(uint64(p[4]))
			want.wide(order.Uint64(p[5:13]))
			want.wide(uint64(order.Uint32(p[13:17])))
			want.wide(order.Uint64(p[17:25]))
			for off := 25; off < 35; off += 2 {
				want.wide(uint64(order.Uint16(p[off : off+2])))
			}
			want.buf = append(want.buf, p...)
		}
		checkRSTPReply(t, c, request.buf, want.buf)
	}

	packet := []byte{
		0, 0, 2, 2, 0x3d, 0x80, 0, 2, 0, 0, 0, 0, 1, 0, 0, 0x4e, 0x20,
		0x90, 0, 2, 0, 0, 0, 0, 2, 0x81, 0, 1, 0, 20, 0, 2, 0, 15, 0, 0,
	}
	check(packet, true)
	for n := range len(packet) {
		check(packet[:n], false)
	}
	check(append(bytes.Clone(packet), 0), false)
	check(append(bytes.Clone(packet), make([]byte, maxFrame-len(packet))...), false)
	for _, off := range []int{0, 1, 2, 3, 4, 35} {
		p := bytes.Clone(packet)
		for n := range 256 {
			p[off] = byte(n)
			valid := p[off] == packet[off]
			if off == 4 {
				valid = n < 128
			}
			check(p, valid)
		}
	}
	rng := rand.New(rand.NewPCG(2, 36))
	for n := range 1024 {
		p := bytes.Clone(packet)
		for i := 4; i < 35; i++ {
			switch n {
			case 0, 1:
				p[i] = byte(255 * n)
			default:
				p[i] = byte(rng.Uint32())
			}
		}
		p[4] &= 0x7f
		check(p, true)
	}
	t.Log("RSTP checked all truncations, six byte sweeps and 1024 field vectors")
	checkPriorities(t, c, state, [36]byte(packet))
	checkRoots(t, c, state, [36]byte(packet))
	checkRoles(t, c, state, [36]byte(packet))
	checkRoleAudit(t, c, state, [36]byte(packet))
	checkLagRole(t, c, state, [36]byte(packet))
	checkSync(t, c, state, [36]byte(packet))
	checkTimers(t, c, state, [36]byte(packet))
	checkTimerAudit(t, c, state, [36]byte(packet))
	checkTransitions(t, c, state, [36]byte(packet))
	checkTopologyChange(t, c, state, [36]byte(packet))
	checkForest(t, c, state)
	checkConfirmedTc(t, c, state, [36]byte(packet))
	checkTargets(t, c, state, [36]byte(packet))
	checkFraming(t, c, state, [36]byte(packet))
	checkCompatibility(t, c, state, [36]byte(packet))
	checkReception(t, c, state, [36]byte(packet))
	checkArrival(t, c, state, [36]byte(packet))
	checkFresh(t, c, state, [36]byte(packet))
	checkPending(t, c, state, [36]byte(packet))
}

// Network byte order lets the oracle compare the complete keys as strings
// of octets without following the core comparator's branches.
type advertisement struct {
	pdu   [36]byte
	local uint16
	cost  uint32
}

func (a advertisement) keys() (message, path []byte) {
	p := a.pdu
	if !bytes.Equal(p[:4], []byte{0, 0, 2, 2}) || p[4]&0x80 != 0 || p[35] != 0 {
		return nil, nil
	}
	be := binary.BigEndian
	sum := uint64(be.Uint32(p[13:17])) + uint64(a.cost)
	if sum > 0xffffffff {
		return nil, nil
	}
	message = be.AppendUint16(p[5:27:27], a.local)
	path = bytes.Clone(message)
	be.PutUint32(path[8:12], uint32(sum))
	return message, path
}

func (a advertisement) appendTo(req *encoder) {
	req.short(a.local)
	req.word(a.cost)
	req.short(36)
	req.buf = append(req.buf, a.pdu[:]...)
}

func priorityRequest(a, b advertisement) []byte {
	var req encoder
	req.octet(9)
	a.appendTo(&req)
	b.appendTo(&req)
	return req.buf
}

func checkPriorities(t *testing.T, c *Client, state Response, p [36]byte) {
	t.Helper()
	order := func(a, b []byte) byte {
		switch bytes.Compare(a, b) {
		case -1:
			return 1
		case 1:
			return 2
		}
		return 0
	}
	check := func(a, b advertisement) {
		t.Helper()
		ma, pa := a.keys()
		mb, pb := b.keys()
		valid := pa != nil && pb != nil
		want := rstpHeader(state, valid)
		if valid {
			for i, path := range [][]byte{pa, pb} {
				f := [2]byte{a.pdu[4], b.pdu[4]}[i]
				want.buf = append(want.buf, f&1, f>>1&1, f>>2&3, f>>4&1, f>>5&1, f>>6&1, f)
				want.buf = append(want.buf, path...)
			}
			want.octet(order(ma, mb))
			want.octet(order(pa, pb))
		}
		checkRSTPReply(t, c, priorityRequest(a, b), want.buf)
	}
	pair := func(a, b advertisement) {
		t.Helper()
		check(a, b)
		check(b, a)
	}
	base := advertisement{p, 0x8101, 0}
	for n := range 256 {
		a := base
		a.pdu[4] = byte(n)
		a.pdu[27] ^= 0xff
		pair(a, base)
	}
	for _, off := range []int{5, 13, 17, 25} {
		// The first differing field wins even when every later field is worse.
		a, b := base, base
		a.local, b.local = 0xffff, 1
		for i := off; i < 27; i++ {
			a.pdu[i], b.pdu[i] = 0xff, 0
		}
		a.pdu[off], b.pdu[off] = 0x7f, 0x80
		pair(a, b)
	}
	a := base
	a.local = 0x8001
	pair(a, base)
	a = base
	a.pdu[2] = 0
	pair(a, base)
	for _, costs := range [][4]uint32{
		{100, 65535, 100, 65536}, {100, 65536, 101, 1}, {100, 65536, 101, 65535},
		{0, 0xffffffff, 0xfffffffe, 1}, {0xffffffff, 1, 0, 0}, {0xffffffff, 0xffffffff, 1, 0},
	} {
		a, b := base, base
		binary.BigEndian.PutUint32(a.pdu[13:17], costs[0])
		binary.BigEndian.PutUint32(b.pdu[13:17], costs[2])
		a.cost, b.cost = costs[1], costs[3]
		pair(a, b)
	}
	req := priorityRequest(base, base)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP checked all flag octets, five priority fields and wide path costs")
}
