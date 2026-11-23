package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// aoc status names the upcoming unlock and what is in the way, with the
// commands that fix it; without a daemon, that starts with the daemon.
func TestStatusUpcomingLine(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(-9*time.Minute-41*time.Second))
	out, e, code := h.run("status")
	if code != 0 {
		t.Fatalf("status: %d %s", code, e)
	}
	line := regexp.MustCompile(`(?m)^day 2 unlocks in 9:(41|40|39) · .*$`).FindString(out)
	want := " · ready: daemon not running (aoc daemon start), no code for day 2 (aoc new -year 2026 2) · note: clock lead not measured: the fetch waits 3 s after unlock"
	if !strings.HasSuffix(line, want) {
		t.Fatalf("line %q\nwant …%q\nin:\n%s", line, want, out)
	}
	// The code is there: that problem goes.
	repo := filepath.Join(t.TempDir(), "adventofcode-2026")
	os.WriteFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"), []byte("schema = 1\nyear = 2026\nlang = \"go\"\nrepo = \""+repo+"\"\n"), 0o600)
	if _, e, code := h.run("new", "2"); code != 0 {
		t.Fatalf("new: %s", e)
	}
	out, _, _ = h.run("status")
	if !strings.Contains(out, " · ready: daemon not running (aoc daemon start) · note:") {
		t.Fatalf("code made:\n%s", out)
	}

	// Outside a window, nothing.
	h = newHarness(t, calendar.Unlock(2026, 2).Add(-11*time.Minute))
	if out, _, _ := h.run("status"); strings.Contains(out, "unlocks in") {
		t.Fatalf("before the lead:\n%s", out)
	}
}

// aoc run (and -watch) for another day, inside the window: one reminder.
func TestRunRemindsOfTheUnlock(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(-7*time.Minute-30*time.Second))
	// A repo without code: the runs fail; the reminder comes first.
	os.WriteFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"), []byte("schema = 1\nyear = 2026\nrepo = \""+t.TempDir()+"\"\n"), 0o600)
	re := regexp.MustCompile(`(?m)^note: day 2 unlocks in 7:(30|29|28)$`)
	for _, args := range [][]string{{"run", "1"}, {"run", "-watch", "-p", "1", "1"}, {"run", "-day", "1", "-native"}} {
		_, e, _ := h.run(args...)
		if !re.MatchString(e) {
			t.Errorf("%v: no reminder in\n%s", args, e)
		}
	}
	for _, args := range [][]string{{"run", "2"}, {"runs", "1"}} {
		if _, e, _ := h.run(args...); strings.Contains(e, "unlocks in") {
			t.Errorf("%v: reminded:\n%s", args, e)
		}
	}
}
