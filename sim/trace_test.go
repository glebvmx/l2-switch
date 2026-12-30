// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"testing"

	h "github.com/glebvmx/rattler-switch/harness"
)

var (
	seed        = flag.Int64("seed", 1, "first reproducible switch trace seed")
	traces      = flag.Int("traces", 1000, "number of consecutive trace seeds")
	replayTrace = flag.String("trace", "", "JSON event list to replay instead of generation")
)

func start(t *testing.T) *h.Client {
	t.Helper()
	path := os.Getenv("RATTLER_DRIVER")
	if path == "" {
		t.Fatal("RATTLER_DRIVER must name the checked bridge driver")
	}
	c, err := h.Start(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

type event struct {
	Op                         string
	Generation, Sequence, Tick uint64
	Config                     *h.Config
	Links                      []h.Link
	Port                       uint16
	Frame                      []byte
}

func apply(g uint64, cfg h.Config) event { return event{Op: "config", Generation: g, Config: &cfg} }
func update(g, s uint64, ls []h.Link) event {
	return event{Op: "stp", Generation: g, Sequence: s, Links: ls}
}
func flush(g, seq uint64, port uint16) event {
	return event{Op: "flush", Generation: g, Sequence: seq, Port: port}
}
func tick(t uint64) event          { return event{Op: "tick", Tick: t} }
func rx(id uint16, b []byte) event { return event{Op: "receive", Port: id, Frame: b} }

type mismatch struct {
	field     string
	got, want any
}

func (m *mismatch) Error() string {
	return fmt.Sprintf("%s got %+v, want %+v", m.field, m.got, m.want)
}

type header struct {
	Accepted                  bool
	Generation, Sequence, Now uint64
}

func (o *oracle) checkHeader(r h.Response, accepted bool) error {
	got := header{r.Accepted, r.Generation, r.Sequence, r.Now}
	want := header{accepted, o.generation, o.sequence, o.now}
	if got != want {
		return &mismatch{"header", got, want}
	}
	return nil
}

// Compare event results before issuing a separate read-only snapshot. Also
// compare the snapshot header, so a state change on a rejected event is visible.
func (o *oracle) check(c *h.Client, e event) ([]h.Output, error) {
	var resp h.Response
	var err error
	var accepted bool
	var out []h.Output
	switch e.Op {
	case "config":
		if e.Config == nil {
			return nil, fmt.Errorf("missing configuration")
		}
		accepted = o.configure(e.Generation, *e.Config)
		resp, err = c.ApplyConfig(e.Generation, *e.Config)
	case "stp":
		accepted = o.update(e.Generation, e.Sequence, e.Links)
		resp, err = c.UpdateSTP(e.Generation, e.Sequence, e.Links)
	case "flush":
		accepted = o.flush(e.Generation, e.Sequence, e.Port)
		resp, err = c.FlushPort(e.Generation, e.Sequence, e.Port)
	case "tick":
		accepted = o.advance(e.Tick)
		resp, err = c.AdvanceTime(e.Tick)
	case "receive":
		accepted, out = o.receive(e.Port, e.Frame)
		resp, err = c.Receive(e.Port, e.Frame)
	default:
		return nil, fmt.Errorf("unknown operation %q", e.Op)
	}
	if err != nil {
		return nil, err
	}
	if err := o.checkHeader(resp, accepted); err != nil {
		return nil, err
	}
	if len(out) != len(resp.Outputs) {
		return nil, &mismatch{"output count", len(resp.Outputs), len(out)}
	}
	for i, got := range resp.Outputs {
		if got.Port != out[i].Port || !bytes.Equal(got.Bytes, out[i].Bytes) {
			return nil, &mismatch{fmt.Sprintf("output[%d]", i), got, out[i]}
		}
	}
	snap, err := c.Snapshot()
	if err != nil {
		return nil, err
	}
	if err := o.checkHeader(snap, true); err != nil {
		return nil, err
	}
	if want := o.snapshot(); !slices.Equal(snap.FDB, want) {
		return nil, &mismatch{"FDB", snap.FDB, want}
	}
	return resp.Outputs, nil
}

func run(c *h.Client, events []event) (int, error) {
	var model oracle
	reset, err := c.Reset()
	if err != nil {
		return -1, err
	}
	if err := model.checkHeader(reset, true); err != nil {
		return -1, err
	}
	for i, e := range events {
		if _, err := model.check(c, e); err != nil {
			return i, err
		}
	}
	return len(events), nil
}

// Delete contiguous chunks, then single events. Keep a reduction only when
// replaying from reset reproduces the same class of semantic discrepancy.
func shrink(c *h.Client, events []event, field string) ([]event, error) {
	for width := len(events) / 2; width > 0; width /= 2 {
		for i := 0; i+width <= len(events); {
			trial := slices.Delete(slices.Clone(events), i, i+width)
			step, err := run(c, trial)
			diff, ok := err.(*mismatch)
			if err != nil && (!ok || step < 0) {
				return events, err
			}
			if ok && diff.field == field {
				events = trial[:step+1]
				i = 0
			} else {
				i++
			}
		}
	}
	return events, nil
}

func verify(t *testing.T, c *h.Client, name string, events []event) {
	t.Helper()
	step, err := run(c, events)
	if err == nil {
		return
	}
	diff, ok := err.(*mismatch)
	if !ok || step < 0 {
		t.Fatalf("%s step %d: %v", name, step, err)
	}
	reduced, shrinkErr := shrink(c, events[:step+1], diff.field)
	if shrinkErr != nil {
		t.Fatalf("%s step %d: %v, reduction interrupted by %v", name, step, err, shrinkErr)
	}
	data, marshalErr := json.Marshal(reduced)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	t.Fatalf("%s step %d (%s): %v\nreplay with -trace after saving this JSON\n%s", name, step, events[step].Op, err, data)
}

func TestDifferential(t *testing.T) {
	c := start(t)
	if *replayTrace != "" {
		b, err := os.ReadFile(*replayTrace)
		if err != nil {
			t.Fatal(err)
		}
		var events []event
		if err := json.Unmarshal(b, &events); err != nil || len(events) == 0 {
			t.Fatalf("expected a non-empty event list, decode error %v", err)
		}
		verify(t, c, *replayTrace, events)
		return
	}
	if *traces < 1 {
		t.Fatal("traces must be positive")
	}
	total := 0
	for i := 0; i < *traces; i++ {
		s := *seed + int64(i)
		events := generate(s)
		verify(t, c, fmt.Sprintf("-seed=%d -traces=1", s), events)
		total += len(events)
	}
	t.Logf("first seed %d, %d traces, %d individual transitions and snapshots", *seed, *traces, total)
}
