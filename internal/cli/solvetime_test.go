package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
)

// Commands naming a day start it (solve times), only once the day is
// unlocked. Setup, which scaffolds a day by itself, does not.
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
	// Making its code does not either: nothing before unlock counts.
	if _, e, code := h.run("new", "3"); code != 0 {
		t.Fatal(e)
	}
	if r, ok := start(3); ok {
		t.Fatalf("new before unlock: %+v", r)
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

// Submitting, adding a sample and confirming one start the day with their
// own trigger, through the same hook as every command (the dashboard's
// submit box and sample buttons run these commands). Whether the command
// then succeeds does not matter: it was about the day.
func TestSubmitAndSampleCommandsStartTheDay(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 5).Add(time.Minute))
	data := h.env["AOC_DATA_DIR"]
	sample := filepath.Join(t.TempDir(), "sample.txt")
	os.WriteFile(sample, []byte("1 2 3\n"), 0o600)
	h.run("submit", "2", "12345")
	h.run("samples", "add", "-day", "3", "-part", "1", "-answer", "6", sample)
	h.run("samples", "confirm", "-day", "4", "-part", "1", "nosuchsample")
	h.run("samples", "add", "-day", "6", "-part", "1", "-answer", "6", sample) // locked
	for _, c := range []struct {
		day              int
		trigger, command string
	}{
		{2, solvetime.Submit, "submit"},
		{3, solvetime.Sample, "samples add"},
		{4, solvetime.Sample, "samples confirm"},
	} {
		r, ok, err := solvetime.Read(data, 2026, c.day)
		if err != nil || !ok || r.Trigger != c.trigger || r.Command != c.command || r.At.Before(calendar.Unlock(2026, 5)) {
			t.Errorf("day %d: %+v %v %v", c.day, r, ok, err)
		}
	}
	if _, ok, _ := solvetime.Read(data, 2026, 6); ok {
		t.Error("a sample for a locked day started it")
	}
}
