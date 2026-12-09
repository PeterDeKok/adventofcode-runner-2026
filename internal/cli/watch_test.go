package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

func ns(d time.Duration) *int64 { v := int64(d); return &v }

// Repeats fold into the line above on a terminal (a count, versions, the
// time range); a different outcome starts a new line.
func TestWatchPrinterFolds(t *testing.T) {
	var out bytes.Buffer
	p := &watchPrinter{w: &out, tty: true}
	at := time.Date(2026, 12, 1, 14, 2, 0, 0, time.Local)
	ok := func(code string, wall time.Duration) watch.Result {
		return watch.Result{At: at, Code: code, Samples: 2, Passed: 2, Input: &watch.RunResult{Verdict: runs.Unverified, Answer: "42", WallNS: ns(wall)}}
	}
	p.result(ok("a", 1200*time.Microsecond))
	p.result(ok("b", 1500*time.Microsecond))
	p.result(ok("b", 1300*time.Microsecond))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || strings.Count(out.String(), "\x1b[1A") != 2 {
		t.Fatalf("%q", out.String())
	}
	if want := "14:02:00  ✓ samples 2/2 · ✓ 42 ×3 · 2 versions · 1.2ms–1.5ms"; !strings.HasSuffix(lines[2], want) {
		t.Fatalf("folded line %q, want %q", lines[2], want)
	}
	out.Reset()
	p.result(watch.Result{At: at, Samples: 2, Passed: 1, Blocked: true, SampleNote: "sample abc123: got 7, want 5"})
	p.result(watch.Result{At: at, Error: "personal input not fetched yet"})
	if got := out.String(); strings.Contains(got, "\x1b") || !strings.Contains(got, "✗ samples 1/2 (sample abc123: got 7, want 5) · input not run\n") ||
		!strings.Contains(got, "✗ personal input not fetched yet\n") {
		t.Fatalf("%q", got)
	}
	p.end("detached")
	if !strings.Contains(out.String(), "watch: detached after 5 runs; last: ✗ personal input") {
		t.Fatalf("%q", out.String())
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Without a daemon, aoc run -watch watches in its own process: a run at
// once, one per save, recorded as watch runs, until it is stopped.
func TestRunWatchWithoutADaemon(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	if _, e, code := h.run("fetch", "1"); code != 0 {
		t.Fatal(e)
	}
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"cat d01/answer\"\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "d01"), 0o755)
	os.WriteFile(filepath.Join(repo, "d01", "answer"), []byte("41\n"), 0o644)
	if _, e, code := h.run("run", "1", "-watch", "-s", "all", "-repo", repo); code != 2 || !strings.Contains(e, "one solution") {
		t.Fatalf("-s all: %d %s", code, e)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, Env{Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] }},
			[]string{"run", "1", "-p", "1", "-watch", "-repo", repo})
	}()
	wait := func(s string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); !strings.Contains(out.String(), s); {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in:\n%s\n%s", s, out.String(), errb.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait("✓ 41")
	if !strings.Contains(out.String(), "watching here (no daemon)") {
		t.Fatalf("header: %s", out.String())
	}
	os.WriteFile(filepath.Join(repo, "d01", "answer"), []byte("42\n"), 0o644)
	wait("✓ 42")
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "watch: stopped after 2 runs; last:") {
		t.Fatalf("summary: %s", out.String())
	}
	a, _ := (&Ctx{Env: Env{Getenv: func(k string) string { return h.env[k] }}}).App()
	recs, _, _ := a.Runs.Read(2026, 1)
	var personal []string
	for _, r := range recs {
		if r.Trigger != runs.TriggerWatch {
			t.Fatalf("not a watch run: %+v", r)
		}
		if r.Personal {
			personal = append(personal, r.Answer)
		}
	}
	if strings.Join(personal, ",") != "41,42" {
		t.Fatalf("personal runs %q", personal)
	}
}

// Turning watch on right after scaffolding runs nothing and says why; the
// baseline is the latest run of the same part, solution and repo, else the
// untouched template.
func TestWatchBaseline(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	h.env["AOC_NO_DAEMON"] = "1"
	home := h.env["HOME"]
	repo := filepath.Join(home, "adventofcode-2026")
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	a, err := (&Ctx{Env: Env{Getenv: func(k string) string { return h.env[k] }}}).App()
	if err != nil {
		t.Fatal(err)
	}
	baseline := WatchBaseline(a, home)
	set := watch.Settings{Year: 2026, Day: 3, Part: 1, Repo: repo}
	if b := baseline(set); !b.Template || b.Code == "" || b.Code != repofiles.DayHash(repo, 3) {
		t.Fatalf("fresh day: %+v, code %q", b, repofiles.DayHash(repo, 3))
	}

	ctx, cancel := context.WithCancel(context.Background())
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, Env{Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] }},
			[]string{"run", "3", "-p", "1", "-watch"})
	}()
	for deadline := time.Now().Add(15 * time.Second); !strings.Contains(out.String(), "watching · template unchanged\n"); {
		if time.Now().After(deadline) {
			t.Fatalf("no idle reason in:\n%s\n%s", out.String(), errb.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 || !strings.Contains(out.String(), "watch: stopped after 0 runs") {
		t.Fatalf("exit %d:\n%s\n%s", code, out.String(), errb.String())
	}
	if recs, _, _ := a.Runs.Read(2026, 3); len(recs) != 0 {
		t.Fatalf("the template ran: %d runs", len(recs))
	}

	for _, r := range []runs.Record{
		{Part: 1, Code: "p1", Repo: repo},
		{Part: 2, Code: "p2", Repo: repo},
		{Part: 1, Solution: "fast", Code: "fast", Repo: repo},
		{Part: 1, Code: "elsewhere", Repo: filepath.Join(home, "other")},
	} {
		r.Year, r.Day = 2026, 3
		a.Runs.Append(r)
	}
	for _, c := range []struct {
		set  watch.Settings
		want watch.Baseline
	}{
		{set, watch.Baseline{Code: "p1", Run: 1}},
		{watch.Settings{Year: 2026, Day: 3, Part: 1, Solution: "main", Repo: repo}, watch.Baseline{Code: "p1", Run: 1}},
		{watch.Settings{Year: 2026, Day: 3, Part: 2, Repo: repo}, watch.Baseline{Code: "p2", Run: 2}},
		{watch.Settings{Year: 2026, Day: 3, Part: 1, Solution: "fast", Repo: repo}, watch.Baseline{Code: "fast", Run: 3}},
	} {
		if got := baseline(c.set); got != c.want {
			t.Errorf("%+v: %+v, want %+v", c.set, got, c.want)
		}
	}

	// Samples-only runs are a baseline for samples only; the input needs a
	// run that reached it, or a failing gate that blocked it.
	for _, r := range []runs.Record{
		{Part: 1, Code: "s-ok", InputKind: "sample", Gate: true, Verdict: runs.Correct, Repo: repo, Variant: "debug"},
		{Part: 1, Code: "s-plain", InputKind: "sample", Verdict: runs.Wrong, Repo: repo, Variant: "debug"},
	} {
		r.Year, r.Day = 2026, 3
		a.Runs.Append(r)
	}
	full := watch.Settings{Year: 2026, Day: 3, Part: 1, Repo: repo}
	only := full
	only.SamplesOnly = true
	if got := baseline(full); got != (watch.Baseline{Code: "p1", Run: 1}) {
		t.Errorf("input after sample runs: %+v", got)
	}
	if got := baseline(only); got != (watch.Baseline{Code: "s-plain", Run: 6}) {
		t.Errorf("samples only: %+v", got)
	}
	a.Runs.Append(runs.Record{Year: 2026, Day: 3, Part: 1, Code: "s-gate", InputKind: "sample", Gate: true, Verdict: runs.Wrong, Repo: repo, Variant: "debug"})
	if got := baseline(full); got != (watch.Baseline{Code: "s-gate", Run: 7}) {
		t.Errorf("a failing gate blocks the input: %+v", got)
	}
	// The baseline is of the watcher's mode: under auto the input's
	// speed run (older runs without a mode count as speed), a draw watcher
	// needs a draw run, and samples only under auto a debug sample.
	for _, r := range []runs.Record{
		{Part: 2, Code: "p2-draw", Variant: "draw", Repo: repo},
		{Part: 2, Code: "p2-debug-sample", Variant: "debug", InputKind: "sample", Repo: repo},
	} {
		r.Year, r.Day = 2026, 3
		a.Runs.Append(r)
	}
	p2 := watch.Settings{Year: 2026, Day: 3, Part: 2, Repo: repo}
	for _, c := range []struct {
		mode    string
		samples bool
		want    watch.Baseline
	}{
		{"", false, watch.Baseline{Code: "p2", Run: 2}},
		{"draw", false, watch.Baseline{Code: "p2-draw", Run: 8}},
		{"auto", true, watch.Baseline{Code: "p2-debug-sample", Run: 9}},
		{"speed", true, watch.Baseline{Code: "p2", Run: 2}},
	} {
		set := p2
		set.Mode, set.SamplesOnly = c.mode, c.samples
		if got := baseline(set); got != c.want {
			t.Errorf("mode %q samples only %v: %+v, want %+v", c.mode, c.samples, got, c.want)
		}
	}
	// A cancelled run never finished running its code: never a baseline.
	a.Runs.Append(runs.Record{Year: 2026, Day: 3, Part: 1, Code: "half-run", Repo: repo, Verdict: runs.Cancelled, Reason: runs.ReasonWatcher})
	if got := baseline(full); got != (watch.Baseline{Code: "s-gate", Run: 7}) {
		t.Errorf("after a cancelled run: %+v", got)
	}
	if got := UnchangedText(watch.Baseline{Code: "p1", Run: 12}); got != "no change since run #12" {
		t.Errorf("%q", got)
	}
}
