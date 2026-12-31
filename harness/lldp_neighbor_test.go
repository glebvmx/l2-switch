// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

// The first two bytes are the receiving port. The two MAC identifiers
// follow in chassis, port order. TTL is deliberately outside the key.
type neighborKey [14]byte

type neighbor struct {
	key neighborKey
	ttl uint16
}

func (n neighbor) payload() []byte {
	p := append([]byte{2, 7, 4}, n.key[2:8]...)
	p = append(p, 4, 7, 3)
	p = append(p, n.key[8:]...)
	p = append(p, 6, 2)
	p = binary.BigEndian.AppendUint16(p, n.ttl)
	return append(p, 0, 0)
}

// Track expiry instants in a wider clock. Keep a separate wire order.
func neighborOracle(rows []byte, dt uint32, fresh *neighbor) ([]byte, bool) {
	now := uint64(dt)
	deadlines := make(map[neighborKey]uint64)
	var order []neighborKey
	for len(rows) > 0 {
		key := neighborKey(rows[:14])
		expires := binary.BigEndian.Uint16(rows[14:])
		if binary.BigEndian.Uint16(key[:]) == 0 || deadlines[key] != 0 || expires == 0 {
			return nil, false
		}
		deadlines[key] = uint64(expires)
		if deadlines[key] > now && (fresh == nil || fresh.key != key) {
			order = append(order, key)
		}
		rows = rows[16:]
	}
	if fresh != nil && binary.BigEndian.Uint16(fresh.key[:]) == 0 {
		return nil, false
	}
	if fresh != nil && fresh.ttl > 0 && len(order) < 256 {
		deadlines[fresh.key] = now + uint64(fresh.ttl)
		order = append(order, fresh.key)
	}
	var out []byte
	for _, key := range order {
		out = append(out, key[:]...)
		out = binary.BigEndian.AppendUint16(out, uint16(deadlines[key]-now))
	}
	return out, true
}

func checkNeighbors(t *testing.T, c *Client, state Response) {
	t.Helper()
	request := func(rows []byte, dt uint32, fresh *neighbor) []byte {
		e := encoder{buf: []byte{60}}
		e.word(dt)
		e.short(uint16(len(rows) / 16))
		e.buf = append(e.buf, rows...)
		e.flag(fresh != nil)
		if fresh != nil {
			p := fresh.payload()
			e.buf = append(e.buf, fresh.key[:2]...)
			e.short(uint16(len(p)))
			e.buf = append(e.buf, p...)
		}
		return e.buf
	}
	check := func(rows []byte, dt uint32, fresh *neighbor, count int) []byte {
		t.Helper()
		next, ok := neighborOracle(rows, dt, fresh)
		if ok != (count >= 0) || ok && len(next) != count*16 {
			t.Fatalf("neighbor oracle accepted=%t rows=%d, want %d", ok, len(next)/16, count)
		}
		want := rstpHeader(state, ok)
		if ok {
			want.short(uint16(count))
			want.buf = append(want.buf, next...)
		}
		got := checkRSTPReply(t, c, request(rows, dt, fresh), want.buf)
		return got[len(got)-len(next):]
	}

	a := neighbor{neighborKey{0, 7, 2, 0, 0, 0, 0, 1, 2, 0, 0, 0, 0, 9}, 5}
	b := a
	b.key[1], b.ttl = 9, 20
	one := check(nil, 0, &a, 1)
	rows := check(one, 1, &b, 2)
	rows = check(rows, 3, nil, 2) // One second remains for a.
	a.ttl = 7
	rows = check(rows, 1, &a, 2) // Fresh at expiry, no loss of the new TTL.
	a.ttl = 2
	rows = check(rows, 1, &a, 2) // Shorter refresh.
	rows = check(rows, 2, nil, 1)
	rows = check(rows, 0, &a, 2)
	a.ttl = 0
	rows = check(rows, 1, &a, 1)
	rows = check(rows, 0, &a, 1)
	check(rows, ^uint32(0), nil, 0)

	a.ttl = 65535
	for bit := range 112 {
		other := a
		other.key[bit/8] ^= 1 << (bit % 8)
		pair := check(one, 0, &other, 2)
		other.ttl = 0
		check(pair, 0, &other, 1)
	}
	for _, dt := range []uint32{0, 1, 4, 5, 6, 65534, 65535, 65536, ^uint32(0)} {
		live := check(one, dt, &a, 1)
		check(live, 65534, nil, 1)
		check(live, 65535, nil, 0)
	}

	full := make([]byte, 256*16)
	for i := range 256 {
		row := full[i*16:]
		copy(row, one)
		row[13] = byte(i)
	}
	check(full, 1, &b, 256) // No eviction, but all clocks advance.
	check(full, 1, &a, 256) // Refresh despite saturation.
	full[15] = 1
	check(full, 1, &b, 256) // One row expires before insertion.

	// Even invalid rows which would have expired must reject the snapshot.
	bad := append([]byte{}, one...)
	bad[1] = 0
	check(bad, 5, nil, -1)
	bad[1], bad[15] = 7, 0
	check(bad, 5, nil, -1)
	bad[15] = 9
	check(append(bad, one...), 5, nil, -1)
	b.key[1] = 0
	check(one, 1, &b, -1)
	req := request(one, 1, &a)
	req[len(req)-1] = 1
	checkRSTPReply(t, c, req, rstpHeader(state, false).buf)
	for _, malformed := range [][]byte{req[:len(req)-1], append(req, 0), request(append(full, one...), 0, nil)} {
		checkRSTPReply(t, c, malformed, []byte{2})
	}
	t.Log("LLDP neighbors checked expiry, refresh, withdrawal, 112 key bits, capacity and invalid snapshots")
}
