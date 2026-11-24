package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/daycode"
)

// aoc new records when it created a day (by = new), the record the
// daemon's code before unlock writes: the day card shows the time, and the
// daemon leaves the day alone. Again on the same day it writes nothing.
func TestNewRecordsTheDayItCreated(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "adventofcode-2026")
	os.WriteFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"), []byte("schema = 1\nyear = 2026\nlang = \"go\"\nrepo = \""+repo+"\"\n"), 0o600)
	data := h.env["AOC_DATA_DIR"]
	if _, e, code := h.run("new", "2"); code != 0 {
		t.Fatalf("new: %s", e)
	}
	r, ok, err := daycode.Read(data, 2026, 2)
	if !ok || err != nil || r.State != daycode.Created || r.By != daycode.ByNew || r.Dir != "d02" || r.Repo != repo ||
		len(r.Files) == 0 || len(r.RepoFiles) == 0 || r.At.Sub(calendar.Unlock(2026, 2).Add(-time.Hour)).Abs() > time.Minute {
		t.Fatalf("record %+v %v %v", r, ok, err)
	}
	before, _ := os.ReadFile(daycode.Path(data, 2026, 2))
	if _, e, code := h.run("new", "2"); code != 0 {
		t.Fatalf("again: %s", e)
	}
	if after, _ := os.ReadFile(daycode.Path(data, 2026, 2)); string(after) != string(before) {
		t.Fatalf("rewritten:\n%s\n%s", before, after)
	}

	// A day whose files were all there already: no record.
	os.MkdirAll(filepath.Join(repo, "d03"), 0o755)
	for _, f := range r.Files {
		b, _ := os.ReadFile(filepath.Join(repo, f))
		os.WriteFile(filepath.Join(repo, "d03", filepath.Base(f)), b, 0o644)
	}
	if _, e, code := h.run("new", "3"); code != 0 {
		t.Fatalf("new 3: %s", e)
	}
	if _, ok, _ := daycode.Read(data, 2026, 3); ok {
		t.Fatal("recorded a day nothing was written for")
	}
}
