// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"bytes"
	"slices"
	"testing"

	h "github.com/glebvmx/rattler-switch/harness"
)

func TestUDPOptionsAudit(t *testing.T) {
	cfg := h.Config{Capacity: 32, TTL: 10, Ports: []h.Port{
		access(1, 1), access(2, 1), access(3, 1), access(4, 1),
	}}
	cfg.Ports[0].Ingress = ipPolicy()
	cfg.Ports[2].Egress = ipPolicy()
	c := start(t)
	var model oracle
	for _, e := range []event{apply(0, cfg), update(1, 1, forwarding(cfg))} {
		if _, err := model.check(c, e); err != nil {
			t.Fatal(err)
		}
	}

	// Identical tail at IP offset 28. For the options case, the aligned
	// OCS covers the surplus length and NOP/EOL: 4 + 0xfefb + 0x0100 = 0xffff.
	udp := func(total, length, ipChecksum, udpChecksum uint16) []byte {
		b := append(ipv4(17, 53), 0xfe, 0xfb, 1, 0)
		be.PutUint16(b[2:], total)
		be.PutUint16(b[10:], ipChecksum)
		be.PutUint16(b[24:], length)
		be.PutUint16(b[26:], udpChecksum)
		return append(b, make([]byte, 46-len(b))...)
	}
	v6 := make([]byte, 46)
	v6[0], v6[6], v6[7] = 0x60, 59, 64 // no next header
	v6[8], v6[23], v6[24], v6[39] = 0xfd, 1, 0xfd, 2
	var count byte
	for _, tc := range []struct {
		name   string
		typ    uint16
		body   []byte
		permit bool
	}{
		{"Ethernet padding", 0x800, udp(28, 8, 0xaeca, 0x2fa2), true},
		{"UDP options", 0x800, udp(32, 8, 0xaec6, 0x2fa2), false},
		{"UDP data", 0x800, udp(32, 12, 0xaec6, 0x2f9e), true},
		{"short UDP header", 0x800, udp(28, 7, 0xaeca, 0), false},
		{"UDP reaches padding", 0x800, udp(28, 9, 0xaeca, 0), false},
		{"IPv6 outside IPv4 ACL", 0x86dd, v6, false},
	} {
		for _, in := range []uint16{1, 2} {
			count++
			src := host(count)
			b := frame(src, broadcast, nil, tc.typ, tc.body)
			out, err := model.check(c, rx(in, b))
			if err != nil {
				t.Fatalf("step %d %s on %d: %v", count, tc.name, in, err)
			}
			// Pin expected ports independently of the Go classifier.
			want := []uint16{3 - in, 3, 4}
			if !tc.permit {
				want = nil
				if in == 2 {
					want = []uint16{1, 4}
				}
			}
			var got []uint16
			for _, o := range out {
				if !bytes.Equal(o.Bytes, b) {
					t.Fatalf("step %d %s rewritten on %d", count, tc.name, o.Port)
				}
				got = append(got, o.Port)
			}
			_, learned := model.db[key{1, src}]
			if !slices.Equal(got, want) || learned != (in == 2 || tc.permit) {
				t.Fatalf("step %d %s on %d: ports %v want %v, learned %v", count, tc.name, in, got, want, learned)
			}
		}
	}
	t.Logf("Strict IPv4 ACL checked %d ingress and egress cases including UDP options and Ethernet padding", count)
}
