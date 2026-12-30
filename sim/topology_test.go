// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"bytes"
	"slices"
	"testing"

	h "github.com/glebvmx/rattler-switch/harness"
)

type edge struct{ a, b int }

type fixture struct {
	name  string
	nodes int
	wires []edge
	// Blocked edge indices for successive snapshots. Both endpoints are
	// gated, so these fixed scenarios require no STP election or timers.
	blocked [][]int
}

func TestTopology(t *testing.T) {
	for _, f := range []fixture{
		{"pair", 2, []edge{{0, 1}}, [][]int{nil}},
		{"chain", 4, []edge{{0, 1}, {1, 2}, {2, 3}}, [][]int{nil}},
		{"triangle", 3, []edge{{0, 1}, {1, 2}, {2, 0}}, [][]int{{2}}},
		{"ring", 5, []edge{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 0}}, [][]int{{2}}},
		{"diamond", 4, []edge{{0, 1}, {0, 2}, {1, 3}, {2, 3}}, [][]int{{3}}},
		{"parallel", 2, []edge{{0, 1}, {0, 1}}, [][]int{{1}}},
		{"recovery", 3, []edge{{0, 1}, {1, 2}, {2, 0}}, [][]int{{2}, {0}}},
	} {
		t.Run(f.name, f.exercise)
	}
}

type endpoint struct {
	node int
	port uint16
}

func (f fixture) exercise(t *testing.T) {
	// Port 1 is a host. Wire i connects trunk i+2 on its two bridges.
	peer := make(map[endpoint]endpoint)
	cfg := make([]h.Config, f.nodes)
	models := make([]oracle, f.nodes)
	clients := make([]*h.Client, f.nodes)
	for i := range cfg {
		cfg[i] = h.Config{TTL: 300, Capacity: 32, Ports: []h.Port{access(1, 10)}}
		clients[i] = start(t)
	}
	for i, w := range f.wires {
		port := uint16(i + 2)
		a, b := endpoint{w.a, port}, endpoint{w.b, port}
		peer[a], peer[b] = b, a
		for _, n := range []int{w.a, w.b} {
			cfg[n].Ports = append(cfg[n].Ports, trunk(port, nil, 10))
		}
	}
	step := func(n int, e event) []h.Output {
		t.Helper()
		out, err := models[n].check(clients[n], e)
		if err != nil {
			t.Fatalf("bridge %d %s: %v", n, e.Op, err)
		}
		return out
	}
	for i, c := range cfg {
		step(i, apply(0, c))
	}
	type hop struct {
		to   endpoint
		wire []byte
	}
	// Drive only actual driver outputs across each wire. A finite budget
	// makes any repeated flooding in these fixtures an explicit failure.
	send := func(from int, dst [6]byte, want []int) {
		t.Helper()
		b := frame(host(byte(from+1)), dst, nil, 0x806, []byte("host payload"))
		queue := []hop{{endpoint{from, 1}, b}}
		counts := make([]int, f.nodes)
		for i := 0; i < len(queue); i++ {
			if i > 2*len(f.wires) {
				t.Fatal("frame exceeded the fixture hop budget")
			}
			x := queue[i]
			n := x.to.node
			for _, out := range step(n, rx(x.to.port, x.wire)) {
				if out.Port == 1 {
					if !bytes.Equal(out.Bytes, b) {
						t.Fatalf("host %d received changed bytes %x", n, out.Bytes)
					}
					counts[n]++
					continue
				}
				next, ok := peer[endpoint{n, out.Port}]
				if !ok {
					t.Fatalf("unconnected output %d/%d", n, out.Port)
				}
				queue = append(queue, hop{next, out.Bytes})
			}
		}
		if !slices.Equal(counts, want) {
			t.Fatalf("host deliveries from %d to %x got %v, want %v", from, dst, counts, want)
		}
	}
	for phase, blocked := range f.blocked {
		for n, c := range cfg {
			ls := forwarding(c)
			for j := range ls {
				ls[j].Blocked = slices.Contains(blocked, int(ls[j].ID)-2)
			}
			step(n, update(1, uint64(phase+1), ls))
		}
		if phase > 0 {
			// The old hit still points at the newly blocked link. No fallback
			// flood is permitted. Expire the stale state before relearning.
			send(0, host(byte(f.nodes)), make([]int, f.nodes))
			for n := range cfg {
				step(n, tick(300))
			}
		}
		flood := make([]int, f.nodes)
		for n := 1; n < f.nodes; n++ {
			flood[n] = 1
		}
		send(0, broadcast, flood)
		reply := make([]int, f.nodes)
		reply[0] = 1
		send(f.nodes-1, host(1), reply)
		reverse := make([]int, f.nodes)
		reverse[f.nodes-1] = 1
		send(0, host(byte(f.nodes)), reverse)
	}
}
