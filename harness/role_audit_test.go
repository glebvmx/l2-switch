// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// RSTP-ROLES. Reverse event order while retaining port-number row order.
// Port B wins an otherwise exact tie because it has higher local priority.
func checkRoleAudit(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	packet[4] = 12
	const a, b = 0, 1
	count := 0
	for _, tc := range []struct {
		reason       string
		costA, costB uint32
		localA       uint16
		winner       int
	}{
		{"lower A cost", 1, 2, 0xf001, a},
		{"lower B cost", 2, 1, 0xf001, b},
		{"equal paths", 1, 1, 0xf001, b},
		{"sender bridge", 1, 1, 0xf001, a},
		{"sender port", 1, 1, 0xf001, a},
		{"local priority", 1, 1, 0x7001, a},
	} {
		pdus := [2][36]byte{packet, packet}
		switch tc.reason {
		case "sender bridge":
			pdus[a][17] = 0x80
		case "sender port":
			binary.BigEndian.PutUint16(pdus[a][25:], 0x8001)
		}
		var elected []byte
		for _, first := range []int{a, b} {
			rows := []clockRow{
				{rolePort: rolePort{advertisement{pdus[a], tc.localA, tc.costA}, true, false}},
				{rolePort: rolePort{advertisement{pdus[b], 0x8002, tc.costB}, true, false}},
			}
			previous := [2]byte{2, 2}
			arrive := func(i int, action byte, root int, other byte) []byte {
				t.Helper()
				frame := rstFrame(pdus[i])
				want, next := arrivalReport(t, state, bridge, rows, 0, i, frame, action)
				req := arrivalRequest(bridge, rows, 0, rows[i].local, frame)
				got := checkRSTPReply(t, c, req, want.buf)
				rows = next
				report := got[len(rstpHeader(state, true).buf)+1:]
				roles := [2]byte{other, other}
				roles[root] = 1
				_, path := rows[root].advertisement.keys()
				if !bytes.Equal(report[:24], path) || !bytes.Equal(report[24:26], roles[:]) {
					t.Fatalf("RSTP-ROLES %s, first %d, arrival %d, vector and roles %x", tc.reason, first, i, report[:26])
				}

				// Probe phase requests separately. A prior forwarding observation
				// cannot keep a changed or blocked port forwarding.
				for j, role := range roles {
					o := observation{local: rows[j].local, role: previous[j], selected: true, learn: true, forward: true}
					x := control{observation: o, delay: 512}
					out := rstpHeader(state, true)
					out.octet(role)
					if role == previous[j] && (role == 1 || role == 2) {
						out.octet(2)
						out.word(0)
					} else {
						out.octet(0)
						out.word(512)
					}
					checkRSTPReply(t, c, transitionRequest(bridge, rows, 0, x), out.buf)
				}
				previous = roles
				return report
			}
			arrive(first, recorded, first, 2)
			result := arrive(1-first, recorded, tc.winner, 3)
			if elected != nil && !bytes.Equal(elected, result) {
				t.Fatalf("RSTP-ROLES arrival order changed %s result", tc.reason)
			}
			elected = result

			// Disabling a port requires removing its received information.
			w := tc.winner
			rows[w].enabled = false
			req := arrivalRequest(bridge, rows, 0, rows[w].local, rstFrame(pdus[w]))
			checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
			rows[w].stored, rows[w].values[3] = false, 0
			arrive(w, ignored, 1-w, 0)
			count++
		}
	}
	t.Logf("RSTP-ROLES checked %d arrival orders, role and phase requests, stale rows and root loss", count)
}
