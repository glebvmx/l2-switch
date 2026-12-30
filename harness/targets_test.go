// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

func targetRequest(bridge uint64, rows []clockRow, seconds uint32, source uint16, samples []tcInput) []byte {
	req := encoder{buf: timerRequest(bridge, rows, seconds)}
	req.buf[0] = 16
	req.short(source)
	req.short(uint16(len(samples)))
	for _, x := range samples {
		x.appendTo(&req)
	}
	return req.buf
}

func checkTargets(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	check := func(rows []clockRow, s uint32, source uint16, samples []tcInput, mask []bool) {
		t.Helper()
		want := rstpHeader(state, mask != nil)
		for _, target := range mask {
			want.flag(target)
		}
		checkRSTPReply(t, c, targetRequest(bridge, rows, s, source, samples), want.buf)
	}
	be := binary.BigEndian
	rows := make([]clockRow, 6)
	samples := make([]tcInput, len(rows))
	for i, role := range []byte{1, 3, 2, 4, 0, 2} {
		local := 0x8001 + uint16(i)
		rows[i].rolePort = rolePort{advertisement{packet, local, uint32(i + 1)}, role != 0, i < 4}
		if rows[i].stored {
			rows[i].values[3] = 1536
		}
		samples[i] = tcInput{observation: observation{local, role, true, false, true, true}, hello: 512}
	}
	be.PutUint32(rows[2].pdu[13:17], 30000)
	be.PutUint64(rows[3].pdu[17:25], bridge)

	// Only fixture positions 0, 2 and 5 can participate. Vary forwarding
	// and edge independently even on blocked ports. Check every source,
	// including the last one, with simultaneous events on other ports.
	for bits := range 1 << 12 {
		active := 0b100101 & (bits >> 6) &^ bits
		for i := range samples {
			samples[i].edge = bits&(1<<i) != 0
			samples[i].forward = bits&(1<<(i+6)) != 0
			samples[i].wasActive = i%2 == 0
			samples[i].received = i%2 == 0
		}
		for i := range samples {
			mask := make([]bool, len(rows))
			if active&(1<<i) != 0 {
				for j := range mask {
					mask[j] = i != j && active&(1<<j) != 0
				}
			}
			check(rows, 0, rows[i].local, samples, mask)
		}
	}

	// The chosen source is quiet despite an incoming propagation, a stored
	// TC bit and concurrent detections on other ports. Still validate all rows.
	for i := range samples {
		samples[i].edge, samples[i].forward = false, true
		samples[i].wasActive, samples[i].received = false, false
	}
	id := samples[0].local
	samples[0].wasActive, samples[0].propagated = true, true
	check(rows, 0, id, samples, make([]bool, len(rows)))
	for i := range samples {
		for _, mutate := range []func(*tcInput){
			func(x *tcInput) { x.local ^= 0x1000 },
			func(x *tcInput) { x.role = (x.role + 1) % 5 },
			func(x *tcInput) { x.selected = false },
			func(x *tcInput) { x.updating = true },
			func(x *tcInput) { x.learn = false },
			func(x *tcInput) { x.hello = 255 },
		} {
			bad := slices.Clone(samples)
			mutate(&bad[i])
			check(rows, 0, id, bad, nil)
		}
	}
	check(rows, 0, id^0x1000, samples, nil)
	check(rows, 0, id, samples[1:], nil)
	check(rows, 0, id, append(slices.Clone(samples), samples[0]), nil)
	bad := slices.Clone(samples)
	bad[1], bad[2] = bad[2], bad[1]
	check(rows, 0, id, bad, nil)
	check(nil, 0, id, nil, nil)

	// One second moves Root from port 1 to port 2. Check the mask against
	// actual single-port replies on the same snapshot, without a second tick.
	rows[0].values[3], rows[1].values[3] = 256, 257
	samples[0].received, samples[0].propagated = true, false
	check(rows[:2], 1, id, samples[:2], nil)
	samples[0].role, samples[1].role = 2, 1
	var active, send [2]bool
	for i, x := range samples[:2] {
		want := rstpHeader(state, true)
		n := len(want.buf)
		want.buf = append(want.buf, 1, byte(i), 1, byte(i))
		want.word(uint32(i) * 768)
		got := checkRSTPReply(t, c, tcRequest(bridge, rows[:2], 1, x), want.buf)[n:]
		active[i], send[i] = got[0] == 1, got[2] == 1
	}
	check(rows[:2], 1, samples[0].local, samples[:2], []bool{false, send[0] && active[1]})
	check(rows[:2], 1, samples[1].local, samples[:2], []bool{send[1] && active[0], false})

	// The stream has a MAC on bridge port 1. Target it with the same numeric
	// ID and let the enclosing snapshot assertion detect any accidental flush.
	many := make([]clockRow, 256)
	all := make([]tcInput, len(many))
	mask := make([]bool, len(many))
	for i := range many {
		local := uint16(i + 1)
		many[i].rolePort = rolePort{advertisement{packet, local, 1}, true, false}
		all[i] = tcInput{observation: observation{local, 2, true, false, true, true}, hello: 256}
		mask[i] = local != 2
	}
	check(many[:1], 0, 1, all[:1], []bool{false})
	check(many[:2], 0, 2, all[:2], mask[:2])
	check(many[:255], 0, 2, all[:255], mask[:255])
	check(many, 0, 2, all, nil)
	req := targetRequest(bridge, many[:2], 0, 2, all[:2])
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[len(req)-1] = 2
	checkRSTPReply(t, c, req, []byte{2})
	oversize := targetRequest(bridge, nil, 0, 2, make([]tcInput, 257))
	checkRSTPReply(t, c, oversize, []byte{2})
	t.Log("RSTP targets checked 24576 source masks, quiet sources, reselection and 255 ports")
}
