// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"testing"
)

// Compare a sorted set of network-order keys with the streaming Rattler scan.
func rootKey(bridge uint64, ports []advertisement) []byte {
	if len(ports) > 255 {
		return nil
	}
	be := binary.BigEndian
	own := make([]byte, 24)
	be.PutUint64(own[:8], bridge)
	be.PutUint64(own[12:20], bridge)
	keys := [][]byte{own}
	var prev uint16
	for _, a := range ports {
		p := a.pdu
		number := a.local & 0xfff
		if number <= prev || a.cost == 0 || p[4]&0x8c != 0x0c ||
			be.Uint16(p[25:27])&0xfff == 0 || be.Uint16(p[27:29]) >= be.Uint16(p[29:31]) ||
			!bytes.Equal(p[:4], []byte{0, 0, 2, 2}) || p[35] != 0 {
			return nil
		}
		prev = number
		if bytes.Equal(p[19:25], own[2:8]) {
			continue
		}
		_, path := a.keys()
		if path == nil {
			return nil
		}
		keys = append(keys, path)
	}
	slices.SortFunc(keys, bytes.Compare)
	return keys[0]
}

func rootRequest(bridge uint64, ports []advertisement) []byte {
	var req encoder
	req.octet(10)
	req.wide(bridge)
	req.short(uint16(len(ports)))
	for _, a := range ports {
		a.appendTo(&req)
	}
	return req.buf
}

func checkRoots(t *testing.T, c *Client, state Response, packet [36]byte) {
	t.Helper()
	const bridge = uint64(0x9000020000000009)
	be := binary.BigEndian
	check := func(ports ...advertisement) {
		t.Helper()
		key := rootKey(bridge, ports)
		want := rstpHeader(state, key != nil)
		checkRSTPReply(t, c, rootRequest(bridge, ports), append(want.buf, key...))
	}
	check()
	a := advertisement{packet, 0xf001, 65537}
	b := advertisement{packet, 0x8002, 65537}
	check(a)
	check(a, b) // Lower receiving priority wins despite higher port number.
	check(b, a)
	check(a, a)
	d := b
	d.local = 0x8001
	check(a, d) // Same port number, different priority.
	d = b
	d.cost++
	check(a, d)
	d = b
	be.PutUint64(d.pdu[5:13], bridge)
	check(d)
	be.PutUint64(d.pdu[5:13], bridge+1)
	check(d)
	d = b
	be.PutUint64(d.pdu[17:25], bridge)
	check(d)
	be.PutUint64(d.pdu[17:25], bridge^(1<<60))
	be.PutUint64(d.pdu[5:13], 1)
	d.cost = 0xffffffff // Reflected information is excluded before addition.
	check(d)
	check(a, d)

	d = b
	be.PutUint32(d.pdu[13:17], 0xffffffff-d.cost)
	check(d)
	d.cost++
	check(a, d) // The late overflow invalidates the whole snapshot.
	d = b
	d.cost = 0
	check(a, d)
	d = b
	d.local = 0x8000
	check(d)
	d = b
	d.pdu[2] = 0
	check(a, d)
	d = b
	be.PutUint16(d.pdu[25:27], 0x8000)
	check(a, d)
	d = b
	copy(d.pdu[29:31], d.pdu[27:29])
	check(a, d)
	d = b
	d.pdu[35] = 1
	check(a, d)
	for _, f := range []byte{0, 0x04, 0x08, 0x0c, 0x8c} {
		d = b
		d.pdu[4] = f
		check(a, d)
	}

	ports := make([]advertisement, 256)
	for i := range ports {
		ports[i] = advertisement{packet, 0x8001 + uint16(i), uint32(256 - i)}
	}
	check(ports[:255]...)
	check(ports...)
	req := rootRequest(bridge, []advertisement{a, b})
	for n := range len(req) {
		checkRSTPReply(t, c, req[:n], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})

	rng := rand.New(rand.NewPCG(17, 21))
	for range 512 {
		rows := ports[:rng.IntN(33)]
		for i := range rows {
			x := advertisement{packet, uint16(rng.IntN(16)<<12 | (i + 1)), (rng.Uint32() >> 1) + 1}
			be.PutUint64(x.pdu[5:13], bridge-3+uint64(rng.IntN(7)))
			be.PutUint32(x.pdu[13:17], rng.Uint32()>>1)
			be.PutUint64(x.pdu[17:25], rng.Uint64())
			if rng.IntN(4) == 0 {
				be.PutUint64(x.pdu[17:25], bridge)
			}
			rows[i] = x
		}
		check(rows...)
	}
	t.Log("RSTP root selection checked self, reflection, rejection, 255 ports and 512 generated snapshots")
}
