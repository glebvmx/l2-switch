// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"testing"
)

const (
	ignored = iota
	recorded
	repeated
)

func rstFrame(p [36]byte) []byte {
	return append([]byte{1, 128, 194, 0, 0, 0, 2, 3, 4, 5, 6, 7, 0, 39, 66, 66, 3}, p[:]...)
}

func (x clockRow) after(seconds uint32, frame []byte, action byte) clockRow {
	for i, n := range x.values {
		d := int64(seconds)
		if i != 8 {
			d <<= 8
		}
		x.values[i] = uint32(max(0, int64(n)-d))
	}
	x.stored = x.values[3] > 0
	if action != ignored {
		x.stored = true
		copy(x.pdu[:], frame[17:53])
		x.values[3] = lifetime(x.rolePort)
	}
	return x
}

func checkReception(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	be := binary.BigEndian
	wire := rstFrame
	request := func(x clockRow, seconds uint32, frame []byte) []byte {
		var e encoder
		e.octet(18)
		e.word(seconds)
		x.appendRow(&e)
		e.short(uint16(len(frame)))
		return append(e.buf, frame...)
	}
	check := func(x clockRow, seconds uint32, frame []byte, action byte) clockRow {
		t.Helper()
		req := request(x, seconds, frame)
		x = x.after(seconds, frame, action)
		want := rstpHeader(state, true)
		want.octet(action)
		x.appendRow(&want)
		got := checkRSTPReply(t, c, req, want.buf)
		// Feed the driver's actual stored bytes and timers into the next request.
		end := len(got) - 36
		if x.stored {
			copy(x.pdu[:], got[end-36:end])
		}
		for i := range x.values {
			x.values[i] = be.Uint32(got[end+4*i:])
		}
		return x
	}
	empty := clockRow{rolePort{advertisement{packet, 0x8001, 1}, true, false},
		[9]uint32{512, 1, 255, 0, 257, 511, 512, 0xffffffff, 3}}
	frame := wire(packet)
	old := check(empty, 0, frame, recorded)
	check(old, 1, append(bytes.Clone(frame), 7, 6, 5, 4, 3, 2, 1), repeated)
	disabled := empty
	disabled.enabled, disabled.cost = false, 0
	check(disabled, 1, frame, ignored)
	for n := range len(frame) {
		check(old, 1, frame[:n], ignored)
	}
	check(old, 0xffffffff, nil, ignored)
	for _, pos := range []int{0, 13, 16, 19, 52} {
		bad := bytes.Clone(frame)
		bad[pos] ^= 1
		check(old, 1, bad, ignored)
	}
	src := bytes.Clone(frame)
	clear(src[6:12])
	check(old, 1, src, ignored)
	for n := range 256 {
		src[6] = byte(n)
		action := byte(ignored)
		if n != 0 && n&1 == 0 {
			action = repeated
		}
		check(old, 1, src, action)
		p := packet
		p[4] = byte(n)
		action = ignored
		if n&0x8c == 12 {
			action = repeated
		}
		check(old, 1, wire(p), action)
	}
	src[6], src[11] = 0, 1
	check(old, 1, src, repeated)
	for _, off := range []int{27, 29, 31, 33} {
		p := packet
		p[off+1]++
		check(old, 1, wire(p), recorded)
	}
	p := packet
	be.PutUint16(p[25:], 0x8000)
	check(old, 1, wire(p), ignored)
	p = packet
	be.PutUint16(p[27:], 19*256+127)
	check(old, 1, wire(p), recorded)
	p[28]++
	check(old, 1, wire(p), ignored)

	// A worse root from the same transmitting port still supersedes old
	// information, even across a bridge and port priority change.
	p = packet
	p[5], p[17], p[25] = 0xff, 0xa0, 0x91
	check(old, 1, wire(p), recorded)
	p[26]++
	check(old, 1, wire(p), ignored)
	p[26]--
	p[24]++
	for _, left := range []uint32{0, 256, 257} {
		x := old
		x.values[3] = left
		if left == 257 {
			check(x, 1, wire(p), ignored)
		} else {
			check(x, 1, wire(p), recorded)
		}
	}
	p[5] = 1
	check(old, 1, wire(p), recorded)

	// Flag-only changes must reach a following synchronization check.
	for _, offer := range []bool{true, false} {
		p = packet
		if offer {
			p[4] |= 2
		}
		old = check(old, 1, wire(p), repeated)
		obs := []observation{{local: old.local, role: 1, selected: true}}
		req := syncRequest(0x9000020000000009, []rolePort{old.rolePort}, old.local, obs)
		want := rstpHeader(state, offer)
		if offer {
			want.buf = append(want.buf, 1, 0)
		}
		checkRSTPReply(t, c, req, want.buf)
	}

	// Compare network-order keys directly over a reproducible event stream.
	rng := rand.New(rand.NewPCG(18, 256))
	x := old
	for i := range 1024 {
		p = x.pdu
		p[4] = byte(rng.Uint32())&0x7f | 12
		if i%4 != 0 {
			for j := 5; j < 27; j++ {
				p[j] = byte(rng.Uint32())
			}
			p[26] |= 1
			if i%4 == 1 {
				copy(p[19:25], x.pdu[19:25])
				p[25] = p[25]&0xf0 | x.pdu[25]&15
				p[26] = x.pdu[26]
			}
		}
		seconds := rng.Uint32N(8)
		origin := bytes.Equal(p[19:25], x.pdu[19:25]) && (be.Uint16(p[25:])^be.Uint16(x.pdu[25:]))&4095 == 0
		action := byte(ignored)
		switch {
		case x.values[3] <= seconds*256:
			action = recorded
		case bytes.Equal(p[5:35], x.pdu[5:35]):
			action = repeated
		case origin || bytes.Compare(p[5:27], x.pdu[5:27]) < 0:
			action = recorded
		}
		x = check(x, seconds, wire(p), action)
	}

	// Reject invalid starting rows even if all clocks would expire.
	for i := range 7 {
		x := old
		switch i {
		case 0:
			x.local = 0x8000
		case 1:
			x.cost = 0
		case 2:
			x.enabled = false
		case 3:
			x.stored = false
		case 4:
			x.values[3]++
		case 5:
			x.pdu[4] = 8
		case 6:
			x.pdu[35] = 1
		}
		checkRSTPReply(t, c, request(x, 0xffffffff, frame), rstpHeader(state, false).buf)
	}
	req := request(old, 1, frame)
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	checkRSTPReply(t, c, request(old, 1, make([]byte, 4097)), []byte{2})
	t.Log("RSTP reception checked source and flag sweeps, expiry, Proposal and 1024 chained events")
}
