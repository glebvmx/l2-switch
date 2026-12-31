// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"math"
	"slices"
	"testing"
)

func planBytes(g uint64, ids []uint16) []byte {
	var e encoder
	e.wide(g)
	e.short(uint16(len(ids)))
	for _, id := range ids {
		e.short(id)
	}
	return e.buf
}

// Compare every opcode 7 body and return the actual bytes for dispatch.
func checkCommands(t *testing.T, c *Client, s Response, plan []byte, ids []uint16, accepted bool) []byte {
	t.Helper()
	want := rstpHeader(s, accepted)
	start := len(want.buf)
	if accepted {
		want.short(uint16(len(ids)))
		start += 2
		for i, id := range ids {
			want.octet(flushPort)
			want.wide(s.Generation)
			want.wide(s.Sequence + uint64(i) + 1)
			want.short(id)
		}
	}
	reply := checkRSTPReply(t, c, append([]byte{34}, plan...), want.buf)
	return reply[start:]
}

func checkFlushCommands(t *testing.T, c *Client, s Response, plan []byte, reverse []uint16) {
	t.Helper()
	g := s.Generation
	checkCommands(t, c, s, plan, nil, false) // no accepted link snapshot yet
	checkCommands(t, c, s, planBytes(g, nil), nil, true)
	links := make([]Link, len(reverse))
	for i, id := range reverse {
		links[len(links)-1-i] = Link{ID: id, Mode: Forward}
	}
	update := func(seq uint64) {
		t.Helper()
		r, err := c.UpdateSTP(g, seq, links)
		if err != nil || !r.Accepted || r.Sequence != seq {
			t.Fatalf("STP snapshot %+v (%v)", r, err)
		}
		s = r
	}
	update(1)
	for _, old := range []uint64{g - 1, g + 1<<48} {
		checkCommands(t, c, s, planBytes(old, nil), nil, false)
		checkCommands(t, c, s, planBytes(old, reverse), nil, false)
	}
	for _, id := range []uint16{0, 1, reverse[0]} {
		bad := slices.Clone(reverse)
		bad[len(bad)-1] = id
		checkCommands(t, c, s, planBytes(g, bad), nil, false)
	}
	checkCommands(t, c, s, planBytes(g, append(slices.Clone(reverse), 1)), nil, false)
	req := append([]byte{34}, planBytes(g, reverse[:2])...)
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkCommands(t, c, s, planBytes(g, reverse), reverse, true)

	// A newer STP snapshot consumes part of the shared sequence space.
	// Exactly the 254 recipients selected by opcode 33 still fit.
	update(math.MaxUint64 - 254)
	checkCommands(t, c, s, planBytes(g, reverse), nil, false)
	ids := slices.Delete(slices.Clone(reverse), 1, 2)
	commands := checkCommands(t, c, s, plan, ids, true)
	const size = 1 + 8 + 8 + 2
	for i := 0; i < len(commands); i += size {
		s.Sequence++
		checkRSTPReply(t, c, commands[i:i+size], rstpHeader(s, true).buf)
	}
	checkRSTPReply(t, c, commands[:size], rstpHeader(s, false).buf)
	checkCommands(t, c, s, plan, nil, false)
	checkCommands(t, c, s, planBytes(g, nil), nil, true)
	t.Log("RSTP flush commands checked 255 ports, exact fit, exhaustion, stale generations and replay")
}
