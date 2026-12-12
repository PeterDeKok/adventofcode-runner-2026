// Package runner implements `aoc run`: build once, run the day's samples,
// block on any failing confirmed sample, then run the personal input and
// record every run with its verdict and metrics.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Runner runs solutions.
type Runner struct {
	Inputs   inputs.Store
	Runs     runs.Log
	Exec     executor.Executor
	Clock    clock.Clock
	DataDir  string
	Timeout  time.Duration // per phase; default 10 minutes
	Progress func(format string, args ...any)
	// Live, when set, gets each run's output as it is written (the CLI
	// passes it through); nil for none. The record says which run it is.
	Live func(rec runs.Record) executor.OutputFunc
	// Recorded, when set, is told about each run once it is in the runs
	// log, while the batch goes on (a watcher's dashboard shows it then).
	Recorded func(rec runs.Record)
	// NoRecord turns off recording what runs print (tests of other things).
	NoRecord bool
	// OutputMax is how much of what a run prints its recording keeps, in
	// bytes (0: runs.OutputMax; profile output_cap, aoc run -output-cap).
	OutputMax int
	// Profilers lists the profilers an executor declares (executors.toml
	// profilers, as resolved: built-in, release or local); nil: the
	// built-in recipes. aoc profile refuses executors without pprof.
	Profilers func(executor string) []string
	// Log gets a line per cancelled run ("run cancelled: <reason>"; the
	// daemon's journal); nil for none.
	Log *slog.Logger
}

// Request is one `aoc run`.
type Request struct {
	Year, Day, Part int
	Solution        string // "" or "main": the day's main solution
	RepoDir         string
	SamplesOnly     bool
	Inputs          []string // explicit input ID prefixes instead of the personal input
	// Trigger is recorded on every run (runs.TriggerWatch for watch runs;
	// "" for runs someone asked for).
	Trigger string
	// Mode is the run mode choice (contract.Modes; "" is auto: samples in
	// debug, inputs in speed). Each run records the mode it got.
	Mode string
}

// Outcome of a request.
type Outcome struct {
	Contract *contract.Contract
	Warnings []string
	Samples  []runs.Record
	Main     []runs.Record
	// Blocked is set when a confirmed sample failed; the main runs were skipped.
	Blocked bool
	// Unconfirmed counts sample runs against unconfirmed suggestions that did
	// not match (warn only).
	Unconfirmed int
}

// ErrCancelled means the request's context ended mid-run. The interrupted
// run is recorded as cancelled, with why (runs.CancelOf); it says nothing
// about the solution, so nothing counts it. A run that had not started is
// not recorded.
var ErrCancelled = errors.New("run cancelled")

// ErrNoInput means the personal input has not been fetched.
var ErrNoInput = errors.New("personal input not fetched yet (run `aoc fetch`, or keep the daemon running: aoc daemon start)")

func (r *Runner) progress(format string, args ...any) {
	if r.Progress != nil {
		r.Progress(format, args...)
	}
}

// Run executes a request.
func (r *Runner) Run(ctx context.Context, req Request) (Outcome, error) {
	var out Outcome
	if req.Part != 1 && req.Part != 2 {
		return out, fmt.Errorf("part must be 1 or 2")
	}
	if err := contract.CheckMode(req.Mode); err != nil {
		return out, err
	}
	c, err := contract.Find(req.RepoDir)
	if err != nil {
		return out, err
	}
	// An unknown solution is a usage error, not a failed run per input.
	if req.Solution != "" && req.Solution != contract.Main {
		if ok, err := c.HasSolution(req.Day, req.Solution); err != nil {
			return out, err
		} else if !ok {
			all, _ := c.Solutions(req.Day)
			return out, fmt.Errorf("day %d has no solution %q (declared: %s)", req.Day, req.Solution, strings.Join(all, ", "))
		}
	}
	out.Contract = c
	out.Warnings = LintRepo(c.Dir, r.DataDir)
	if note := scaffold.MainNote(c, req.Day, req.Solution); note != "" {
		out.Warnings = append(out.Warnings, note) // not a block: main is not what the harness times
	}
	// Running the day is starting it (solve times), whatever asked for the
	// run: a command, the dashboard or the watcher. Not being able to say
	// so never stops a run.
	_, _, _ = solvetime.Start(r.DataDir, req.Year, req.Day, solvetime.Run, "", r.Clock.Now())

	samples, err := r.Inputs.Samples(req.Year, req.Day)
	if err != nil {
		return out, err
	}
	var main []inputs.Entry
	if !req.SamplesOnly {
		if len(req.Inputs) > 0 {
			for _, id := range req.Inputs {
				e, err := r.Inputs.Find(req.Year, req.Day, id)
				if err != nil {
					return out, err
				}
				main = append(main, e)
			}
		} else {
			e, ok, err := r.Inputs.Personal(req.Year, req.Day)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, ErrNoInput
			}
			main = append(main, e)
		}
	}

	commit, dirty := gitState(c.Dir)
	// Hashed before the build copies the repo: a save after this point is a
	// newer version, and the watcher cancels this run for it.
	code := repofiles.ContractDayHash(c, req.Day)
	b := &batch{r: r, req: req, c: c, commit: commit, dirty: dirty, code: code, built: map[string]*executor.Result{}}
	defer b.harness.Close()

	for _, s := range samples {
		exp := s.Answers.Part(req.Part)
		if exp == nil {
			continue
		}
		if ctx.Err() != nil {
			return out, ErrCancelled
		}
		rec := b.run(ctx, s)
		if ctx.Err() != nil {
			return out, r.cancelled(ctx, rec)
		}
		rec.Gate = exp.Provenance == inputs.Confirmed
		if err := r.Runs.Append(rec); err != nil {
			return out, err
		}
		r.recorded(rec)
		out.Samples = append(out.Samples, rec)
		ok := rec.Verdict == runs.Correct
		switch {
		case !ok && rec.Gate:
			out.Blocked = true
		case !ok:
			out.Unconfirmed++
		}
		r.progress("%s part %d: %s %s\n", runs.Label("sample "+s.Short(), rec.Params), req.Part, rec.Verdict, describe(rec))
	}
	if out.Blocked {
		return out, nil
	}
	for _, e := range main {
		if ctx.Err() != nil {
			return out, ErrCancelled
		}
		rec := b.run(ctx, e)
		if ctx.Err() != nil {
			return out, r.cancelled(ctx, rec)
		}
		if err := r.Runs.Append(rec); err != nil {
			return out, err
		}
		r.recorded(rec)
		out.Main = append(out.Main, rec)
	}
	return out, nil
}

// cancelled records a run its context interrupted (runs.MarkCancelled),
// says so in the journal and the progress, and returns ErrCancelled (or
// the error recording it gave).
func (r *Runner) cancelled(ctx context.Context, rec runs.Record) error {
	rec = rec.MarkCancelled(ctx)
	if err := r.Runs.Append(rec); err != nil {
		return err
	}
	r.recorded(rec)
	if r.Log != nil {
		r.Log.Info("run cancelled: "+rec.Reason, "year", rec.Year, "day", rec.Day, "part", rec.Part, "run", rec.ID, "verdict", rec.Verdict)
	}
	r.progress("part %d: %s (%s)\n", rec.Part, rec.Verdict, rec.Reason)
	return ErrCancelled
}

func (r *Runner) recorded(rec runs.Record) {
	if r.Recorded != nil {
		r.Recorded(rec)
	}
}

func describe(rec runs.Record) string {
	switch rec.Verdict {
	case runs.Correct:
		return fmt.Sprintf("(%s)", rec.Answer)
	case runs.Wrong:
		return fmt.Sprintf("(got %q, want %q)", rec.Answer, rec.Expected)
	case runs.Failed, runs.TimedOut, runs.Cancelled:
		return "(" + rec.Reason + ")"
	}
	return ""
}

type batch struct {
	r      *Runner
	req    Request
	c      *contract.Contract
	commit string
	dirty  bool
	code   string
	built  map[string]*executor.Result
	// harness prepares timing-harness builds (aoc.toml timing = "harness").
	harness harness.Session
	// prof makes the batch's runs profile runs (aoc profile).
	prof *profileJob
}

func (b *batch) timeout() time.Duration {
	if b.r.Timeout > 0 {
		return b.r.Timeout
	}
	return 10 * time.Minute
}

// run executes one input and stamps the record with its finish time.
func (b *batch) run(ctx context.Context, e inputs.Entry) runs.Record {
	rec := b.execute(ctx, e)
	rec.At = b.r.Clock.Now().UTC()
	return rec
}

// execute runs one input. The result is named: the deferred close of the
// output recording marks it.
func (b *batch) execute(ctx context.Context, e inputs.Entry) (rec runs.Record) {
	rec = runs.Record{
		ID: newID(), Year: b.req.Year, Day: b.req.Day, Part: b.req.Part, Solution: solutionField(b.req.Solution),
		Input: e.ID, InputKind: e.Answers.Kind, Personal: e.Answers.Personal,
		Mode: b.r.Exec.Name(), Repo: b.c.Dir, Form: string(b.c.Form), Commit: b.commit, Dirty: b.dirty,
		Code: b.code, Trigger: b.req.Trigger, Variant: contract.ModeFor(b.req.Mode, e.Answers.Kind == inputs.KindSample),
		MeasurementVersion: runs.MeasurementVersion, ToolVersion: version.Version,
	}
	if e.Answers.Kind == inputs.KindSample {
		// The part's params (AOC_PARAM_*), recorded with the run: its result
		// counts for these only (runs.ParamsStale). Real inputs have none.
		if exp := e.Answers.Part(b.req.Part); exp != nil && len(exp.Params) > 0 {
			rec.Params = maps.Clone(exp.Params)
		}
	}
	inputArg := e.InputPath()
	if g, ok := b.r.Exec.(executor.GuestPaths); ok {
		inputArg = g.GuestInput()
	}
	// mode is what build and run get (AOC_MODE, {tags}): a profile run is
	// the speed build, recorded as its own variant.
	mode := rec.Variant
	if b.prof != nil {
		mode, rec.Variant = contract.ModeSpeed, runs.VariantProfile
		b.prof.stamp(&rec)
	}
	plan, err := b.c.Resolve(b.req.Day, b.req.Part, b.req.Solution, inputArg, mode)
	rec.Executor = plan.Executor
	if err != nil {
		rec.Verdict, rec.Reason = runs.Failed, err.Error()
		return rec
	}
	var where harness.Where
	if w, ok := b.r.Exec.(executor.Workspace); ok {
		where.Guest = w.WorkDir()
	}
	var hp harness.Applied
	timingNote := ""
	if b.prof != nil {
		if hp, err = b.harness.ApplyProfile(b.c, plan, b.req.Day, b.req.Part, b.req.Solution, inputArg, where, b.prof.opts); err != nil {
			rec.Verdict, rec.Reason = runs.Failed, err.Error()
			return rec
		}
	} else {
		hp = b.harness.Apply(b.c, plan, b.req.Day, b.req.Part, b.req.Solution, rec.Variant, inputArg, where)
		timingNote = hp.Note
		if plan.Timing == contract.TimingHarness && contract.RunMode(rec.Variant) != contract.ModeSpeed {
			// Expected, not a failure: the views mark it quietly (DebugTimingNote).
			timingNote = contract.RunMode(rec.Variant) + runs.DebugTimingNote
		}
	}
	userBuild := plan.Build
	plan = hp.Plan
	if !b.r.Exec.Supports(plan.Executor) {
		rec.Verdict, rec.Reason = runs.Failed, fmt.Sprintf("no executor for %q", plan.Executor)
		return rec
	}
	out, done := b.output(&rec)
	more := false // a VM sent only part of a stream
	defer func() { done(more) }()
	if plan.Build != "" {
		res, ok := b.built[plan.BuildKey]
		if !ok {
			if b.prof != nil {
				b.r.progress("build (profile): %s, then the profile harness, go tool pprof and the -m=2 rebuild\n", orNone(userBuild))
			} else {
				b.r.progress("build (%s): %s\n", rec.Variant, plan.Build)
			}
			var buildOut executor.OutputFunc
			if out != nil {
				buildOut = func(_ executor.Stream, at time.Duration, p []byte) { out(0, at, p) }
			}
			r := b.r.Exec.Run(ctx, executor.Spec{Executor: plan.Executor, Dir: b.c.Dir, Command: plan.Build, Timeout: b.timeout(),
				Phase: "build", BuildKey: plan.BuildKey, Output: buildOut, Mode: mode, Aux: hp.Aux})
			res = &r
			b.built[plan.BuildKey] = res
		}
		rec.Metrics.BuildNS = runs.I64(int64(res.Wall))
		if res.Err != nil {
			rec.Verdict, rec.Reason = runs.Failed, "build error: "+errText(*res)
			return rec
		}
		if hp.Active && strings.Contains(string(res.Stderr), harness.BuildFailed) {
			timingNote = "timing harness: it did not build (see the build output); timed as a process"
		}
	}
	token := ""
	if hp.Active && b.prof == nil {
		token = report.NewToken()
	}
	files := ""
	if !b.r.NoRecord && b.r.DataDir != "" {
		files = runs.FilesDir(b.r.DataDir, rec.Year, rec.Day, rec.ID)
	}
	res := b.r.Exec.Run(ctx, executor.Spec{Executor: plan.Executor, Dir: b.c.Dir, Command: plan.Run, Timeout: b.timeout(),
		Phase: "run", BuildKey: plan.BuildKey, Input: e.InputPath(), Output: out, Files: files, Mode: mode, Report: token,
		InputKind: rec.InputKind, Params: rec.Params})
	rec.Files, rec.FilesCut, more = res.Files, res.Dropped.Files > 0, res.OutputCut
	if d := res.Dropped; d.Files > 0 {
		rec.FilesDropped = &runs.FilesDropped{Files: d.Files, Bytes: d.Bytes, Why: d.Why}
	}
	if files != "" && res.Files == 0 {
		os.RemoveAll(files) // nothing written: no empty directory left behind
	}
	m := &rec.Metrics
	// The process's own wall time when the executor measured it (VM runs,
	// as benchmarks record it), not the host-side round trip; the host's
	// wall time otherwise (native).
	wall := res.ProcWall
	if wall <= 0 {
		wall = res.Wall
	}
	m.WallNS, m.UserNS, m.SysNS = runs.I64(int64(wall)), runs.I64(int64(res.User)), runs.I64(int64(res.Sys))
	if res.PeakRSS > 0 {
		m.PeakRSS = runs.I64(res.PeakRSS)
	}
	if res.HasSelf {
		m.SelfNS = runs.I64(int64(res.Self))
	}
	if res.Instructions != nil {
		m.Instructions = runs.I64(*res.Instructions)
	}
	switch {
	case res.HasSolve:
		m.SolveNS = runs.I64(int64(res.Solve))
		rec.Timing = runs.TimingHarness
		rec.MeasurementVersion = runs.Measurement(rec.Timing)
	case b.prof == nil && (hp.Active || timingNote != ""):
		rec.Timing = runs.TimingProcess
		switch {
		case timingNote != "":
		case res.SolveNote != "":
			timingNote = res.SolveNote
		case res.Err != nil:
			timingNote = "timing harness: the run did not finish; no solve time"
		default:
			timingNote = "timing harness: the run reported no solve time; timed as a process"
		}
		rec.TimingNote = timingNote
	}
	rec.Bench = res.Bench
	switch {
	case res.TimedOut:
		rec.Verdict, rec.Reason = runs.TimedOut, fmt.Sprintf("time limit %s", b.timeout())
		return rec
	case res.Err != nil:
		rec.Verdict, rec.Reason = runs.Failed, errText(res)
		return rec
	}
	rec.Answer = executor.Answer(res.Stdout)
	if rec.Answer == "" {
		rec.Verdict, rec.Reason = runs.Failed, "no answer on stdout"
		return rec
	}
	rec.Verdict, rec.Expected, rec.ExpectedProvenance = runs.Judge(rec.Answer, e.Answers, b.req.Part)
	if b.prof != nil {
		b.prof.finish(b, &rec, files)
	}
	return rec
}

// output is the sink for a run's output (build output arrives as stream
// 0): recorded next to the runs log and passed to Live. done closes the
// recording, marks the record when there is one, and records what was
// printed, kept or not (more: the executor saw only part of it).
func (b *batch) output(rec *runs.Record) (executor.OutputFunc, func(more bool)) {
	var live executor.OutputFunc
	if b.r.Live != nil {
		live = b.r.Live(*rec)
	}
	var recd *runs.Recorder
	if !b.r.NoRecord && b.r.DataDir != "" {
		recd = runs.NewRecorder(b.r.DataDir, rec.Year, rec.Day, rec.ID, b.r.OutputMax)
	}
	if live == nil && recd == nil {
		return nil, func(bool) {}
	}
	out := func(s executor.Stream, at time.Duration, p []byte) {
		if recd != nil {
			stream := runs.StreamBuild
			switch s {
			case executor.Stdout:
				stream = runs.StreamOut
			case executor.Stderr:
				stream = runs.StreamErr
			}
			recd.Write(stream, at, p)
		}
		if live != nil {
			live(s, at, p)
		}
	}
	return out, func(more bool) {
		if recd != nil {
			if ok, _ := recd.Close(); ok {
				rec.Output = true
			}
			if rec.Printed = recd.Printed(); rec.Printed != nil {
				rec.Printed.More = more
			}
		}
	}
}

func errText(r executor.Result) string {
	msg := r.Err.Error()
	if tail := lastLines(string(r.Stderr), 3); tail != "" {
		msg += ": " + tail
	}
	return msg
}

func lastLines(s string, n int) string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), `{"aoc_timing_ns"`) {
			continue // aoc's own timing line, not a reason
		}
		lines = append(lines, l)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

func gitState(dir string) (commit string, dirty bool) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", false
	}
	commit = strings.TrimSpace(string(out))
	st, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	return commit, err == nil && len(strings.TrimSpace(string(st))) > 0
}

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
}

// solutionField is the record's solution: empty for main.
func solutionField(s string) string {
	if s == contract.Main {
		return ""
	}
	return s
}
