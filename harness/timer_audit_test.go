// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

// RSTP-TIMERS. Pin the roles and lifetime independently of the general
// election and lifetime oracles. The peer advertises a better root.
func checkTimerAudit(t *testing.T, c *Client, state Response, p [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	p[4] = 12 // Designated
	frame := rstFrame(p)
	truncated := frame[:52]
	port := rolePort{advertisement{p, 0x8001, 1}, true, true}
	step := func(row clockRow, seconds uint32, wire []byte, action, role byte, clocks [9]uint32) clockRow {
		t.Helper()
		var next clockRow
		next.rolePort, next.values = row.rolePort, clocks
		next.stored = clocks[3] > 0
		if action != ignored {
			next.pdu = p
		}
		want := rstpHeader(state, true)
		want.octet(action)
		if next.stored {
			_, path := next.advertisement.keys()
			want.buf = append(want.buf, path...)
		} else {
			want.wide(bridge)
			want.word(0)
			want.wide(bridge)
			want.word(0)
		}
		want.octet(role)
		next.appendRow(&want)
		req := arrivalRequest(bridge, []clockRow{row}, seconds, row.local, wire)
		checkRSTPReply(t, c, req, want.buf)
		return next
	}

	// Each duration straddles the 256-unit threshold. Only txCount
	// decrements by one. At exactly zero the same BPDU is recorded anew.
	for _, tc := range []struct {
		before, after [9]uint32
		role, action  byte
	}{
		{[9]uint32{255, 256, 257, 255, 256, 257, 255, 256, 0}, [9]uint32{0, 0, 1, 0, 0, 1, 0, 0, 0}, 2, recorded},
		{[9]uint32{256, 257, 255, 256, 257, 255, 256, 257, 1}, [9]uint32{0, 1, 0, 0, 1, 0, 0, 1, 0}, 2, recorded},
		{[9]uint32{257, 255, 256, 257, 255, 256, 257, 255, 2}, [9]uint32{1, 0, 0, 1, 0, 0, 1, 0, 1}, 1, repeated},
	} {
		row := clockRow{port, tc.before}
		step(row, 1, nil, ignored, tc.role, tc.after)
		step(row, 1, truncated, ignored, tc.role, tc.after)
		reloaded := tc.after
		reloaded[3] = 1536 // 3 x 2 s at 256 units per second
		step(row, 1, frame, tc.action, 1, reloaded)
	}

	// Start empty. Refresh at t=5, lose the message at t=11 and
	// receive a delayed copy at t=12. Carry each checked row forward.
	port.stored = false
	row := clockRow{rolePort: port}
	row = step(row, 0, frame, recorded, 1, [9]uint32{3: 1536})
	row = step(row, 5, frame, repeated, 1, [9]uint32{3: 1536})
	row = step(row, 5, nil, ignored, 1, [9]uint32{3: 256})
	row = step(row, 1, truncated, ignored, 2, [9]uint32{})
	step(row, 1, frame, recorded, 1, [9]uint32{3: 1536})
	t.Log("RSTP-TIMERS checked 9 boundary cases and 5 chained arrivals including expiry and delayed recovery")
}
