// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

type proposalPort struct {
	epoch, bridge, root uint64
	cost                uint32
	obs                 observation
	rapid, p2p          bool
}

func (x proposalPort) appendTo(e *encoder) {
	e.wide(x.epoch)
	e.wide(x.bridge)
	e.wide(x.root)
	e.word(x.cost)
	x.obs.appendTo(e)
	e.flag(x.rapid)
	e.flag(x.p2p)
}

// The two replies come from actual opcode 46 and 26 exchanges with this Proposal.
func checkReceipt(t *testing.T, c *Client, state Response, offer [36]byte, root, alternate []byte) {
	t.Helper()
	be := binary.BigEndian
	type port = proposalPort
	type event struct {
		p        port
		captured uint64
		frame    []byte
	}
	local := port{1<<40 + 7, be.Uint64(offer[17:]), be.Uint64(offer[5:]), be.Uint32(offer[13:]),
		observation{local: be.Uint16(offer[25:]), role: 2, selected: true}, true, true}
	sent := rstFrame(offer)
	request := func(p port, proposal []byte, events ...event) []byte {
		e := encoder{buf: []byte{27}}
		writeFrame := func(b []byte) {
			e.short(uint16(len(b)))
			e.buf = append(e.buf, b...)
		}
		p.appendTo(&e)
		writeFrame(proposal)
		e.short(uint16(len(events)))
		for _, x := range events {
			x.p.appendTo(&e)
			e.wide(x.captured)
			writeFrame(x.frame)
		}
		return e.buf
	}
	// Results per event are (accepted, still pending).
	check := func(events []event, flags ...byte) {
		t.Helper()
		want := rstpHeader(state, true)
		checkRSTPReply(t, c, request(local, sent, events...), append(want.buf, flags...))
	}
	reject := func(p port, b []byte) {
		t.Helper()
		checkRSTPReply(t, c, request(p, b), rstpHeader(state, false).buf)
	}
	reply := func(b []byte) event { return event{local, local.epoch, b} }
	ok := reply(root)
	check(nil)
	// A missed capture leaves the offer live. A role or medium change
	// closes it even if the delayed reply arrives after restoration.
	check([]event{reply(nil), ok, ok}, 0, 1, 1, 0, 0, 0)
	otherRole, shared := local, local
	otherRole.obs.role, shared.p2p = 1, false
	for _, invalid := range []port{otherRole, shared} {
		check([]event{reply(nil), {invalid, local.epoch, nil}, ok}, 0, 1, 0, 0, 0, 0)
	}
	for _, b := range [][]byte{root, alternate, root[:53], alternate[:53]} {
		check([]event{reply(b), ok}, 1, 0, 0, 0)
	}
	for _, g := range []uint64{0, local.epoch - 1, local.epoch + 1, 7, ^uint64(0)} {
		check([]event{{local, g, root}, ok}, 0, 1, 1, 0)
	}

	// Local invalidation precedes parsing and is terminal even on a
	// stale or missing capture. Returning to Designated cannot revive it.
	for _, change := range []func(*port){
		func(p *port) { p.obs.role = 0 },
		func(p *port) { p.obs.role = 1 },
		func(p *port) { p.obs.role = 3 },
		func(p *port) { p.obs.role = 4 },
		func(p *port) { p.obs.local ^= 0x1000 },
		func(p *port) { p.obs.updating = true },
		func(p *port) { p.obs.selected = false },
		func(p *port) { p.obs.forward = true },
		func(p *port) { p.bridge ^= 1 << 60 },
		func(p *port) { p.root++ },
		func(p *port) { p.cost++ },
		func(p *port) { p.p2p = false },
		func(p *port) { p.rapid = false },
	} {
		p := local
		change(&p)
		reject(p, sent)
		check([]event{{p, local.epoch, root}, ok}, 0, 0, 0, 0)
		check([]event{{p, 0, nil}, ok}, 0, 0, 0, 0)
	}
	changed := local
	changed.epoch++
	check([]event{{changed, local.epoch, root}, ok}, 0, 0, 0, 0)
	// Reissue the same bytes under a new epoch. A queued old reply must
	// leave the new offer available for its own response.
	want := rstpHeader(state, true)
	checkRSTPReply(t, c, request(changed, sent, event{changed, local.epoch, root},
		event{changed, changed.epoch, alternate}), append(want.buf, 0, 1, 1, 0))

	for i := range 256 {
		b := slices.Clone(root)
		b[21] = byte(i)
		switch i &^ 1 {
		case 0x44, 0x48, 0x58, 0x78:
			check([]event{reply(b)}, 1, 0)
		default:
			check([]event{reply(b), ok}, 0, 1, 1, 0)
		}
		proposal := slices.Clone(sent)
		proposal[21] = byte(i)
		if i&^1 == 0x0e {
			checkRSTPReply(t, c, request(local, proposal, ok), append(want.buf, 1, 0))
		} else {
			reject(local, proposal)
		}
	}
	for _, damage := range []func([]byte){
		func(b []byte) { b[6] |= 1 },
		func(b []byte) { clear(b[6:12]) },
		func(b []byte) { b[16]++ },
		func(b []byte) { be.PutUint64(b[22:], local.root+1) },
		func(b []byte) { be.PutUint32(b[30:], local.cost-1) },
		func(b []byte) { be.PutUint64(b[34:], local.bridge^(1<<60)) },
		func(b []byte) { be.PutUint16(b[42:], 0xf000) },
		func(b []byte) { copy(b[44:46], b[46:48]) },
		func(b []byte) { be.PutUint16(b[48:], 255) },
		func(b []byte) { be.PutUint16(b[50:], 4*256) },
	} {
		b := slices.Clone(root)
		damage(b)
		check([]event{reply(b), ok}, 0, 1, 1, 0)
	}
	for _, sender := range []uint64{local.bridge - 1, local.bridge + 1} {
		b := slices.Clone(alternate)
		be.PutUint32(b[30:], local.cost)
		be.PutUint64(b[34:], sender)
		if sender < local.bridge {
			check([]event{reply(b)}, 0, 1)
		} else {
			check([]event{reply(b)}, 1, 0)
		}
	}
	reject(local, sent[:52])
	check([]event{reply(root[:52]), reply(root[:54]), ok}, 0, 1, 0, 1, 1, 0)
	long := make([]event, 257)
	var results []byte
	for i := range 255 {
		long[i] = reply(nil)
		results = append(results, 0, 1)
	}
	long[255] = ok
	check(long[:256], append(results, 1, 0)...)
	checkRSTPReply(t, c, request(local, sent, long...), []byte{2})
	req := request(local, sent, ok)
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkAgreementStep(t, c, state, local, offer, root, alternate)
	t.Log("RSTP receipt checked Root and Alternate replies, flag sweeps, role changes, stale epochs and 256 events")
}
