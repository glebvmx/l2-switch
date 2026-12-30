// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"testing"
)

func TestBenchmarkKeys(t *testing.T) {
	// The maximum table has 65534 entries and uses ID 65535 for a miss.
	for _, step := range []int{1, 257} {
		slots := make(map[uint64]bool)
		for id := 1; id <= 65535; id++ {
			b := packet(64, id, 65536-id, step)
			src := binary.BigEndian.Uint64(b[4:12]) & 0xffffffffffff
			dst := binary.BigEndian.Uint64(b[:8]) >> 16
			if src != 0x020000000000+uint64(id*step) || dst != 0x020000000000+uint64((65536-id)*step) {
				t.Fatalf("step %d id %d produced %x -> %x", step, id, src, dst)
			}
			slots[(src+20)%257] = true
		}
		if len(slots) != 257/step {
			t.Fatalf("step %d populated %d buckets", step, len(slots))
		}
	}
}
