package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// cancelExec is a native executor whose run phase is cancelled while it
// runs (the run's context ends with cause), as the dashboard's x, a client
// going away, a newer save or the daemon stopping do.
type cancelExec struct {
	executor.Native
	cancel context.CancelCauseFunc
	cause  error
}

func (x cancelExec) Run(ctx context.Context, s executor.Spec) executor.Result {
	if s.Phase == "run" {
		if s.Output != nil {
			s.Output(executor.Stdout, 0, []byte("half way\n"))
		}
		x.cancel(x.cause)
		<-ctx.Done()
	}
	return x.Native.Run(ctx, s)
}

func echoRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 17\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A cancelled run is recorded with verdict cancelled and why, keeps its
// output recording, never its answer, and the batch stops there; a
// journal line and a progress line say so.
func TestCancelledRunIsRecorded(t *testing.T) {
	for _, reason := range []string{runs.ReasonCancelButton, runs.ReasonClientGone, runs.ReasonWatcher, runs.ReasonShutdown} {
		t.Run(reason, func(t *testing.T) {
			f := newFixture(t)
			if err := f.store.Confirm(f.sample, 1, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			f.r.Exec = cancelExec{cancel: cancel, cause: runs.CancelledBy(reason)}
			var journal, progress strings.Builder
			f.r.Log = slog.New(slog.NewTextHandler(&journal, nil))
			f.r.Progress = func(format string, args ...any) { fmt.Fprintf(&progress, format, args...) }
			var recorded []runs.Record
			f.r.Recorded = func(rec runs.Record) { recorded = append(recorded, rec) }
			_, err := f.r.Run(ctx, Request{Year: year, Day: day, Part: 1, RepoDir: echoRepo(t)})
			if !errors.Is(err, ErrCancelled) {
				t.Fatalf("err %v, want ErrCancelled", err)
			}
			all, _, _ := f.r.Runs.Read(year, day)
			if len(all) != 1 || len(recorded) != 1 {
				t.Fatalf("recorded %d (told %d), want the one interrupted run: %+v", len(all), len(recorded), all)
			}
			got := all[0]
			if got.Verdict != runs.Cancelled || got.Reason != reason || got.Answer != "" || got.Gate || !got.Output {
				t.Fatalf("cancelled run: %+v", got)
			}
			if cs, _ := runs.ReadOutput(f.r.DataDir, year, day, got.ID); len(cs) == 0 {
				t.Fatal("output recording not kept")
			}
			if !strings.Contains(journal.String(), "run cancelled: "+reason) {
				t.Fatalf("journal: %q", journal.String())
			}
			if !strings.Contains(progress.String(), "cancelled ("+reason+")") {
				t.Fatalf("progress: %q", progress.String())
			}
		})
	}
}

// A request whose context ended before a run started records nothing.
func TestCancelledBeforeRunRecordsNothing(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(runs.CancelledBy(runs.ReasonCancelButton))
	if _, err := f.r.Run(ctx, Request{Year: year, Day: day, Part: 1, RepoDir: echoRepo(t), Inputs: []string{f.input.ID[:8]}}); !errors.Is(err, ErrCancelled) {
		t.Fatalf("err %v", err)
	}
	if all, _, _ := f.r.Runs.Read(year, day); len(all) != 0 {
		t.Fatalf("recorded %+v", all)
	}
}
