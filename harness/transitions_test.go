// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

type control struct {
	observation
	delay                                 uint16
	sync, disputed, reRoot, rapid, agreed bool
}

type change struct {
	role, phase byte
	fd          uint32
}

func transitionRequest(bridge uint64, rows []clockRow, seconds uint32, x control) []byte {
	req := encoder{buf: timerRequest(bridge, rows, seconds)}
	req.buf[0] = 14
	x.observation.appendTo(&req)
	req.short(x.delay)
	req.flag(x.sync)
	req.flag(x.disputed)
	req.flag(x.reRoot)
	req.flag(x.rapid)
	req.flag(x.agreed)
	return req.buf
}

// Compare all five elected roles against a table indexed by the two actual
// state bits. Column 2 (forwarding without learning) must always discard.
func phaseTable(x control, fd uint32, rr, otherRR, rb bool) change {
	reset := change{x.role, 0, uint32(x.delay)}
	if !x.selected || x.updating || x.sync || x.disputed {
		return reset
	}
	release := fd == 0
	switch x.role {
	case 1:
		release = release || x.rapid && !otherRR && !rb
	case 2:
		if rr && x.reRoot {
			return reset
		}
		release = release || x.rapid && x.agreed
	default:
		return reset
	}
	idx := 0
	if x.learn {
		idx++
	}
	if x.forward {
		idx += 2
	}
	fwd := change{x.role, 2, 0}
	if release {
		return [4]change{{x.role, 1, uint32(x.delay)}, fwd, reset, fwd}[idx]
	}
	return [4]change{{x.role, 0, fd}, {x.role, 1, fd}, reset, fwd}[idx]
}

func checkTransitions(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	check := func(rows []clockRow, seconds uint32, x control, result change) change {
		t.Helper()
		want := rstpHeader(state, true)
		offset := len(want.buf)
		want.octet(result.role)
		want.octet(result.phase)
		want.word(result.fd)
		got := checkRSTPReply(t, c, transitionRequest(bridge, rows, seconds, x), want.buf)
		return change{got[offset], got[offset+1], be.Uint32(got[offset+2:])}
	}
	reject := func(rows []clockRow, x control) {
		t.Helper()
		checkRSTPReply(t, c, transitionRequest(bridge, rows, 0, x), rstpHeader(state, false).buf)
	}
	rows := make([]clockRow, 5)
	for i := range rows {
		rows[i].rolePort = rolePort{advertisement{packet, 0x8001 + uint16(i), uint32(i + 1)}, true, true}
		rows[i].values[3] = 1536
	}
	be.PutUint32(rows[2].pdu[13:17], 30000)
	be.PutUint64(rows[3].pdu[17:25], bridge)
	rows[4].stored, rows[4].enabled, rows[4].values[3] = false, false, 0
	for i, role := range []byte{1, 3, 2, 4, 0} {
		for bits := range 1 << 13 {
			set := func(k int) bool { return bits&(1<<k) != 0 }
			count := func(k int) uint32 { return uint32(bits>>k&1) * 257 }
			o := observation{rows[i].local, role, set(0), set(1), set(2), set(3)}
			x := control{o, 512, set(4), set(5), set(6), set(7), set(8)}
			for j := range rows {
				rows[j].values[4] = 0
			}
			rows[i].values[2] = count(9)
			rows[i].values[4] = count(10)
			rows[(i+1)%len(rows)].values[4] = count(11)
			rows[i].values[5] = count(12)
			check(rows, 0, x, phaseTable(x, count(9), set(10), set(11), set(12)))
		}
	}

	// Drive two actual delay boundaries, confirming each requested phase
	// before the next call. There is no automatic actuation by the bridge.
	p := clockRow{rolePort: rolePort{advertisement{packet, 0x8001, 1}, true, false}}
	x := control{observation: observation{local: p.local, role: 2, selected: true}, delay: 512}
	p.values[2] = 257
	for _, step := range []struct {
		seconds uint32
		want    change
	}{
		{1, change{2, 0, 1}}, {1, change{2, 1, 512}}, {0, change{2, 1, 512}},
		{1, change{2, 1, 256}}, {1, change{2, 2, 0}}, {0, change{2, 2, 0}},
	} {
		got := check([]clockRow{p}, step.seconds, x, step.want)
		x.learn, x.forward, p.values[2] = got.phase >= 1, got.phase == 2, got.fd
	}
	x.sync = true
	check([]clockRow{p}, 0, x, change{2, 0, 512})
	x.sync, x.learn, x.forward = false, false, false
	check([]clockRow{p}, 0xffffffff, x, change{2, 1, 512})
	// Simultaneous expiry makes the previous Root Designated. The stale
	// observation cannot maintain or promote forwarding under the new role.
	old := rows[0]
	old.values[2], old.values[3] = 256, 256
	x.role, x.learn = 1, true
	check([]clockRow{old}, 1, x, change{2, 0, 512})
	x.forward = true
	check([]clockRow{old}, 1, x, change{2, 0, 512})
	x.forward = false
	check([]clockRow{old}, 0, x, change{1, 1, 256})

	// On a rapid Root transition, ignore this port's own rrWhile. The last
	// other port and the local backup timer must both have finished.
	root, peer := rows[0], rows[1]
	root.values[2], root.values[4], root.values[5] = 1024, 1024, 256
	peer.values[4] = 257
	x.rapid = true
	check([]clockRow{root, peer}, 1, x, change{1, 1, 768})
	peer.values[4] = 256
	check([]clockRow{root, peer}, 1, x, change{1, 2, 0})
	root.values[5] = 257
	check([]clockRow{root, peer}, 1, x, change{1, 1, 768})
	x.rapid = false

	reject(nil, x)
	reject([]clockRow{old, old}, x)
	x.local ^= 0x1000
	reject(rows, x)
	x.local, x.delay = old.local, 255
	reject(rows, x)
	x.delay = 256
	check([]clockRow{old}, 1, x, change{2, 0, 256})
	req := transitionRequest(bridge, rows, 0, x)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[len(req)-1] = 2
	checkRSTPReply(t, c, req, []byte{2})

	many := make([]clockRow, 256)
	for i := range many {
		many[i] = p
		many[i].local += uint16(i)
	}
	x.local, x.delay = many[254].local, 65535
	check(many[:255], 0, x, change{2, 0, 65535})
	reject(many, x)
	t.Log("RSTP transitions checked 40960 guard combinations, expiry, role changes and delay reload")
}
