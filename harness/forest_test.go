// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"math"
	"slices"
	"testing"
)

type wire struct{ a, b uint64 }

// Independent depth-first search. Skip only the exact incoming wire so a
// second link to the parent still reaches an already visited bridge.
func acyclic(ws []wire) bool {
	type arc struct {
		to    uint64
		index int
	}
	adj := map[uint64][]arc{}
	for i, w := range ws {
		adj[w.a] = append(adj[w.a], arc{w.b, i})
		adj[w.b] = append(adj[w.b], arc{w.a, i})
	}
	seen := map[uint64]bool{}
	var visit func(uint64, int) bool
	visit = func(node uint64, incoming int) bool {
		seen[node] = true
		for _, a := range adj[node] {
			if a.index != incoming && (seen[a.to] || !visit(a.to, a.index)) {
				return false
			}
		}
		return true
	}
	for node := range adj {
		if !seen[node] && !visit(node, -1) {
			return false
		}
	}
	return true
}

func checkForest(t *testing.T, c *Client, state Response) {
	t.Helper()
	request := func(vid uint16, ws []wire) []byte {
		var e encoder
		e.octet(35)
		e.short(vid)
		e.short(uint16(len(ws)))
		for _, w := range ws {
			e.wide(w.a)
			e.wide(w.b)
		}
		return e.buf
	}
	check := func(vid uint16, ws []wire, want bool) {
		t.Helper()
		checkRSTPReply(t, c, request(vid, ws), rstpHeader(state, want).buf)
	}
	// Every simple graph on five bridges and every multiplicity 0..2
	// for each pair on four bridges. Include disjoint and isolated components.
	labels := []uint64{0, 1, 1<<48 + 1, 1<<63 + 1, math.MaxUint64}
	for _, family := range []struct{ nodes, base, count int }{{5, 2, 1024}, {4, 3, 729}} {
		for mask := range family.count {
			n := mask
			var ws []wire
			for i, a := range labels[:family.nodes] {
				for _, b := range labels[:i] {
					for range n % family.base {
						ws = append(ws, wire{a, b})
					}
					n /= family.base
				}
			}
			want := acyclic(ws)
			check(10, ws, want)
			slices.Reverse(ws)
			for i := 0; i < len(ws); i += 2 {
				ws[i].a, ws[i].b = ws[i].b, ws[i].a
			}
			check(10, ws, want)
		}
	}
	for _, vid := range []uint16{0, 4095, 65535} {
		check(vid, nil, false)
	}
	check(1, []wire{{7, 7}}, false)
	check(4094, []wire{{1, 2}, {3, 4}, {2, 3}}, true)
	// Exercise the full stream limit and close the chain at its last wire.
	chain := make([]wire, maxList)
	for i := range chain {
		chain[i] = wire{uint64(i), uint64(i + 1)}
	}
	check(1, chain, true)
	chain[len(chain)-1].b = 0
	check(1, chain, false)
	checkRSTPReply(t, c, request(10, append(chain, wire{})), []byte{2})
	req := request(10, chain[:2])
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP static forest checked 1024 simple graphs, 729 multigraphs, reordered links and 4096 wires")
}
