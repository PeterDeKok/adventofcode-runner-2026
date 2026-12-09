package runs

import (
	"context"
	"testing"
	"time"
)

// A cancelled run's context says why; the record keeps its metrics and
// output but loses its answer, and an unlabelled cancel still records.
func TestMarkCancelled(t *testing.T) {
	cancelled := func(cause error) context.Context {
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(cause)
		return ctx
	}
	parentFirst := func() context.Context {
		parent, cancel := context.WithCancelCause(context.Background())
		child, cancelChild := context.WithCancelCause(parent)
		cancel(CancelledBy(ReasonShutdown))
		cancelChild(CancelledBy(ReasonWatcher)) // too late: the parent's cause stands
		return child
	}
	deadline := func() context.Context {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		t.Cleanup(cancel)
		return ctx
	}
	for _, c := range []struct {
		name            string
		ctx             context.Context
		verdict, reason string
	}{
		{"cancel button", cancelled(CancelledBy(ReasonCancelButton)), Cancelled, ReasonCancelButton},
		{"client gone", cancelled(CancelledBy(ReasonClientGone)), Cancelled, ReasonClientGone},
		{"watcher", cancelled(CancelledBy(ReasonWatcher)), Cancelled, ReasonWatcher},
		{"shutdown wins over a later cause", parentFirst(), Cancelled, ReasonShutdown},
		{"unlabelled", cancelled(nil), Cancelled, ReasonInterrupted},
		{"deadline is a time-out", deadline(), TimedOut, "time limit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Record{Answer: "17", Expected: "17", ExpectedProvenance: "confirmed", Verdict: Correct, Gate: true,
				Output: true, Metrics: Metrics{WallNS: I64(5)}}
			got := r.MarkCancelled(c.ctx)
			if got.Verdict != c.verdict || got.Reason != c.reason {
				t.Fatalf("got %s (%s), want %s (%s)", got.Verdict, got.Reason, c.verdict, c.reason)
			}
			if got.Answer != "" || got.Expected != "" || got.ExpectedProvenance != "" || got.Gate {
				t.Fatalf("answer kept: %+v", got)
			}
			if !got.Output || got.Metrics.WallNS == nil {
				t.Fatalf("output or metrics dropped: %+v", got)
			}
			if got.Cancelled() != (c.verdict == Cancelled) {
				t.Fatalf("Cancelled() = %v", got.Cancelled())
			}
		})
	}
}
