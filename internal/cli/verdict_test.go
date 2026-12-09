package cli

import (
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// `aoc runs` shows a cancelled run's reason next to its verdict; other
// verdicts as they are.
func TestVerdictText(t *testing.T) {
	for _, c := range []struct {
		r    runs.Record
		want string
	}{
		{runs.Record{Verdict: runs.Cancelled, Reason: runs.ReasonCancelButton}, "cancelled · cancel button"},
		{runs.Record{Verdict: runs.Cancelled, Reason: runs.ReasonShutdown}, "cancelled · shutdown"},
		{runs.Record{Verdict: runs.Cancelled}, "cancelled"},
		{runs.Record{Verdict: runs.Failed, Reason: "exit status 1"}, "failed"},
		{runs.Record{Verdict: runs.Correct}, "correct"},
	} {
		if got := verdictText(c.r); got != c.want {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
}
