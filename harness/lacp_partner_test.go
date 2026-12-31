// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPPartner(t *testing.T, c *Client, state Response) {
	t.Helper()
	// Local operational information, then the received payload. Give the
	// sender a separate identity so it cannot stand in for its view of us.
	var req [1 + 15 + 2 + 110]byte
	req[0], req[17] = 42, 110
	local, p := req[1:16], req[18:]
	p[0], p[1] = 1, 1
	p[2], p[3], p[22], p[23], p[42], p[43] = 1, 20, 2, 20, 3, 16
	for i := range 14 {
		local[i] = byte(0x81 + 7*i)
		p[4+i] = ^local[i]
	}
	echo := p[24:39]
	check := func(match, live, sync bool) {
		t.Helper()
		want := rstpHeader(state, true)
		want.flag(match)
		want.flag(live)
		want.flag(sync)
		checkRSTPReply(t, c, req[:], want.buf)
	}

	// Vary five identity mismatches and seven independent state bits.
	cases := 0
	for mask := range 32 {
		copy(echo, local)
		for i, off := range []int{0, 2, 8, 10, 12} {
			if mask&(1<<i) != 0 {
				echo[off] ^= 0x80
			}
		}
		for flags := range 128 {
			ours, oursAgg := flags&1 != 0, flags&2 != 0
			peer, peerAgg, peerSync := flags&4 != 0, flags&8 != 0, flags&16 != 0
			seen, seenAgg := flags&32 != 0, flags&64 != 0
			local[14] = byte(flags&1 | (flags&2)<<1)
			p[18] = byte((flags&4)>>2 | (flags&24)>>1)
			echo[14] = byte((flags&32)>>5 | (flags&64)>>4)
			match := mask == 0 && oursAgg == seenAgg
			live := peer || (ours && seen)
			check(match, live, peerSync && live && (!peerAgg || match))
			cases++
		}
	}
	// A synchronized, active, aggregatable peer needs an exact echo.
	local[14], p[18] = 4, 13
	copy(echo, local)
	for i := range 112 {
		echo[i/8] ^= 1 << (i % 8)
		check(false, true, false)
		echo[i/8] ^= 1 << (i % 8)
	}
	// Local and reported Synchronization cannot substitute for the
	// sender's bit. Shift the reported flags so the two bits masked
	// out locally (0 and 2) survive at positions 1 and 3 in the echo.
	variations := make(map[[3]byte]bool)
	for value := range 256 {
		local[14] = 4 | byte(value)&^5
		echo[14] = 4 | byte(value<<1)&^5
		p[18] = 5 | byte(value)&^13
		for _, sync := range []bool{false, true} {
			if sync {
				p[18] |= 8
			}
			check(true, true, sync)
			variations[[3]byte{local[14], p[18], echo[14]}] = true
		}
	}
	if len(variations) != 512 {
		t.Fatalf("got %d distinct flag combinations, want 512", len(variations))
	}

	checkRSTPReply(t, c, req[:15], []byte{2})
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req[:], 0), []byte{2})
	p[1] = 2
	checkRSTPReply(t, c, req[:], rstpHeader(state, false).buf)
	t.Logf("LACP partner checked %d combinations, 112 identity bits, %d flag variations and four invalid requests", cases, len(variations))
}
