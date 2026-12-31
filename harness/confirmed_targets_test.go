// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"encoding/binary"
	"slices"
	"testing"
)

type targetPort struct {
	stamp uint64
	observation
	edge bool
}

func checkConfirmedTargets(t *testing.T, c *Client, state Response, packet [36]byte, first tcEvent,
	check func([]clockRow, uint16, ...tcEvent), encode func([]clockRow, uint32, uint16, []tcEvent) []byte) {
	t.Helper()
	const stamp = 1<<56 + 8
	rows := make([]clockRow, 6)
	ports := make([]targetPort, len(rows))
	for i, role := range []byte{1, 3, 2, 4, 0, 2} {
		local := uint16(0x8001 + i)
		rows[i].rolePort = rolePort{advertisement{packet, local, uint32(i + 1)}, role != 0, i < 4}
		if rows[i].stored {
			rows[i].values[3] = 1536
		}
		ports[i] = targetPort{stamp, observation{local, role, true, false, true, true}, false}
	}
	binary.BigEndian.PutUint32(rows[2].pdu[13:], 30000)
	binary.BigEndian.PutUint64(rows[3].pdu[17:], 0x9000020000000009)

	sample := func(ps []targetPort, source int, round uint64) tcEvent {
		p := first
		p.issued += round
		p.current, p.reported = p.issued, p.issued
		p.stamp = stamp + round
		p.ports = slices.Clone(ps)
		for i := range p.ports {
			p.ports[i].stamp = p.stamp
		}
		p.report = p.ports[source].observation
		p.local, p.role = p.report.local, p.report.role
		return p
	}
	// For each possible active source, independently vary the five other
	// ports' forwarding and edge flags across all five elected roles.
	for _, source := range []int{0, 2, 5} {
		for bits := range 1024 {
			p := sample(ports, source, 0)
			flags := bits
			for i := range p.ports {
				if i == source {
					continue
				}
				p.ports[i].forward = flags&1 != 0
				p.ports[i].edge = flags&2 != 0
				flags >>= 2
			}
			check(rows, 512, p)
		}
	}
	entry := sample(ports, 2, 0)
	repeat := sample(ports, 2, 1)
	repeat.elapsed = 3
	replay := sample(ports, 2, 2)
	replay.issue, replay.confirmed = false, false
	replay.reported = entry.reported
	other := sample(ports, 5, 3)
	check(rows, 512, entry, repeat, replay, other)
	delayed := entry
	delayed.reported--
	delayed.confirmed, delayed.pending = false, true
	retry := sample(ports, 2, 1)
	retry.issue = false
	retry.current, retry.reported = entry.issued, entry.issued
	check(rows, 512, delayed, retry, replay)
	// Re-arm only after confirmed discard. The closed poll advances fdWhile.
	discard := sample(ports, 2, 1)
	discard.sync = true
	discard.report.learn, discard.report.forward = false, false
	discard.ports[2].observation = discard.report
	idle := sample(discard.ports, 2, 2)
	idle.issue, idle.confirmed, idle.elapsed = false, false, 1
	check(rows, 512, entry, discard, idle, sample(ports, 2, 3))

	reject := func(xs []clockRow, events ...tcEvent) {
		t.Helper()
		checkRSTPReply(t, c, encode(xs, 0, 512, events), rstpHeader(state, false).buf)
	}
	// Validate all rows even for a closed command. A stale report cannot
	// supply the role or forwarding state of a current recipient.
	for i := range ports {
		for _, mutate := range []func(*targetPort){
			func(p *targetPort) { p.stamp ^= 1 << 56 },
			func(p *targetPort) { p.local ^= 0x1000 },
			func(p *targetPort) { p.role = (p.role + 1) % 5 },
			func(p *targetPort) { p.selected = false },
			func(p *targetPort) { p.updating = true },
			func(p *targetPort) { p.learn = false },
		} {
			bad := sample(ports, 2, 1)
			mutate(&bad.ports[i])
			reject(rows, bad)
			bad.issue = false
			reject(rows, entry, bad)
		}
	}
	bad := sample(ports, 2, 0)
	bad.ports[2].edge = true
	reject(rows, bad)
	bad = sample(ports, 2, 0)
	bad.ports[2].forward = false
	reject(rows, bad)
	bad = sample(ports, 2, 0)
	bad.ports = bad.ports[:5]
	reject(rows, bad)
	bad = sample(ports, 2, 0)
	bad.ports = append(bad.ports, ports[0])
	reject(rows, bad)

	// The first port changes from Root to Designated on the confirmation
	// tick. A stale recipient role fails. A stale source cancels quietly.
	expiry := slices.Clone(rows[:1])
	expiry = append(expiry, rows[5])
	expiry[0].values[3] = 256
	pair := []targetPort{ports[0], ports[5]}
	fresh := sample(pair, 1, 0)
	fresh.elapsed = 1
	reject(expiry, fresh)
	fresh.ports[0].role = 2
	check(expiry, 512, fresh)
	cancelled := sample(pair, 0, 0)
	cancelled.elapsed, cancelled.confirmed = 1, false
	cancelled.ports[0].role = 2
	check(expiry, 512, cancelled)

	many := make([]clockRow, 256)
	all := make([]targetPort, len(many))
	for i := range many {
		many[i] = rows[5]
		many[i].local = uint16(0x8001 + i)
		all[i] = ports[5]
		all[i].local = many[i].local
	}
	check(many[:255], 512, sample(all[:255], 254, 0))
	reject(many[:255], sample(all, 0, 0))
	req := encode(rows, 0, 512, []tcEvent{entry})
	for i := range req {
		checkRSTPReply(t, c, req[:i], []byte{2})
	}
	checkRSTPReply(t, c, append(req, 0), []byte{2})
	t.Log("RSTP confirmed targets checked 3072 masks, mixed stamps, replay, expiry and 255 ports")
}
