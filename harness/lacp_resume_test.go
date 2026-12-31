// SPDX-License-Identifier: Apache-2.0

package harness

import "testing"

func checkLACPResume(t *testing.T, c *Client, state Response) {
	t.Helper()
	var packet [110]byte
	packet[0], packet[1] = 1, 1
	packet[2], packet[3], packet[22], packet[23], packet[42], packet[43] = 1, 20, 2, 20, 3, 16
	packet[18] = 13 // active synchronized sender
	var live, down [33]byte
	var admin [17]byte
	for i := range 14 {
		live[i], live[15+i], admin[1+i], packet[4+i] = byte(i+1), byte(i+33), byte(i+65), byte(i+97)
	}
	live[29], live[30] = 9, 1
	timeout := func(flags byte) byte {
		if flags&2 != 0 {
			return 3
		}
		return 90
	}
	request := func(elapsed byte, p []byte) []byte {
		e := encoder{buf: append([]byte{49}, down[:]...)}
		e.buf = append(e.buf, admin[:]...)
		e.buf = append(e.buf, 0, 1, elapsed)
		e.short(uint16(len(p)))
		return append(e.buf, p...)
	}
	count := 0
	for config := range 16 {
		admin[0], admin[16] = byte(config&7), byte(config>>3)
		local := admin[0]
		if admin[16] == 0 {
			local &= 2
		}
		for actor := range 64 {
			if byte(actor)&4 != local&4 {
				continue
			}
			live[14] = byte(actor)
			live[31], live[32] = timeout(live[14]), timeout(live[14])
			admin[15] = byte(actor * 17)
			defaults := live
			defaults[14] = live[14]&0x38 | local | 64
			copy(defaults[15:30], admin[1:16])
			defaults[29] |= 8
			defaults[31], defaults[32] = timeout(local), 0
			for begin := range 2 {
				// Capture the actual PortDisabled body. Start each alternative
				// trace at that same edge, irrespective of the retained timer.
				req := append([]byte{48}, live[:]...)
				req = append(req, admin[:]...)
				req = append(req, byte(begin), 0)
				expected := live
				if begin != 0 {
					expected = defaults
				}
				expected[29] &^= 8
				header := rstpHeader(state, true)
				prefix := append(header.buf, 1, byte(begin))
				got := checkRSTPReply(t, c, req, append(prefix, expected[:]...))
				down = [33]byte(got[len(prefix):])
				copy(packet[24:39], down[:15])
				for elapsed := range 4 {
					for _, p := range [][]byte{nil, packet[:109], packet[:]} {
						want := down
						switch {
						case len(p) == 110:
							want[14] &^= 0xc0
							copy(want[15:30], packet[4:19])
							want[32] = want[31]
						case elapsed == 3:
							want = defaults
						default:
							want[14] |= 128
							want[29] |= 2
							want[32] = 3 - byte(elapsed)
						}
						checkRSTPReply(t, c, request(byte(elapsed), p), append(header.buf, want[:]...))
						count++
					}
				}
			}
		}
	}
	for _, p := range [][]byte{nil, packet[:]} {
		for _, change := range [][2]byte{
			{30, 8}, {31, 1}, {32, 1}, {34, 4}, {50, 1}, {51, 1}, {52, 1}, {53, 4},
		} {
			bad := request(0, p)
			bad[change[0]] ^= change[1]
			checkRSTPReply(t, c, bad, rstpHeader(state, false).buf)
		}
	}
	req := request(3, packet[:])
	checkRSTPReply(t, c, req[:len(req)-1], []byte{2})
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	req[52] = 2
	checkRSTPReply(t, c, req, []byte{2})
	t.Logf("LACP PortDisabled recovery checked %d transitions, 16 rejections and three malformed requests", count)
}
