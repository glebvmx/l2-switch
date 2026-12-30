// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"testing"
)

// Exercise the linked codec while the bridge holds an active configuration
// and a learned MAC. The guest client does not expose this test-only opcode.
func checkRSTP(t *testing.T, c *Client, state Response) {
	t.Helper()
	order := binary.BigEndian
	check := func(p []byte, accept bool) {
		t.Helper()
		var request, want encoder
		request.word(uint32(3 + len(p)))
		request.octet(8)
		request.short(uint16(len(p)))
		request.buf = append(request.buf, p...)
		want.flag(accept)
		want.wide(state.Generation)
		want.wide(state.Sequence)
		want.wide(state.Now)
		want.short(0)
		if accept {
			want.wide(uint64(p[4]))
			want.wide(order.Uint64(p[5:13]))
			want.wide(uint64(order.Uint32(p[13:17])))
			want.wide(order.Uint64(p[17:25]))
			for off := 25; off < 35; off += 2 {
				want.wide(uint64(order.Uint16(p[off : off+2])))
			}
			want.buf = append(want.buf, p...)
		}
		if n, err := c.input.Write(request.buf); err != nil || n != len(request.buf) {
			t.Fatalf("RSTP write %d bytes, %v", n, err)
		}
		var size uint32
		if err := binary.Read(c.output, order, &size); err != nil || int(size) != len(want.buf) {
			t.Fatalf("RSTP %x reply size %d, want %d (%v)", p, size, len(want.buf), err)
		}
		got := make([]byte, size)
		if _, err := io.ReadFull(c.output, got); err != nil || !bytes.Equal(got, want.buf) {
			t.Fatalf("RSTP %x reply %x, want %x (%v)", p, got, want.buf, err)
		}
	}

	packet := []byte{
		0, 0, 2, 2, 0x3d, 0x80, 0, 2, 0, 0, 0, 0, 1, 0, 0, 0x4e, 0x20,
		0x90, 0, 2, 0, 0, 0, 0, 2, 0x81, 0, 1, 0, 20, 0, 2, 0, 15, 0, 0,
	}
	check(packet, true)
	for n := range len(packet) {
		check(packet[:n], false)
	}
	check(append(bytes.Clone(packet), 0), false)
	check(append(bytes.Clone(packet), make([]byte, maxFrame-len(packet))...), false)
	for _, off := range []int{0, 1, 2, 3, 4, 35} {
		p := bytes.Clone(packet)
		for n := range 256 {
			p[off] = byte(n)
			valid := p[off] == packet[off]
			if off == 4 {
				valid = n < 128
			}
			check(p, valid)
		}
	}
	rng := rand.New(rand.NewPCG(2, 36))
	for n := range 1024 {
		p := bytes.Clone(packet)
		for i := 4; i < 35; i++ {
			switch n {
			case 0, 1:
				p[i] = byte(255 * n)
			default:
				p[i] = byte(rng.Uint32())
			}
		}
		p[4] &= 0x7f
		check(p, true)
	}
	t.Log("RSTP checked all truncations, six byte sweeps and 1024 field vectors")
}
