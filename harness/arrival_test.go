// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"math/rand/v2"
	"testing"
)

func arrivalRequest(bridge uint64, rows []clockRow, s uint32, target uint16, frame []byte) []byte {
	e := encoder{buf: timerRequest(bridge, rows, s)}
	e.buf[0] = 19
	e.short(target)
	e.short(uint16(len(frame)))
	return append(e.buf, frame...)
}

// Compute the expected roles by sorting the resulting network-order
// keys. Only the specified position consumes the supplied capture.
func arrivalReport(t *testing.T, state Response, bridge uint64, rows []clockRow, s uint32, i int, frame []byte, action byte) (encoder, []clockRow) {
	t.Helper()
	next := make([]clockRow, len(rows))
	ports := make([]rolePort, len(rows))
	for j, x := range rows {
		if i == j {
			next[j] = x.after(s, frame, action)
		} else {
			next[j] = x.after(s, nil, ignored)
		}
		ports[j] = next[j].rolePort
	}
	report := roleReport(bridge, ports)
	if report == nil {
		t.Fatal("invalid arrival fixture")
	}
	want := rstpHeader(state, true)
	want.octet(action)
	want.buf = append(want.buf, report...)
	for _, x := range next {
		x.appendRow(&want)
	}
	return want, next
}

func checkArrival(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	request := func(rows []clockRow, s uint32, target uint16, frame []byte) []byte {
		return arrivalRequest(bridge, rows, s, target, frame)
	}
	reject := func(rows []clockRow, s uint32, target uint16, frame []byte) {
		t.Helper()
		checkRSTPReply(t, c, request(rows, s, target, frame), rstpHeader(state, false).buf)
	}
	check := func(rows []clockRow, s uint32, i int, frame []byte, action byte) []clockRow {
		t.Helper()
		want, next := arrivalReport(t, state, bridge, rows, s, i, frame, action)
		checkRSTPReply(t, c, request(rows, s, rows[i].local, frame), want.buf)
		return next
	}

	a := clockRow{rolePort{advertisement{packet, 0xf001, 1}, true, true},
		[9]uint32{511, 256, 257, 256, 255, 512, 1024, 0xffffffff, 3}}
	b, d := a, a
	b.local, b.cost, b.values[3] = 0x8002, 2, 257
	d.local, d.cost, d.values[3] = 3, 3, 257
	p := packet
	p[5], p[24] = 0x81, 4
	worse := rstFrame(p)
	rows := []clockRow{a, b, d}
	next := check(rows, 1, 1, worse, ignored)
	// The old root has expired. Both other rows have one unit left.
	check(next, 1, 1, worse, recorded)
	check(rows, 1, 1, worse[:52], ignored)
	check(rows, 0xffffffff, 2, nil, ignored)
	check(rows, 1<<24, 2, worse, recorded)
	p = packet
	p[4] ^= 2
	check(rows, 1, 1, rstFrame(p), repeated)
	check(rows, 1, 0, rstFrame(p), recorded)
	off := clockRow{rolePort: rolePort{advertisement{local: 4}, false, false}}
	check([]clockRow{a, off}, 1, 1, worse, ignored)

	// A surviving overflow invalidates the whole result, even if the
	// candidate loses. An expiring or replaced overflow is immaterial.
	frame := rstFrame(packet)
	high := d
	be.PutUint32(high.pdu[13:], 0xffffffff)
	reject([]clockRow{a, high}, 0, a.local, frame)
	reject(rows, 1, b.local, rstFrame(high.pdu))
	check([]clockRow{a, high}, 2, 0, frame, recorded)
	check([]clockRow{a, high}, 0, 1, frame, recorded)
	be.PutUint64(high.pdu[17:], bridge^(1<<60))
	check(rows, 1, 0, rstFrame(high.pdu), recorded)
	be.PutUint32(p[13:], 0xffffffff-b.cost)
	check(rows, 1, 1, rstFrame(p), recorded)

	reject(nil, 0, b.local, frame)
	reject(rows, 1, 2, frame)
	reject([]clockRow{b, a}, 1, b.local, frame)
	reject([]clockRow{a, a}, 1, a.local, frame)
	bad := b
	bad.local = 1
	reject([]clockRow{a, bad}, 1, a.local, frame)
	bad = b
	bad.values[3] = lifetime(bad.rolePort) + 1
	reject([]clockRow{a, bad}, 0xffffffff, a.local, frame)
	reject([]clockRow{a, bad}, 0xffffffff, bad.local, frame)
	bad = b
	bad.pdu[35] = 1
	reject([]clockRow{a, bad}, 1, a.local, frame)

	all := make([]clockRow, 256)
	for i := range all {
		all[i] = b
		all[i].local = uint16(i + 1)
	}
	check(all[:255], 1, 0, frame, repeated)
	check(all[:255], 1, 254, frame, repeated)
	reject(all, 1, 1, frame)
	req := request(rows, 1, b.local, frame)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkRSTPReply(t, c, request(rows, 1, b.local, make([]byte, 4097)), []byte{2})

	// Alternate losses, repeats and replacements across changing priorities,
	// receiving positions, path metrics, remaining lifetimes and timer values.
	rng := rand.New(rand.NewPCG(19, 255))
	for n := range 512 {
		s := rng.Uint32N(6)
		group := make([]clockRow, 1+rng.IntN(16))
		i := rng.IntN(len(group))
		for j := range group {
			x := a
			x.local = uint16(j+1) | uint16(rng.Uint32())&0xf000
			x.cost = 1 + rng.Uint32N(65536)
			for k := range x.values {
				x.values[k] = rng.Uint32()
			}
			x.values[3] = rng.Uint32N(1537)
			group[j] = x
		}
		switch n % 4 {
		case 0:
			group[i].values[3] = s*256 + 1
			check(group, s, i, worse, ignored)
		case 1:
			group[i].values[3] = s * 256
			check(group, s, i, worse, recorded)
		case 2:
			group[i].values[3] = s*256 + 1
			check(group, s, i, frame, repeated)
		case 3:
			check(group, s, i, frame[:rng.IntN(53)], ignored)
		}
	}
	t.Log("RSTP arrival checked expiry, full IDs, final path overflow, 255 ports and 512 snapshots")
}
