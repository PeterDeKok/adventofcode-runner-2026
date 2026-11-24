package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// aoc run -mode: auto by default (samples debug, the input speed), an
// explicit mode for every run, the mode shown next to timings that carry
// debug code, and an unknown mode refused before anything runs.
func TestRunModeFlag(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	if _, e, code := h.run("fetch", "1"); code != 0 {
		t.Fatal(e)
	}
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo $AOC_MODE {tags} >&2; echo 41\"\n"), 0o644)
	if _, e, code := h.run("run", "1", "-p", "1", "-native", "-mode", "fast", "-repo", repo); code != 2 || !strings.Contains(e, "-mode") {
		t.Fatalf("unknown mode: %d %s", code, e)
	}
	out, e, code := h.run("run", "1", "-p", "1", "-native", "-repo", repo)
	if code != 0 || strings.Contains(out, "[speed]") || !strings.Contains(e, "speed") {
		t.Fatalf("auto: %d\n%s\n%s", code, out, e)
	}
	out, e, code = h.run("run", "1", "-p", "1", "-native", "-mode", "draw", "-repo", repo)
	if code != 0 || !strings.Contains(out, "[draw]") || !strings.Contains(e, "draw DEBUG,DRAW") {
		t.Fatalf("draw: %d\n%s\n%s", code, out, e)
	}
	out, _, _ = h.run("runs", "1")
	if !strings.Contains(out, "MODE") || !strings.Contains(out, "draw") {
		t.Fatalf("runs: %s", out)
	}
}

// aoc test shared runs [shared] test through the executor, in debug, its
// output in full; without the section it says how to add one.
func TestTestShared(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"true\"\n"), 0o644)
	if _, e, code := h.run("test", "-native", "-repo", repo, "shared"); code == 0 || !strings.Contains(e, "[shared]") {
		t.Fatalf("no section: %d %s", code, e)
	}
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"true\"\n\n[shared]\npaths = [\"lib\"]\ntest = \"echo shared ok {tags}; echo mode $AOC_MODE >&2\"\n"), 0o644)
	out, e, code := h.run("test", "-native", "-repo", repo, "shared")
	if code != 0 || !strings.Contains(out, "shared ok DEBUG") || !strings.Contains(e, "mode debug") {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"true\"\n\n[shared]\ntest = \"exit 3\"\n"), 0o644)
	if _, e, code := h.run("test", "-native", "-repo", repo, "shared"); code == 0 || !strings.Contains(e, "shared tests failed") {
		t.Fatalf("failing: %d %s", code, e)
	}
}
