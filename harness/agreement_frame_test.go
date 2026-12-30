// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

func agreementFrameRequest(req []byte, mac [6]byte, obs observation, maxAge, hello, delay uint16) []byte {
	input := encoder{buf: slices.Clone(req)}
	input.buf[0] = 23
	input.buf = append(input.buf, mac[:]...)
	obs.appendTo(&input)
	input.short(maxAge)
	input.short(hello)
	input.short(delay)
	return input.buf
}

func releaseRequest(frameRequest []byte, hold byte) []byte {
	req := append(slices.Clone(frameRequest), hold)
	req[0] = 24
	return req
}

// Compare the full padded frame and the round left after two attempts.
// The switch vector in result comes from the independent sorted-path oracle.
func checkAgreementFrame(t *testing.T, c *Client, state Response, req, result []byte, rows []clockRow, target int, last []observation, mask []byte) {
	t.Helper()
	be := binary.BigEndian
	src := [6]byte{2, 10, 20, 30, 40, 50}
	port := rows[target]
	var o observation
	if target < len(last) {
		o = last[target]
	}
	ready := mask != nil && !slices.Contains(mask, 1)
	run := func(mac [6]byte, obs observation, maxAge, hello, delay uint16, frame []byte) []byte {
		t.Helper()
		input := agreementFrameRequest(req, mac, obs, maxAge, hello, delay)
		want := rstpHeader(state, true)
		want.flag(frame != nil)
		want.buf = append(want.buf, frame...)
		want.flag(false)
		want.buf = append(want.buf, result...)
		present := mask != nil && frame == nil
		want.flag(present)
		if present {
			want.flag(ready)
			want.buf = append(want.buf, mask...)
		}
		checkRSTPReply(t, c, input, want.buf)

		// Apply the transmit guard to the independently prepared frame.
		// Check every row after two attempts, including the winning root
		// when the reply goes out on an Alternate.
		for _, hold := range []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 255} {
			send := frame != nil && hold >= 1 && hold <= 10 &&
				port.values[0] != 0 && port.values[8] < uint32(hold)
			out := rstpHeader(state, true)
			out.flag(send)
			if send {
				out.buf = append(out.buf, frame...)
			}
			out.flag(false)
			out.buf = append(out.buf, result[:24+len(rows)]...)
			for i, row := range rows {
				if send && i == target {
					row.values[0] = uint32(hello)
					row.values[8]++
				}
				row.appendRow(&out)
			}
			out.flag(mask != nil && !send)
			if mask != nil && !send {
				out.flag(ready)
				out.buf = append(out.buf, mask...)
			}
			checkRSTPReply(t, c, releaseRequest(input, hold), out.buf)
		}
		return input
	}
	const maxAge, hello, delay = 22 * 256, 384, 16 * 256
	if !ready {
		run(src, o, maxAge, hello, delay, nil)
		return
	}

	var p [36]byte
	p[2], p[3], p[4] = 2, 2, 0x44
	if result[24+target] == 1 {
		p[4] = 0x48
	}
	if o.learn {
		p[4] |= 16
	}
	if o.forward {
		p[4] |= 32
	}
	if port.values[1] != 0 {
		p[4] |= 1
	}
	copy(p[5:17], result[:12])
	copy(p[17:25], req[1:9])
	be.PutUint16(p[25:], port.local)
	be.PutUint16(p[29:], maxAge)
	be.PutUint16(p[31:], hello)
	be.PutUint16(p[33:], delay)
	root := be.Uint16(result[22:24])
	if root != 0 {
		i := slices.IndexFunc(rows, func(x clockRow) bool { return x.local == root })
		m := rows[i].pdu
		seconds := uint32(m[27]) + 1
		if m[28] >= 128 {
			seconds++
		}
		if seconds*256 >= uint32(be.Uint16(m[29:])) {
			run(src, o, maxAge, hello, delay, nil)
			return
		}
		be.PutUint16(p[27:], uint16(seconds*256))
		copy(p[29:31], m[29:31])
		copy(p[33:35], m[33:35])
	}
	wire := append(rstFrame(p), make([]byte, 7)...)
	copy(wire[6:12], src[:])
	body := run(src, o, maxAge, hello, delay, wire)
	for _, invalid := range []uint16{255, 513} {
		run(src, o, maxAge, invalid, delay, nil)
	}
	if root == 0 {
		for _, times := range [][3]uint16{{1536, 256, 1024}, {10240, 512, 7680}} {
			for i, value := range times {
				be.PutUint16(wire[46+2*i:], value)
			}
			run(src, o, times[0], times[1], times[2], wire)
		}
		run(src, o, 1535, hello, delay, nil)
		run(src, o, 10241, hello, delay, nil)
		run(src, o, maxAge, hello, 12*256-1, nil)
		run(src, o, maxAge, hello, 7681, nil)
		for n := range len(body) {
			checkRSTPReply(t, c, body[:n], []byte{2})
		}
		checkRSTPReply(t, c, append(body, 0), []byte{2})
		limited := releaseRequest(body, 6)
		checkRSTPReply(t, c, limited[:len(body)], []byte{2})
		checkRSTPReply(t, c, append(limited, 0), []byte{2})
	}
	run([6]byte{}, o, maxAge, hello, delay, nil)
	run([6]byte{1, 0, 0, 0, 0, 1}, o, maxAge, hello, delay, nil)
	bad := o
	bad.local ^= 0x1000
	run(src, bad, maxAge, hello, delay, nil)
	bad = o
	bad.role ^= 2
	run(src, bad, maxAge, hello, delay, nil)
	bad = o
	bad.selected = false
	run(src, bad, maxAge, hello, delay, nil)
	bad = o
	bad.updating = true
	run(src, bad, maxAge, hello, delay, nil)
	bad = o
	bad.learn, bad.forward = o.role == 3, o.role == 1
	run(src, bad, maxAge, hello, delay, nil)
}
