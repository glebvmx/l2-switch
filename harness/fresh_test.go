// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

func checkFresh(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	request := func(rows []clockRow, s uint32, id uint16, frame []byte, obs []observation) []byte {
		e := encoder{buf: arrivalRequest(bridge, rows, s, id, frame)}
		e.buf[0] = 20
		e.short(uint16(len(obs)))
		for _, o := range obs {
			o.appendTo(&e)
		}
		return e.buf
	}
	check := func(rows []clockRow, s uint32, i int, frame []byte, obs []observation, action byte, plan bool) {
		t.Helper()
		want, _ := arrivalReport(t, state, bridge, rows, s, i, frame, action)
		want.flag(plan)
		if plan {
			mask := make([]byte, len(obs))
			for j, o := range obs {
				if o.role != 1 && (o.learn || o.forward) {
					mask[j] = 1
				}
			}
			want.flag(!slices.Contains(mask, 1))
			want.buf = append(want.buf, mask...)
		}
		checkRSTPReply(t, c, request(rows, s, rows[i].local, frame, obs), want.buf)
	}

	packet[4] = 0x0e
	frame := rstFrame(packet)
	a := clockRow{rolePort{advertisement{packet, 0xf001, 1}, true, true},
		[9]uint32{511, 256, 257, 256, 255, 512, 1024, 0xffffffff, 3}}
	b, d := a, a
	b.local, b.cost, b.values[3] = 0x8002, 2, 257
	d.local, d.cost, d.values[3] = 3, 3, 257
	rows := []clockRow{a, b, d}
	old := []observation{{local: a.local, role: 1, selected: true},
		{local: b.local, role: 3, selected: true}, {local: d.local, role: 3, selected: true}}
	now := slices.Clone(old)
	now[0].role, now[1].role = 2, 1

	// At one second the first Root expires. A repeated Proposal at the
	// second port is eligible under the new roles only.
	check(rows, 0, 1, frame, old, repeated, true)
	check(rows, 1, 1, frame, old, repeated, false)
	check(rows, 1, 1, frame, now, repeated, true)
	check(rows, 1, 0, frame, old, recorded, true)

	// The old target Proposal survives with one unit left. Even a new
	// Proposal from a losing competitor cannot start a round.
	loser := packet
	loser[5], loser[24] = 0x81, 4
	group := slices.Clone(frame)
	group[6] |= 1
	for _, bad := range [][]byte{nil, frame[:52], group, rstFrame(loser)} {
		check(rows, 1, 1, bad, now, ignored, false)
	}
	clearFlag := packet
	clearFlag[4] &^= 2
	check(rows, 1, 1, rstFrame(clearFlag), now, repeated, false)
	cleared := slices.Clone(rows)
	cleared[1].pdu = clearFlag
	check(cleared, 1, 1, frame, now, repeated, true)
	check(cleared, 1, 1, rstFrame(clearFlag), now, repeated, false)

	// A new Designated target and a reflected Alternate cannot qualify.
	higher := packet
	higher[5] = 0xa0
	designated := slices.Clone(old)
	designated[1].role = 2
	check(rows, 0, 1, rstFrame(higher), designated, recorded, false)
	reflected := packet
	binary.BigEndian.PutUint64(reflected[17:], bridge^(1<<60))
	binary.BigEndian.PutUint16(reflected[25:], b.local^0x1000)
	check(rows, 0, 1, rstFrame(reflected), old, recorded, false)

	for _, obs := range [][]observation{nil, now[:2], append(slices.Clone(now), now[0]), {now[2], now[1], now[0]}} {
		check(rows, 1, 1, frame, obs, repeated, false)
	}
	for i := range now {
		obs := slices.Clone(now)
		obs[i].selected = false
		check(rows, 1, 1, frame, obs, repeated, false)
		obs[i] = now[i]
		obs[i].updating = true
		check(rows, 1, 1, frame, obs, repeated, false)
		obs[i] = now[i]
		obs[i].local ^= 0x1000
		check(rows, 1, 1, frame, obs, repeated, false)
		obs[i] = now[i]
		obs[i].role = 4
		check(rows, 1, 1, frame, obs, repeated, false)
	}

	// Every combination of learning and forwarding, for both eligible
	// target roles and both incoming Proposal bit values.
	for bits := range 64 {
		obs := slices.Clone(now)
		for j := range obs {
			obs[j].learn = bits&(1<<(2*j)) != 0
			obs[j].forward = bits&(2<<(2*j)) != 0
		}
		for _, i := range []int{1, 2} {
			check(rows, 1, i, frame, obs, repeated, true)
			check(rows, 1, i, rstFrame(clearFlag), obs, repeated, false)
		}
	}

	for len(rows) < 255 {
		id := uint16(len(rows) + 1)
		rows = append(rows, clockRow{rolePort: rolePort{advertisement: advertisement{local: id}}})
		now = append(now, observation{local: id, selected: true})
	}
	check(rows, 1, 1, frame, now, repeated, true)
	now[254].updating = true
	check(rows, 1, 1, frame, now, repeated, false)
	checkRSTPReply(t, c, request(rows, 1, 2, frame, now), rstpHeader(state, false).buf)
	checkRSTPReply(t, c, request(rows, 1, b.local, frame, make([]observation, 257)), []byte{2})
	req := request(rows[:3], 1, b.local, frame, now[:3])
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[len(req)-5] = 5
	checkRSTPReply(t, c, req, []byte{2})
	t.Log("RSTP fresh Proposal checked ignored captures, new roles, 256 flag cases and 255 ports")
}
