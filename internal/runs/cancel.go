package runs

import (
	"context"
	"errors"
)

// Why a run was cancelled (Record.Reason of a Cancelled run). Whoever
// cancels a run's context says why with CancelledBy as the cause
// (context.WithCancelCause); CancelOf reads it back.
const (
	ReasonCancelButton = "cancel button" // the dashboard's x, or a CLI cancel (POST /api/cancel)
	ReasonClientGone   = "client gone"   // the client that asked for the run disconnected
	ReasonWatcher      = "watcher"       // a watch run superseded by a newer save, a command, or the watcher stopping
	ReasonShutdown     = "shutdown"      // the daemon stopping
	// ReasonInterrupted is a cancel nobody labelled (a context cancelled
	// without a CancelledBy cause, e.g. ctrl-c of a local aoc watch).
	ReasonInterrupted = "interrupted"
)

// cancelCause is a run context's cancel cause.
type cancelCause struct{ reason string }

func (c cancelCause) Error() string { return "run cancelled: " + c.reason }

// CancelledBy is the cancel cause that says why (one of the Reason
// constants), for context.WithCancelCause.
func CancelledBy(reason string) error { return cancelCause{reason} }

// CancelOf is the verdict and reason of a run whose context ended: its
// CancelledBy cause, TimedOut for a context deadline, else an unlabelled
// cancel (ReasonInterrupted).
func CancelOf(ctx context.Context) (verdict, reason string) {
	cause := context.Cause(ctx)
	var c cancelCause
	switch {
	case errors.As(cause, &c):
		return Cancelled, c.reason
	case errors.Is(cause, context.DeadlineExceeded):
		return TimedOut, "time limit"
	}
	return Cancelled, ReasonInterrupted
}

// MarkCancelled turns a run interrupted by its context ending into the
// record of a cancelled run (CancelOf): it printed no answer anyone can
// rely on, so the answer and what it was judged against go; what was
// measured so far and its recorded output stay, and never count (every
// consumer skips Cancelled; besttime only takes correct runs).
func (r Record) MarkCancelled(ctx context.Context) Record {
	r.Verdict, r.Reason = CancelOf(ctx)
	r.Answer, r.Expected, r.ExpectedProvenance, r.Gate = "", "", "", false
	return r
}

// Cancelled reports whether the run was cancelled (verdict Cancelled): it
// says nothing about the solution.
func (r Record) Cancelled() bool { return r.Verdict == Cancelled }
