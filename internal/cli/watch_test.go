package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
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
