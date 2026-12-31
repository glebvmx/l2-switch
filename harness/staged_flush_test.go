// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"slices"
	"testing"
)

type flushFault struct {
	bridge    int // -1 for uninterrupted dispatch
	delivered bool
}

type flushStats struct {
	undelivered, lost, replays int
}

func flushSnapshot(t *testing.T, c *Client) Response {
	t.Helper()
	s, err := c.Snapshot()
	if err != nil || !s.Accepted {
		t.Fatalf("flush snapshot %+v (%v)", s, err)
	}
	return s
}

func sameFlushState(a, b Response) bool {
	return a.Generation == b.Generation && a.Sequence == b.Sequence &&
		a.Now == b.Now && slices.Equal(a.FDB, b.FDB)
}

// Only the command at pending has an unknown outcome. The same writer
// owns both bridges throughout, with no intervening frames or clock ticks.
func resumeFlush(t *testing.T, clients [3]*Client, before, after [2]Response, pending int) int {
	t.Helper()
	next := pending
	for i := range before {
		got := flushSnapshot(t, clients[i])
		want := before[i]
		if i == pending && sameFlushState(got, after[i]) {
			next++
			continue
		}
		if i < pending {
			want = after[i]
		}
		if !sameFlushState(got, want) {
			t.Fatalf("bridge %d inconsistent with pending flush %d: %+v", i, pending, got)
		}
	}
	return next
}

func flushStagedPorts(t *testing.T, clients [3]*Client, goal []peerView, vids []uint16, fault flushFault, stats *flushStats) [2][]byte {
	t.Helper()
	var before, after [2]Response
	var commands [2][]byte
	for i := range commands {
		c, v := clients[i], goal[i]
		s := flushSnapshot(t, c)
		if s.Generation != v.generation || s.Sequence != v.sequence {
			t.Fatalf("bridge %d before flush %+v", i, s)
		}
		for _, vid := range vids {
			if !slices.Contains(s.FDB, Entry{VID: vid, MAC: 0x020100000003, Port: 7, Seen: s.Now}) {
				t.Fatalf("bridge %d missing stale D on VID %d: %+v", i, vid, s.FDB)
			}
		}
		before[i], after[i] = s, s
		after[i].Sequence++
		after[i].FDB = slices.DeleteFunc(slices.Clone(s.FDB), func(e Entry) bool { return e.Port == 7 })
		ports := []uint16{7}
		commands[i] = checkCommands(t, c, s, planBytes(s.Generation, ports), ports, true)
	}

	dispatch := func(i int) {
		t.Helper()
		checkRSTPReply(t, clients[i], commands[i], rstpHeader(after[i], true).buf)
	}
	next := 0
	if i := fault.bridge; i >= 0 {
		for j := 0; j < i; j++ {
			dispatch(j)
		}
		if fault.delivered {
			// Drain the stream but withhold the response from the writer.
			body := commands[i]
			if _, err := clients[i].call(body[0], &encoder{buf: body[1:]}); err != nil {
				t.Fatal(err)
			}
		}
		next = resumeFlush(t, clients, before, after, i)
		if (next == i+1) != fault.delivered {
			t.Fatalf("fault %+v resumed at %d", fault, next)
		}
		if next == i {
			stats.undelivered++
		} else {
			stats.lost++
		}
	}
	for i := next; i < len(commands); i++ {
		dispatch(i)
	}
	for i, want := range after {
		if got := flushSnapshot(t, clients[i]); !sameFlushState(got, want) {
			t.Fatalf("bridge %d want post-flush %+v, got %+v", i, want, got)
		}
	}
	return commands
}

func checkFlushReplay(t *testing.T, clients [3]*Client, peers map[stagedEnd]stagedEnd, vids []uint16, commands [2][]byte, stats *flushStats) {
	t.Helper()
	// Frames from D leave D7 and enter A53. Send from B to repopulate the flushed
	// port 7 on A in both VLANs. B's own port 7 remains blocked.
	for _, vid := range vids {
		checkLearned(t, clients, peers, vid, 1, stagedEnd{1, 53}, stagedEnd{0, stagedHost})
	}
	for i, cmd := range commands {
		c := clients[i]
		s := flushSnapshot(t, c)
		if i == 0 {
			for _, vid := range vids {
				if !slices.Contains(s.FDB, Entry{VID: vid, MAC: 0x020100000002, Port: 7, Seen: s.Now}) {
					t.Fatalf("A did not relearn B on VID %d: %+v", vid, s.FDB)
				}
			}
		}
		checkRSTPReply(t, c, cmd, rstpHeader(s, false).buf)
		if got := flushSnapshot(t, c); !sameFlushState(got, s) {
			t.Fatalf("bridge %d changed on replay: %+v, want %+v", i, got, s)
		}
		stats.replays++
	}
}
