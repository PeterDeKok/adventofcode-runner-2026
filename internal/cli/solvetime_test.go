package cli

import (
	"os/exec"
	"regexp"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
)

// Commands naming a day start it (solve times): aoc new even before unlock
// (as the unlock), any other command only once the day is unlocked. Setup,
// which scaffolds a day by itself, does not.
func TestCommandsStartTheDay(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 3).Add(-2*time.Minute))
	data := h.env["AOC_DATA_DIR"]
	start := func(day int) (solvetime.Record, bool) {
		r, ok, err := solvetime.Read(data, 2026, day)
		if err != nil {
			t.Fatal(err)
		}
		return r, ok
	}
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	if _, ok := start(2); ok {
		t.Fatal("setup scaffolding the latest day is not you starting it")
	}
	// Looking at a locked day does not start it.
	h.run("story", "3")
	if _, ok := start(3); ok {
		t.Fatal("a command about a locked day started it")
	}
	// Making its code does, as of the unlock.
	if _, e, code := h.run("new", "3"); code != 0 {
		t.Fatal(e)
	}
	r, ok := start(3)
	if !ok || r.Trigger != solvetime.New || !r.At.Equal(calendar.Unlock(2026, 3)) || r.ActionAt == nil {
		t.Fatalf("new before unlock: %+v %v", r, ok)
	}
	// An unlocked day: any command about it, named in the record.
	h.run("samples", "1")
	if r, ok := start(1); !ok || r.Trigger != solvetime.Command || r.Command != "samples" || r.At.Before(calendar.Unlock(2026, 3).Add(-3*time.Minute)) {
		t.Fatalf("samples 1: %+v %v", r, ok)
	}
	// No star, no time: status shows none.
	out, _, _ := h.run("status")
	if !regexp.MustCompile(`(?m)^1\s+unlocked\s+-\s+-\s+-\s*$`).MatchString(out) {
		t.Fatalf("status:\n%s", out)
	}
}
