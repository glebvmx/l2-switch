// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"testing"
)

func checkLACPSelection(t *testing.T, c *Client, state Response, entry []byte) {
	t.Helper()
	// Start with the Unselected response to a changed sender. The controller
	// supplies the detached state and an inventory after the old claim is gone.
	actor, partner := [15]byte(entry[2:17]), [15]byte(entry[17:32])
	type row struct {
		id      uint16
		system  uint64
		key     uint16
		enabled bool
		kind    byte
		peer    uint64
		peerKey uint16
	}
	free := row{system: binary.BigEndian.Uint64(actor[:]), key: binary.BigEndian.Uint16(actor[8:]), enabled: true}
	group := free
	group.kind, group.peer, group.peerKey = 2, binary.BigEndian.Uint64(partner[:]), binary.BigEndian.Uint16(partner[8:])
	request := func(flags int, rows []row) []byte {
		e := encoder{buf: []byte{52}}
		e.buf = append(e.buf, actor[:]...)
		e.buf = append(e.buf, partner[:]...)
		for i := range 4 {
			e.flag(flags&(1<<i) != 0)
		}
		e.short(uint16(len(rows)))
		for _, r := range rows {
			e.short(r.id)
			e.wide(r.system)
			e.short(r.key)
			e.flag(r.enabled)
			e.octet(r.kind)
			if r.kind == 2 {
				e.wide(r.peer)
				e.short(r.peerKey)
			}
		}
		return e.buf
	}
	check := func(req []byte, valid bool, id uint16) []byte {
		want := rstpHeader(state, valid)
		if valid {
			want.short(id)
			if id == 0 {
				want.buf = append(want.buf, 0, 0)
			} else {
				want.buf = append(want.buf, 2, 1)
			}
		}
		return checkRSTPReply(t, c, req, want.buf)
	}
	free.id, group.id = 7, 23
	chosen := check(request(1, []row{free, group}), true, 7) // solitary at the peer
	checkLACPMux(t, c, state, [4]byte(chosen[len(chosen)-4:]))
	check(request(1, nil), true, 0)
	// Each class has a fixed expected role. Only 0 is usable free space,
	// 1 is an existing group and 2 is that same group during teardown.
	kinds := [...]row{free, group, group, free, free, free, free, group, group, group, group, group}
	kinds[2].enabled, kinds[3].enabled = false, false
	kinds[4].kind = 1
	kinds[5].system ^= 1 << 48
	kinds[6].key ^= 1
	kinds[7].system ^= 1
	kinds[8].key ^= 1
	kinds[9].peer ^= 1 << 48
	kinds[10].peer ^= 1
	kinds[11].peerKey ^= 1
	count := 0
	for mask := range 4 {
		actor[14], partner[14] = 0xfb|byte(mask&1)<<2, 0xfb|byte(mask&2)<<1
		for code := range len(kinds) * len(kinds) * len(kinds) {
			var rows [3]row
			var vacant, occupied uint16
			valid := true
			n := code
			for i, id := range []uint16{1, 33, 65535} {
				kind := n % len(kinds)
				n /= len(kinds)
				rows[i] = kinds[kind]
				rows[i].id = id
				switch {
				case kind == 0 && vacant == 0:
					vacant = id
				case kind == 1 && mask == 3:
					valid = valid && occupied == 0
					occupied = id
				case kind == 2 && mask == 3:
					valid = false
				}
			}
			want := occupied
			if want == 0 {
				want = vacant
			}
			for flags := range 16 {
				check(request(flags, rows[:]), valid && flags == 1, want)
				count++
			}
		}
	}
	rows := make([]row, 256)
	for i := range rows {
		rows[i] = free
		rows[i].id = uint16(i + 1)
	}
	check(request(1, rows[:255]), true, 1)
	check(request(1, rows), false, 0)
	rows[0].id = 0
	check(request(1, rows[:2]), false, 0) // strictly increasing but starts at zero
	for _, id := range []uint16{0, 1, group.id} {
		rows[0].id = id
		check(request(1, []row{group, rows[0]}), false, 0)
	}
	req := request(1, []row{group})
	copy(partner[:8], actor[:8])
	check(request(1, []row{free}), false, 0)
	for _, index := range []int{31, 32, 33, 34, 49, 50} {
		saved := req[index]
		req[index] = 3
		checkRSTPReply(t, c, req, []byte{2})
		req[index] = saved
	}
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Logf("LACP selection checked %d inventories and port states, nine boundary cases and eight malformed requests", count)
}
