package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// The run-output cap is a setting like any other: aoc setup -output-cap,
// 1 to 256 MiB, the default (16) left out of the profile.
func TestSetupOutputCap(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-output-cap", "64"); code != 0 {
		t.Fatal(e)
	}
	if h.profile().OutputCap != 64 {
		t.Fatalf("output_cap %d", h.profile().OutputCap)
	}
	for _, bad := range []string{"0", "257", "lots"} {
		if _, e, code := h.run("setup", "-yes", "-output-cap", bad); code == 0 || !strings.Contains(e, "-output-cap: ") || h.profile().OutputCap != 64 {
			t.Fatalf("%s: %d %s", bad, code, e)
		}
	}
	if _, e, code := h.run("setup", "-yes", "-output-cap", "16"); code != 0 || h.profile().OutputCap != 0 {
		t.Fatalf("the default: %d %s (%d)", code, e, h.profile().OutputCap)
	}
	for _, f := range Fields() {
		if f.Key == "output_cap" {
			if f.CLIOnly {
				t.Fatal("output_cap: the dashboard may edit it")
			}
			return
		}
	}
	t.Fatal("no output_cap field")
}

// What a run's recording keeps: the profile's cap, or -output-cap for
// this run only.
func TestRunOutputCap(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	if _, e, code := h.run("fetch", "1"); code != 0 {
		t.Fatal(e)
	}
	repo := t.TempDir()
	// 3 MB of x on stderr, then the answer.
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"head -c 3000000 /dev/zero | tr '\\\\0' x >&2; echo 42\"\n"), 0o644)
	// What the run's recordings kept (every new one: the suggested samples
	// run too, and record the same).
	kept := func(args ...string) (int, bool) {
		t.Helper()
		dir := filepath.Join(h.env["AOC_DATA_DIR"], "runs", "2026", "d01")
		seen := map[string]bool{}
		before, _ := filepath.Glob(filepath.Join(dir, "*.out.jsonl"))
		for _, p := range before {
			seen[p] = true
		}
		if _, e, code := h.run(append([]string{"run", "1", "-p", "1", "-q", "-repo", repo}, args...)...); code != 0 {
			t.Fatalf("run %v: %s", args, e)
		}
		after, _ := filepath.Glob(filepath.Join(dir, "*.out.jsonl"))
		n, cut := -1, false
		for _, p := range after {
			if seen[p] {
				continue
			}
			cs, err := runs.ReadOutput(h.env["AOC_DATA_DIR"], 2026, 1, strings.TrimSuffix(filepath.Base(p), ".out.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			m, c := 0, false
			for _, ch := range cs {
				m += len(ch.Data)
				c = c || ch.Stream == "cut"
			}
			if n >= 0 && (m != n || c != cut) {
				t.Fatalf("runs of one command kept %d %v and %d %v", n, cut, m, c)
			}
			n, cut = m, c
		}
		if n < 0 {
			t.Fatal("no recording")
		}
		return n, cut
	}
	if n, cut := kept("-output-cap", "1"); n != 1<<20 || !cut {
		t.Fatalf("-output-cap 1: %d %v", n, cut)
	}
	if n, cut := kept(); n <= 3000000 || cut {
		t.Fatalf("default 16 MiB: %d %v", n, cut)
	}
	os.WriteFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"), []byte("schema = 1\nyear = 2026\noutput_cap = 2\n"), 0o600)
	if n, cut := kept(); n != 2<<20 || !cut {
		t.Fatalf("profile 2 MiB: %d %v", n, cut)
	}
	for _, bad := range []string{"0", "257"} {
		if _, e, code := h.run("run", "1", "-p", "1", "-q", "-repo", repo, "-output-cap", bad); code != 2 || !strings.Contains(e, "-output-cap") {
			t.Fatalf("-output-cap %s: %d %s", bad, code, e)
		}
	}
	if _, e, code := h.run("run", "1", "-p", "1", "-watch", "-repo", repo, "-output-cap", "8"); code != 2 || !strings.Contains(e, "single run") {
		t.Fatalf("-watch: %d %s", code, e)
	}
}

// aoc runs prune trims recordings past the newest -keep per year (every
// year without -year) and says what it did; aoc runs DAY still lists runs.
func TestRunsPrune(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	root := h.env["AOC_DATA_DIR"]
	old := time.Now().Add(-48 * time.Hour)
	for i, y := range []int{2025, 2026, 2026} {
		id := fmt.Sprintf("r%d", i)
		r := runs.NewRecorder(root, y, 1, id, runs.OutputCapMaxMiB<<20)
		r.Write(runs.StreamOut, 0, []byte(strings.Repeat("z", 3*runs.PruneEdge)))
		r.Close()
		at := old.Add(time.Duration(i) * time.Hour)
		os.Chtimes(runs.OutputPath(root, y, 1, id), at, at)
	}
	if out, e, code := h.run("runs", "prune", "-year", "2026", "-keep", "1"); code != 0 || !strings.HasPrefix(out, "trimmed 1 recordings (") {
		t.Fatalf("2026: %d %q %s", code, out, e)
	}
	if out, e, code := h.run("runs", "prune", "-keep", "0"); code != 0 || !strings.HasPrefix(out, "trimmed 2 recordings (") {
		t.Fatalf("every year: %d %q %s", code, out, e)
	}
	// The latest run of a part keeps its recording whole, and prune says so.
	r := runs.NewRecorder(root, 2026, 2, "latest", runs.OutputCapMaxMiB<<20)
	r.Write(runs.StreamOut, 0, []byte(strings.Repeat("z", 3*runs.PruneEdge)))
	r.Close()
	os.Chtimes(runs.OutputPath(root, 2026, 2, "latest"), old, old)
	if err := (runs.Log{Root: root}).Append(runs.Record{ID: "latest", At: old, Year: 2026, Day: 2, Part: 1, Verdict: runs.Wrong, Output: true}); err != nil {
		t.Fatal(err)
	}
	if out, e, code := h.run("runs", "prune", "-keep", "0"); code != 0 || !strings.HasPrefix(out, "trimmed 0 recordings (") || !strings.Contains(out, "1 latest run of a part, left whole") {
		t.Fatalf("latest run: %d %q %s", code, out, e)
	}
	// So does the latest correct run before it.
	r = runs.NewRecorder(root, 2026, 2, "solved", runs.OutputCapMaxMiB<<20)
	r.Write(runs.StreamOut, 0, []byte(strings.Repeat("z", 3*runs.PruneEdge)))
	r.Close()
	solved := old.Add(-time.Hour)
	os.Chtimes(runs.OutputPath(root, 2026, 2, "solved"), solved, solved)
	if err := (runs.Log{Root: root}).Append(runs.Record{ID: "solved", At: solved, Year: 2026, Day: 2, Part: 1, Verdict: runs.Correct, Output: true}); err != nil {
		t.Fatal(err)
	}
	if out, e, code := h.run("runs", "prune", "-keep", "0"); code != 0 || !strings.HasPrefix(out, "trimmed 0 recordings (") || !strings.Contains(out, "1 latest run of a part, 1 latest correct run, left whole") {
		t.Fatalf("latest correct run: %d %q %s", code, out, e)
	}
	if _, e, code := h.run("runs", "prune", "-keep", "-1"); code != 2 {
		t.Fatalf("-keep -1: %d %s", code, e)
	}
	if _, e, code := h.run("runs", "1"); code != 0 {
		t.Fatalf("aoc runs 1: %s", e)
	}
}
