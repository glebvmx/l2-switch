// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"os"
	"slices"
	"testing"
)

func checkFlushMap(t *testing.T, c *Client, state Response, packet [36]byte, first tcEvent,
	encode func([]clockRow, uint32, uint16, []tcEvent) []byte,
	oracle func(Response, []uint16, []clockRow, uint32, uint16, ...tcEvent) []byte) {
	t.Helper()
	rows := make([]clockRow, 255)
	ports := make([]targetPort, len(rows))
	for i := range rows {
		local := uint16(0x8001 + i)
		rows[i].rolePort = rolePort{advertisement{packet, local, 1}, true, false}
		ports[i] = targetPort{17, observation{local, 2, true, false, true, true}, false}
	}
	rows[0].values[1] = 99 // still a flush target, with no new_info
	first.stamp, first.propagate = 17, true
	first.local, first.report = ports[1].local, ports[1].observation
	replay := first
	replay.issue, replay.confirmed = false, false
	request := func(gen uint64, xs []clockRow, ids []uint16, events ...tcEvent) []byte {
		e := encoder{buf: encode(xs, 0, 512, events)}
		e.buf[0] = 33
		e.wide(gen)
		e.short(uint16(len(ids)))
		for i, id := range ids {
			e.short(rows[i].local)
			e.short(id)
		}
		return e.buf
	}
	check := func(c *Client, s Response, ids []uint16) []byte {
		t.Helper()
		xs := rows[:len(ids)]
		a, b := first, replay
		a.ports, b.ports = ports[:len(ids)], ports[:len(ids)]
		reply := checkRSTPReply(t, c, request(s.Generation, xs, ids, a, b), oracle(s, ids, xs, 0, 512, a, b))
		// First sample has a confirmed signal, two masks and one excluded source.
		start := len(rstpHeader(s, true).buf) + 2 + 8 + 2*len(ids)
		return reply[start : start+8+2+2*(len(ids)-1)]
	}
	plan := check(c, state, []uint16{1, 2}) // live FDB entry on port 1 must survive
	checkCommands(t, c, state, plan, []uint16{1}, true)
	check(c, state, []uint16{2, 1})
	first.ports, replay.ports = ports[:2], ports[:2]
	reject := func(body []byte) { t.Helper(); checkRSTPReply(t, c, body, rstpHeader(state, false).buf) }
	ids := []uint16{2, 1}
	xs := rows[:2]
	for _, p := range []tcEvent{first, replay} {
		for _, gen := range []uint64{0, state.Generation + 1, state.Generation + 1<<48} {
			reject(request(gen, xs, ids, p))
		}
		for _, bad := range [][]uint16{nil, {1}, {1, 2, 3}, {1, 1}, {2, 2}, {0, 2}, {2, 3}} {
			reject(request(state.Generation, xs, bad, p))
		}
		for _, offset := range []int{8, 4} {
			body := request(state.Generation, xs, ids, p)
			body[len(body)-offset] ^= 0x10 // same number, wrong priority
			reject(body)
		}
		body := request(state.Generation, xs, ids, p)
		copy(body[len(body)-4:], body[len(body)-8:len(body)-6])
		reject(body)
	}
	good := request(state.Generation, xs, ids, first)
	for i := range good {
		checkRSTPReply(t, c, good[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(good, 0), []byte{2})

	// Reconfigure a separate bridge with identical IDs. Its old mapping
	// must fail despite unchanged rows, command generation and poll stamp.
	other, err := Start(os.Getenv("RATTLER_DRIVER"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	}()
	cfg := Config{Capacity: 64, TTL: 300}
	reverse := make([]uint16, len(rows))
	for i := range rows {
		id := uint16(65535 - len(rows) + 1 + i)
		cfg.Ports = append(cfg.Ports, Port{ID: id, Admin: true, VLAN: VLAN{PVID: U16(20), Allowed: []uint16{20}}})
		reverse[len(rows)-1-i] = id
	}
	first.ports = ports
	for gen := uint64(0); gen < 2; gen++ {
		s, err := other.ApplyConfig(gen, cfg)
		if err != nil || !s.Accepted || s.Generation != gen+1 {
			t.Fatalf("configuration %+v (%v)", s, err)
		}
		plan := check(other, s, reverse)
		// A coherent subset still omits one configured port.
		subset := first
		subset.ports = ports[:254]
		checkRSTPReply(t, other, request(s.Generation, rows[:254], reverse[:254], subset), rstpHeader(s, false).buf)
		checkRSTPReply(t, other, request(gen, rows, reverse, first), rstpHeader(s, false).buf)
		bad := slices.Clone(reverse)
		bad[254] = bad[253]
		checkRSTPReply(t, other, request(s.Generation, rows, bad, first), rstpHeader(s, false).buf)
		checkFlushCommands(t, other, s, plan, reverse)
	}
	checkFlushEffect(t, other, check)
	t.Log("RSTP flush map checked reconfiguration, malformed bindings, replay, live timers and 255 ports")
}
