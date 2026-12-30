// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"testing"
)

type clockRow struct {
	rolePort
	values [9]uint32
}

func (x clockRow) appendRow(e *encoder) {
	x.appendPort(e)
	for _, n := range x.values {
		e.word(n)
	}
}

func timerRequest(bridge uint64, rows []clockRow, seconds uint32) []byte {
	var req encoder
	req.octet(13)
	req.wide(bridge)
	req.word(seconds)
	req.short(uint16(len(rows)))
	for _, row := range rows {
		row.appendRow(&req)
	}
	return req.buf
}

func lifetime(p rolePort) uint32 {
	if !p.stored {
		return 0
	}
	be := binary.BigEndian
	age := uint32(be.Uint16(p.pdu[27:29]))
	next := (age >> 8) + 1
	if age&255 >= 128 {
		next++
	}
	if next > uint32(be.Uint16(p.pdu[29:31]))>>8 {
		return 0
	}
	return 3 * max(256, uint32(be.Uint16(p.pdu[31:33])))
}

func checkTimers(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	packet[4] = 0x0e
	check := func(rows []clockRow, seconds uint32) []clockRow {
		t.Helper()
		var limits, clocks encoder
		ports := make([]rolePort, len(rows))
		for i, row := range rows {
			limits.word(lifetime(row.rolePort))
			for j, v := range row.values {
				delta := int64(seconds) << 8
				if j == 8 {
					delta = int64(seconds)
				}
				row.values[j] = uint32(max(0, int64(v)-delta))
			}
			row.stored = row.values[3] > 0
			ports[i] = row.rolePort
			clocks.flag(row.stored)
			for _, v := range row.values {
				clocks.word(v)
			}
		}
		report := roleReport(bridge, ports)
		if report == nil {
			t.Fatal("invalid timer fixture")
		}
		want := rstpHeader(state, true)
		want.buf = append(want.buf, report...)
		want.buf = append(want.buf, limits.buf...)
		offset := len(want.buf)
		got := checkRSTPReply(t, c, timerRequest(bridge, rows, seconds), append(want.buf, clocks.buf...))
		// Feed the driver's new clocks and message presence into later events.
		next := slices.Clone(rows)
		for i := range next {
			next[i].stored = got[offset] == 1
			offset++
			for j := range next[i].values {
				next[i].values[j] = be.Uint32(got[offset:])
				offset += 4
			}
		}
		return next
	}
	reject := func(rows ...clockRow) {
		t.Helper()
		checkRSTPReply(t, c, timerRequest(bridge, rows, 0xffffffff), rstpHeader(state, false).buf)
	}

	a := clockRow{rolePort{advertisement{packet, 0x8001, 1}, true, true},
		[9]uint32{0, 1, 255, 256, 257, 511, 512, 0xffffffff, 2}}
	b := a
	b.local, b.values[3] = 0x8002, 257
	pair := []clockRow{a, b}
	check(nil, 0)
	check(pair, 0)
	one := check(pair, 1)
	if !slices.Equal(check(one, 1), check(pair, 2)) {
		t.Fatal("two ticks did not compose")
	}
	// The old Root is Designated. Only the surviving Proposal can synchronize.
	ps := []rolePort{one[0].rolePort, one[1].rolePort}
	os := []observation{{local: a.local, role: 2, selected: true}, {local: b.local, role: 1, selected: true}}
	checkRSTPReply(t, c, syncRequest(bridge, ps, a.local, os), rstpHeader(state, false).buf)
	checkRSTPReply(t, c, syncRequest(bridge, ps, b.local, os), append(rstpHeader(state, true).buf, 1, 0, 0))
	check(pair, 1<<24)
	check(pair, 0xffffffff)

	for _, age := range []uint16{127, 128, 65151, 65152} {
		for _, limit := range []uint16{256, 511, 512, 65535} {
			if limit <= age {
				continue
			}
			for _, hello := range []uint16{0, 255, 256, 257, 65535} {
				x := a
				be.PutUint16(x.pdu[27:29], age)
				be.PutUint16(x.pdu[29:31], limit)
				be.PutUint16(x.pdu[31:33], hello)
				x.values[3] = lifetime(x.rolePort)
				check([]clockRow{x}, 0)
				x.values[3]++
				reject(x)
			}
		}
	}
	x := b
	x.stored = false
	reject(a, x)
	x = b
	x.enabled = false
	reject(a, x)
	x = b
	x.pdu[4] = 8
	reject(a, x)
	x = b
	x.pdu[35] = 1
	reject(a, x)
	reject(a, a)

	req := timerRequest(bridge, pair, 1)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	rows := make([]clockRow, 256)
	for i := range rows {
		rows[i] = a
		rows[i].local += uint16(i)
	}
	check(rows[:255], 1) // Simultaneous expiry.
	reject(rows...)

	rng := rand.New(rand.NewPCG(17, 22))
	for range 512 {
		rs := rows[:1+rng.IntN(16)]
		for i := range rs {
			p := &rs[i]
			p.cost = 1 + (rng.Uint32() >> 1)
			for j := range p.values {
				p.values[j] = rng.Uint32()
			}
			p.values[3] = uint32(rng.IntN(1537))
		}
		check(rs, uint32(rng.IntN(8)))
	}
	t.Log("RSTP timers checked rounding, expiry, reselection, Proposal and 512 generated snapshots")
}
