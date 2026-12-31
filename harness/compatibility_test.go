// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// Exercise the strict version 2 boundary. No migration or region state is
// supplied. The MST extension is a structural probe with an opaque identifier.
func checkCompatibility(t *testing.T, c *Client, state Response, p [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	p[4] = 12 // Designated
	control := rstFrame(p)
	config := bytes.Clone(p[:35])
	config[2], config[3], config[4] = 0, 0, 0
	tcn := []byte{0, 0, 0, 0x80}
	mst := make([]byte, 102)
	copy(mst, p[:])
	mst[2] = 3
	binary.BigEndian.PutUint16(mst[36:], 64)
	copy(mst[93:101], p[17:25])
	mst[101] = 20

	var captures [][]byte
	for _, payload := range [][]byte{config, tcn, mst[:36], mst} {
		wire := append(bytes.Clone(control[:17]), payload...)
		binary.BigEndian.PutUint16(wire[12:], uint16(3+len(payload)))
		captures = append(captures, wire)
		if len(wire) < 60 {
			captures = append(captures, append(bytes.Clone(wire), make([]byte, 60-len(wire))...))
		}
	}
	for _, wire := range captures {
		var req encoder
		req.octet(17)
		req.short(uint16(len(wire)))
		checkRSTPReply(t, c, append(req.buf, wire...), rstpHeader(state, false).buf)

		// An ignored arrival must still let the current root expire.
		rows := []clockRow{{rolePort{advertisement{p, 0x8001, 1}, true, true}, [9]uint32{3: 512}}}
		step := func(frame []byte, seconds uint32, action byte) {
			t.Helper()
			want, next := arrivalReport(t, state, bridge, rows, seconds, 0, frame, action)
			request := arrivalRequest(bridge, rows, seconds, rows[0].local, frame)
			checkRSTPReply(t, c, request, want.buf)
			rows = next
		}
		step(wire, 1, ignored)
		step(wire, 1, ignored)
		step(control, 0, recorded)

		// Port 2 is forwarding with an unfiltered access VLAN.
		r, err := c.Receive(2, wire)
		if err != nil || r.Accepted || len(r.Outputs) != 0 {
			t.Fatalf("unexpected data reception for %x: %+v, %v", wire, r, err)
		}
		s, err := c.Snapshot()
		if err != nil || !s.Accepted || !slices.Equal(s.FDB, state.FDB) ||
			s.Generation != state.Generation || s.Sequence != state.Sequence || s.Now != state.Now {
			t.Fatalf("bridge changed after %x: %+v, %v", wire, s, err)
		}
	}
	t.Logf("RSTP compatibility checked %d STP and version 3 captures across expiry and recovery", len(captures))
}
