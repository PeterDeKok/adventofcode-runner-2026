package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// Defaults (owner's decision): 10 measured runs, each after 2 warmup calls
// in its own VM; the median ranks, the raw samples are kept.
const (
	DefaultWarmups = 2
	DefaultReps    = 10
)

// Protocol is the benchmark protocol's version, part of every cache key:
// changing how a benchmark runs bumps it, so results measured the older way
// are measured again (and shown as an older method until then).
//
//   - 1 (results without a protocol): every round (qualifying, each warmup,
//     each measured run) booted its own run VM, so warmups warmed nothing
//     in the VM that measured.
//   - 2 (owner's decision, 9 Dec 2026): each measured run boots one fresh
//     run VM, makes the warmup calls in it and then the measured call, each
//     in a fresh workspace.
const Protocol = 2

// Machine runs phases in VMs: vm.Executor in production (see VMMachine);
// tests substitute their own. Teammates' code never runs natively.
type Machine interface {
	Supports(executor string) bool
	GuestInput() string
	// Build runs a build phase (in a build VM).
	Build(ctx context.Context, s executor.Spec) executor.Result
	// StartRun boots a run VM with that build's workspace.
	StartRun(ctx context.Context, s executor.Spec) (Session, error)
	// Version identifies the executor's kernel and image (cache key).
	Version(executor string) string
	// Gate reports whether timings here are canonical, and why not.
	Gate() (ok bool, why string)
}

// Session is a run VM for several fresh runs.
type Session interface {
	Run(ctx context.Context, o vm.RunOptions) (executor.Result, error)
	Close() error
}

// Engine runs benchmark jobs.
type Engine struct {
	Stats     *team.Repo   // the team's stats repo
	Inputs    inputs.Store // inputs with proven answers
	Machine   Machine      //
	MachineID string       // fingerprint: bench/<MachineID>/
	Profile   string       // VM profile label (cache key)
	ReposRoot string       // member checkouts: <cache>/bench/repos
	GitEnv    []string     // environment for git (nil: process environment)
	Calendar  calendar.Calendar
	Clock     clock.Clock
	Log       io.Writer
	Warmups   int
	Reps      int
	Rand      *rand.Rand
	// BuildTimeout bounds each build (default 10 minutes).
	BuildTimeout time.Duration
	// Mode, when set, switches benchmark mode on while jobs run.
	Mode Mode
	// LocalRoot is the data dir: results of your own benchmarks go to
	// bench/mine/ there.
	LocalRoot string
	// OnProgress, when set, is told where the running job is: when it
	// starts, at each phase and after every round of runs.
	OnProgress func(Progress)
	// Turn, when set, is asked before each job (Work): it returns once a
	// job may run (the daemon's command slot) with the function that gives
	// the turn back after the job, or the context's error.
	Turn func(ctx context.Context) (release func(), err error)
	// Waiting, when set, reports whether interactive work waits for the
	// turn: benchmark mode goes off before the turn is given back to it.
	Waiting func() bool

	job string // the job Do runs (for OnProgress)
	// hs prepares the timing harness's builds for the job Do runs.
	hs *harness.Session
}

// ErrDeferred means a scheduled job waits: the benchmark gate failed.
var ErrDeferred = errors.New("benchmark gate failed")

func (e *Engine) logf(format string, args ...any) {
	if e.Log != nil {
		fmt.Fprintf(e.Log, format, args...)
	}
}

func (e *Engine) defaults() {
	if e.Warmups < 0 {
		e.Warmups = 0
	}
	if e.Reps <= 0 {
		e.Reps = DefaultReps
	}
	if e.Rand == nil {
		e.Rand = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	if e.Clock == nil {
		e.Clock = clock.Real{}
	}
	if e.BuildTimeout <= 0 {
		e.BuildTimeout = 10 * time.Minute
	}
}

// Key is an entry's cache key. It includes the benchmark protocol, so
// results of an older protocol are measured again. The solution joins the
// key only when it is not main.
func Key(commit, executorVersion, input string, part int, profile string, measurement int, solution string) string {
	parts := []string{commit, executorVersion, input, strconv.Itoa(part), profile, strconv.Itoa(measurement), "protocol=" + strconv.Itoa(Protocol)}
	if solution != "" && solution != contract.Main {
		parts = append(parts, "solution="+solution)
	}
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:12])
}

// entry is one member × day × part × input.
type entry struct {
	member   team.Member
	day      int
	part     int
	solution string // the member's bench pin ("" or main: main)
	input    inputs.Entry
	expected inputs.Answers
	key      string
	plan     contract.Plan
	// harness: the plan builds and runs the timing harness (aoc.toml
	// timing = "harness"); timingNote says why not when it was asked for.
	harness    bool
	timingNote string
	exeVer     string
	recipe     string // hash of the executor recipe the image was built from
	commit     string // of the code that runs

	verdict    string
	unverified bool // no proven answer: measured, judged unverified
	reason     string
	walls      []int64
	solves     []int64 // the harness's solve times of the measured runs
	peak       int64
	live       bool // still being measured
	calls      int  // calls made so far (the qualifying run, warmups, measured runs)
	// answers is what each run printed, every call (the qualifying run
	// and the warmups too): one benchmark runs the code a dozen times, so
	// it is the cheapest place to see code that does not always give the
	// same answer. Kept in your local log only, never in the stats repo.
	answers []string
}

// unit is the entries that share one build (one run VM per round).
type unit struct {
	member   team.Member
	dir      string
	plan     contract.Plan
	entries  []*entry
	buildErr string
	// harness: the build makes the timing harness (aux its files) and
	// runs get a report channel.
	harness bool
	aux     map[string][]byte
}

// withHarness is a plan with the timing harness when the contract asks for
// it and the solution can have it (package harness).
func (e *Engine) withHarness(c *contract.Contract, plan contract.Plan, day, part int, sol string) harness.Applied {
	var w harness.Where
	if ws, ok := e.Machine.(executor.Workspace); ok {
		w.Guest = ws.WorkDir()
	}
	if e.hs == nil {
		e.hs = &harness.Session{}
	}
	return e.hs.Apply(c, plan, day, part, sol, contract.ModeSpeed, e.Machine.GuestInput(), w)
}

// timing is how the entry was timed: harness when every measured run
// reported a solve time, else process.
func (en *entry) timing() string {
	if en.harness && len(en.solves) > 0 && len(en.solves) == len(en.walls) {
		return runs.TimingHarness
	}
	return runs.TimingProcess
}

// headline is the entry's measured times as shown: the solve times when
// the harness measured every run, else the process times.
func (en *entry) headline() []int64 {
	if en.timing() == runs.TimingHarness {
		return en.solves
	}
	return en.walls
}

// recordedTiming is the timing a result records: harness, process when
// the harness was asked for but not used (with timingNote), else "".
func (en *entry) recordedTiming() (string, string) {
	switch {
	case en.timing() == runs.TimingHarness:
		return runs.TimingHarness, ""
	case en.harness && en.timingNote == "" && len(en.walls) > 0:
		return runs.TimingProcess, "timing harness: the runs reported no solve time; timed as a process"
	case en.harness || en.timingNote != "":
		return runs.TimingProcess, en.timingNote
	}
	return "", ""
}

// Do runs one job. A scheduled job whose gate fails returns ErrDeferred.
func (e *Engine) Do(ctx context.Context, j Job) (Summary, error) {
	e.defaults()
	e.job = j.ID
	e.hs = &harness.Session{}
	defer e.hs.Close()
	if j.Mine != nil {
		return e.doMine(ctx, j)
	}
	sum := Summary{Verdicts: map[string]int{}}
	okGate, why := e.Machine.Gate()
	sum.Bench = "canonical"
	if !okGate {
		if j.Trigger != TriggerManual {
			return sum, fmt.Errorf("%w: %s", ErrDeferred, why)
		}
		sum.Bench = "non-canonical: " + why
	}
	if _, err := e.Stats.Sync(ctx); err != nil {
		return sum, fmt.Errorf("stats repo: %w", err)
	}
	f, err := team.ReadFile(e.Stats.Dir())
	if err != nil {
		return sum, fmt.Errorf("stats repo: team.toml: %w", err)
	}
	units, err := e.plan(ctx, j, f, &sum)
	if err != nil {
		return sum, err
	}
	var all []*entry
	for _, u := range units {
		all = append(all, u.entries...)
	}
	sum.Ran = len(all)
	if len(all) == 0 {
		e.logf("nothing to run: %d entries, all with results\n", sum.Entries)
		return sum, nil
	}
	e.logf("%d entries to run (%d already have results)\n", len(all), sum.Cached)
	if err := e.build(ctx, units); err != nil {
		return sum, err
	}
	if err := e.measure(ctx, units, f.Limit(j.Year)); err != nil {
		return sum, err
	}
	for _, en := range all {
		sum.Verdicts[en.verdict]++
	}
	commit, pushed, err := e.publish(ctx, j, all, sum.Bench)
	sum.Commit, sum.Pushed = commit, pushed
	return sum, err
}

// plan lists the entries in scope that have no result yet.
func (e *Engine) plan(ctx context.Context, j Job, f team.File, sum *Summary) ([]*unit, error) {
	dir := e.Stats.Dir()
	snap, haveSnap, err := team.ReadSnapshot(dir, j.Year)
	if err != nil {
		return nil, err
	}
	board := map[int]team.BoardMember{}
	for _, m := range snap.Members {
		board[m.AocID] = m
	}
	existing, _, err := team.ReadBench(dir, e.MachineID, j.Year)
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, days := range existing {
		for _, bd := range days {
			for _, r := range bd.Results {
				if r.Key != "" {
					done[r.Key] = true
				}
			}
		}
	}
	days := j.Days
	if len(days) == 0 {
		for d := 1; d <= e.Calendar.DaysIn(j.Year); d++ {
			if calendar.Unlocked(j.Year, d, e.Clock.Now()) {
				days = append(days, d)
			}
		}
	}
	members := f.Members
	if len(j.Members) > 0 {
		members = nil
		for _, h := range j.Members {
			found := false
			for _, m := range f.Members {
				if m.Handle == h {
					members, found = append(members, m), true
				}
			}
			if !found {
				return nil, fmt.Errorf("no member %q in team.toml", h)
			}
		}
	}
	var units []*unit
	for _, m := range members {
		if m.Repo == "" {
			sum.Skipped = append(sum.Skipped, m.Handle+": no repo in team.toml")
			continue
		}
		co, commit, err := e.checkout(ctx, m)
		if err != nil {
			sum.Skipped = append(sum.Skipped, m.Handle+": "+err.Error())
			continue
		}
		c, err := loadContract(co)
		if err != nil {
			sum.Skipped = append(sum.Skipped, m.Handle+": "+err.Error())
			continue
		}
		byBuild := map[string]*unit{}
		for _, day := range days {
			for part := 1; part <= 2; part++ {
				// Only parts the member solved, when the leaderboard says.
				if bm, ok := board[m.AocID]; haveSnap && m.AocID != 0 && ok {
					if _, solved := bm.Days[strconv.Itoa(day)][strconv.Itoa(part)]; !solved {
						continue
					}
				}
				ins, err := e.provenInputs(j.Year, day, part, f.AttestedCount())
				if err != nil {
					return nil, err
				}
				if len(ins) == 0 {
					continue
				}
				sol, perr := c.BenchSolution(day)
				var plan contract.Plan
				if perr == nil {
					plan, perr = c.Resolve(day, part, sol, e.Machine.GuestInput(), contract.ModeSpeed)
				}
				var hp harness.Applied
				if perr == nil {
					hp = e.withHarness(c, plan, day, part, sol)
					plan = hp.Plan
				}
				timing := runs.TimingProcess
				if hp.Active {
					timing = runs.TimingHarness
				}
				exeVer := ""
				if perr == nil {
					exeVer = e.Machine.Version(plan.Executor)
				}
				recipe := recipeOf(e.Machine, plan.Executor)
				for _, in := range ins {
					sum.Entries++
					en := &entry{member: m, day: day, part: part, solution: sol, input: in, expected: in.Answers, plan: plan, exeVer: exeVer, recipe: recipe,
						commit: commit, key: Key(commit, exeVer, in.ID, part, e.Profile, runs.Measurement(timing), sol),
						harness: hp.Active, timingNote: hp.Note}
					if !j.Force && done[en.key] {
						sum.Cached++
						continue
					}
					switch {
					case perr != nil:
						en.verdict, en.reason = runs.Failed, "no run command for this day"
						if errors.Is(perr, contract.ErrSameAsMain) {
							en.reason = "bench solution has main's commands"
						} else if strings.Contains(perr.Error(), "bench =") {
							en.reason = "bench pin is not a declared solution"
						}
					case !e.Machine.Supports(plan.Executor):
						en.verdict, en.reason = runs.Failed, "no executor for "+safeName(plan.Executor)
					default:
						en.live = true
					}
					bk := "\x00" + plan.BuildKey + "\x00" + plan.Executor
					if perr != nil || !en.live {
						bk = fmt.Sprintf("failed-%d-%d-%s", day, part, sol)
					}
					u := byBuild[bk]
					if u == nil {
						u = &unit{member: m, dir: co, plan: plan, harness: hp.Active, aux: hp.Aux}
						byBuild[bk] = u
						units = append(units, u)
					}
					u.entries = append(u.entries, en)
				}
			}
		}
	}
	return units, nil
}

// provenInputs lists the inputs of a day with a proven answer for the part.
func (e *Engine) provenInputs(year, day, part int, attested bool) ([]inputs.Entry, error) {
	es, errs := e.Inputs.List(year, day)
	if len(errs) > 0 {
		e.logf("inputs %d day %d: %v\n", year, day, errs[0])
	}
	var out []inputs.Entry
	for _, en := range es {
		if en.Answers.Kind != inputs.KindInput {
			continue
		}
		a := en.Answers.Part(part)
		if a == nil || !a.Proven() || (a.Provenance == inputs.Attested && !attested) {
			continue
		}
		out = append(out, en)
	}
	return out, nil
}

// checkout clones or updates a member's repo and returns its directory and
// pinned commit. Untrusted content: hooks are off, symlinks are checked out
// as plain files, and git never prompts.
func (e *Engine) checkout(ctx context.Context, m team.Member) (string, string, error) {
	r := &team.Repo{URL: m.Repo, Root: filepath.Join(e.ReposRoot, m.Handle), Env: e.GitEnv, Untrusted: true, Clock: e.Clock}
	st, err := r.Sync(ctx)
	if err != nil {
		return "", "", fmt.Errorf("cannot fetch the repo (%s)", strings.ReplaceAll(st.State, "_", " "))
	}
	return r.Dir(), st.Head, nil
}

// loadContract reads a member's contract from the checkout root only, and
// refuses contract files that are links (they could point at host files).
func loadContract(dir string) (*contract.Contract, error) {
	for _, n := range []string{"aoc.toml", "Makefile"} {
		if st, err := os.Lstat(filepath.Join(dir, n)); err == nil && !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", n)
		}
	}
	c, err := contract.Load(dir)
	if err == nil {
		c.NoLinks = true
	}
	if err != nil {
		if errors.Is(err, contract.ErrNoContract) {
			return nil, errors.New("no aoc.toml or Makefile")
		}
		return nil, errors.New("aoc.toml or Makefile does not parse")
	}
	return c, nil
}

var safeNameRe = regexp.MustCompile(`[^a-z0-9._-]`)

func safeName(s string) string {
	s = safeNameRe.ReplaceAllString(strings.ToLower(s), "")
	if len(s) > 20 {
		s = s[:20]
	}
	if s == "" {
		return "(unnamed)"
	}
	return strconv.Quote(s)
}

// build runs each unit's build once, in a build VM.
func (e *Engine) build(ctx context.Context, units []*unit) error {
	total := 0
	for _, u := range units {
		if u.plan.Build != "" && anyLive(u.entries) {
			total++
		}
	}
	done := 0
	for _, u := range units {
		if u.plan.Build == "" || !anyLive(u.entries) {
			continue
		}
		e.progress(Progress{Phase: PhaseBuilding, Done: done, Total: total})
		done++
		e.logf("build %s day %d: %s\n", u.member.Handle, u.entries[0].day, u.plan.Build)
		res := e.Machine.Build(ctx, executor.Spec{Executor: u.plan.Executor, Dir: u.dir, Command: u.plan.Build,
			Timeout: e.BuildTimeout, Phase: "build", BuildKey: u.plan.BuildKey, Mode: contract.ModeSpeed, Aux: u.aux})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if u.harness && res.Err == nil && strings.Contains(string(res.Stderr), harness.BuildFailed) {
			// The solution's own binary runs: timed as a process.
			u.harness = false
			for _, en := range u.entries {
				en.harness, en.timingNote = false, "timing harness: it did not build; timed as a process"
			}
		}
		if res.Err != nil {
			reason := "build failed"
			if res.TimedOut {
				reason = "build timed out"
			} else if res.ExitCode > 0 {
				reason = fmt.Sprintf("build failed (exit %d)", res.ExitCode)
			}
			for _, en := range u.entries {
				if en.live {
					en.verdict, en.reason, en.live = runs.Failed, reason, false
				}
			}
		}
	}
	return nil
}

func anyLive(es []*entry) bool {
	for _, en := range es {
		if en.live {
			return true
		}
	}
	return false
}

// measure runs the qualifying round (one run VM per build, every entry
// once), then the measured rounds: in each, every entry gets its own fresh
// run VM, with the warmup calls and then the measured call in it. Units, and
// entries within a unit, go in randomized order every round.
func (e *Engine) measure(ctx context.Context, units []*unit, limit time.Duration) error {
	var all []*entry
	for _, u := range units {
		all = append(all, u.entries...)
	}
	shuffled := func() []*unit {
		order := append([]*unit(nil), units...)
		e.Rand.Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })
		return order
	}
	e.progress(e.roundProgress(0, all))
	for _, u := range shuffled() {
		if !anyLive(u.entries) {
			continue
		}
		if err := e.qualify(ctx, u, limit); err != nil {
			return err
		}
	}
	e.logf("qualifying round done\n")
	for round := 1; round <= e.Reps; round++ {
		e.progress(e.roundProgress(round, all))
		for _, u := range shuffled() {
			es := append([]*entry(nil), u.entries...)
			e.Rand.Shuffle(len(es), func(a, b int) { es[a], es[b] = es[b], es[a] })
			for _, en := range es {
				if !en.live {
					continue
				}
				if err := e.measured(ctx, u, en, limit); err != nil {
					return err
				}
			}
		}
		e.logf("measured round %d of %d done\n", round, e.Reps)
	}
	e.progress(e.roundProgress(e.Reps+1, all))
	for _, u := range units {
		for _, en := range u.entries {
			if en.live {
				en.verdict, en.live = runs.Correct, false
				if en.unverified {
					en.verdict = runs.Unverified
				}
			}
		}
	}
	return nil
}

// roundProgress is the progress before round: 0 qualifies, 1..Reps are the
// measured rounds (their warmups included), Reps+1 is all done.
func (e *Engine) roundProgress(round int, all []*entry) Progress {
	p := Progress{Phase: PhaseQualifying, Done: 0, Total: 1}
	if round > 0 {
		p = Progress{Phase: PhaseMeasuring, Done: round - 1, Total: e.Reps}
	}
	var measured []*entry
	for _, en := range all {
		if en.live || len(en.walls) > 0 {
			measured = append(measured, en)
		}
	}
	if len(measured) == 1 {
		p.SoFarNS = team.Median(measured[0].headline())
	}
	return p
}

// startRun boots a run VM for the unit. When it cannot, the entries (en, or
// every live one of the unit when en is nil) fail with "VM error" and the
// session is nil; the error is only the job's cancellation.
func (e *Engine) startRun(ctx context.Context, u *unit, en *entry) (Session, error) {
	s, err := e.Machine.StartRun(ctx, executor.Spec{Executor: u.plan.Executor, Dir: u.dir, BuildKey: u.plan.BuildKey, Mode: contract.ModeSpeed})
	if err == nil {
		return s, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	e.logf("%s day %d: run VM: %v\n", u.member.Handle, u.entries[0].day, err)
	for _, x := range u.entries {
		if x.live && (en == nil || x == en) {
			x.verdict, x.reason, x.live = runs.Failed, "VM error", false
		}
	}
	return nil, nil
}

// qualify is the qualifying round of a unit: one run VM, every live entry
// once, judged before any timing.
func (e *Engine) qualify(ctx context.Context, u *unit, limit time.Duration) error {
	s, err := e.startRun(ctx, u, nil)
	if s == nil {
		return err
	}
	defer s.Close()
	es := append([]*entry(nil), u.entries...)
	e.Rand.Shuffle(len(es), func(a, b int) { es[a], es[b] = es[b], es[a] })
	for _, en := range es {
		if !en.live {
			continue
		}
		if _, _, err := e.call(ctx, s, u, en, limit); err != nil {
			return err
		}
	}
	return nil
}

// measured is one measured round of an entry: a fresh run VM, the warmup
// calls in it, then the measured call, whose times are kept.
func (e *Engine) measured(ctx context.Context, u *unit, en *entry, limit time.Duration) error {
	s, err := e.startRun(ctx, u, en)
	if s == nil {
		return err
	}
	defer s.Close()
	for w := 0; w < e.Warmups; w++ {
		if _, ok, err := e.call(ctx, s, u, en, limit); err != nil || !ok {
			return err
		}
	}
	res, ok, err := e.call(ctx, s, u, en, limit)
	if err != nil || !ok {
		return err
	}
	w := res.ProcWall
	if w <= 0 {
		w = res.Wall
	}
	en.walls = append(en.walls, int64(w))
	if res.HasSolve {
		en.solves = append(en.solves, int64(res.Solve))
	}
	en.peak = max(en.peak, res.PeakRSS)
	return nil
}

// call makes one call of an entry in a run VM, in a fresh workspace, and
// judges it: ok is false when the entry stopped (its verdict says why).
func (e *Engine) call(ctx context.Context, s Session, u *unit, en *entry, limit time.Duration) (executor.Result, bool, error) {
	plan, err := mustResolve(en)
	if err != nil {
		en.verdict, en.reason, en.live = runs.Failed, "no run command for this day", false
		return executor.Result{}, false, nil
	}
	token := ""
	if u.harness {
		token = report.NewToken()
	}
	en.calls++
	res, err := s.Run(ctx, vm.RunOptions{Command: plan.Run, Input: en.input.InputPath(), Timeout: limit, Fresh: true, Report: token})
	if ctx.Err() != nil {
		return res, false, ctx.Err()
	}
	if res.SolveNote != "" && en.timingNote == "" {
		en.timingNote = res.SolveNote // the VM's agent does not report solve times
	}
	verdict, reason := judge(res, err, en, limit)
	if verdict != runs.Failed && verdict != runs.TimedOut {
		en.answers = append(en.answers, executor.Answer(res.Stdout))
	}
	if verdict == runs.Unverified {
		verdict, en.unverified = runs.Correct, true // nothing to judge against: keep measuring
	}
	if verdict != runs.Correct {
		if en.calls > 1 {
			reason = fmt.Sprintf("run %d: %s", en.calls, reason)
		}
		en.verdict, en.reason, en.live = verdict, reason, false
		return res, false, nil
	}
	return res, true, nil
}

// mustResolve returns the entry's plan (resolved at planning time).
func mustResolve(en *entry) (contract.Plan, error) {
	if en.plan.Run == "" {
		return en.plan, errors.New("no run command")
	}
	return en.plan, nil
}

// judge classifies a run. Reasons come from a fixed vocabulary: solution
// output and answers never reach the stats repo.
func judge(res executor.Result, err error, en *entry, limit time.Duration) (string, string) {
	switch {
	case err != nil:
		return runs.Failed, "VM error"
	case res.TimedOut:
		return runs.TimedOut, "time limit " + limit.String()
	case errors.Is(res.Err, executor.ErrStdoutLimit):
		return runs.Failed, "printed too much"
	case res.Err != nil:
		if res.ExitCode > 0 {
			return runs.Failed, fmt.Sprintf("exited with status %d", res.ExitCode)
		}
		return runs.Failed, "did not exit cleanly"
	}
	ans := executor.Answer(res.Stdout)
	if ans == "" {
		return runs.Failed, "no answer on stdout"
	}
	v, _, _ := runs.Judge(ans, en.expected, en.part)
	switch v {
	case runs.Correct:
		return runs.Correct, ""
	case runs.Wrong:
		return runs.Wrong, "wrong answer"
	}
	return v, ""
}

// publish writes the results into the stats repo, commits them (unsigned,
// as the poller: jobs run unattended) and pushes, redoing it once on top of
// a newer remote.
func (e *Engine) publish(ctx context.Context, j Job, all []*entry, label string) (string, bool, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			if _, err := e.Stats.Sync(ctx); err != nil {
				return "", false, err
			}
		}
		paths, err := e.write(j.Year, all, label)
		if err != nil {
			return "", false, err
		}
		dir := e.Stats.Dir()
		if _, err := e.Stats.Git(ctx, dir, append([]string{"add", "--"}, paths...)...); err != nil {
			return "", false, err
		}
		if out, _ := e.Stats.Git(ctx, dir, "status", "--porcelain", "--", "bench"); strings.TrimSpace(out) == "" {
			return "", false, nil // nothing changed
		}
		msg := fmt.Sprintf("bench %d on %s: %d entries (%s)\n\nWritten by `aoc bench` (job %s, %s).", j.Year, e.MachineID, len(all), label, j.ID, j.Trigger)
		if _, err := e.Stats.Git(ctx, dir, append([]string{"-c", "commit.gpgsign=false", "commit", "--quiet", "--no-verify", "-m", msg, "--"}, paths...)...); err != nil {
			return "", false, err
		}
		commit, err := e.Stats.Git(ctx, dir, "rev-parse", "HEAD")
		if err != nil {
			return "", false, err
		}
		if j.NoPush {
			return commit, false, nil
		}
		if lastErr = e.Stats.Push(ctx); lastErr == nil {
			return commit, true, nil
		}
	}
	return "", false, fmt.Errorf("pushing results: %w", lastErr)
}

// write merges the entries into bench/<machine>/<year>/<member>/dDD.json and
// returns the paths written (relative to the stats repo).
func (e *Engine) write(year int, all []*entry, label string) ([]string, error) {
	type md struct {
		member string
		day    int
	}
	groups := map[md][]*entry{}
	var keys []md
	for _, en := range all {
		k := md{en.member.Handle, en.day}
		if groups[k] == nil {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], en)
	}
	existing, _, err := team.ReadBench(e.Stats.Dir(), e.MachineID, year)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, k := range keys {
		ens := groups[k]
		commit := ens[0].commit
		sol := ens[0].solution
		if sol == contract.Main {
			sol = ""
		}
		bd := team.BenchDay{Schema: team.BenchSchema, Machine: e.MachineID, Year: year, Day: k.day, Member: k.member,
			Commit: commit, Solution: sol, Executor: ens[0].plan.Executor, At: e.Clock.Now().UTC(), Bench: label}
		replaced := map[string]bool{}
		for _, en := range ens {
			replaced[fmt.Sprintf("%d/%s", en.part, en.input.ID)] = true
			r := team.BenchResult{
				Part: en.part, Input: en.input.ID, Verdict: en.verdict, Reason: en.reason, WallNS: en.walls, PeakRSS: en.peak,
				Key: en.key, ExecutorVersion: en.exeVer, Recipe: en.recipe, VMProfile: e.Profile, Measurement: runs.Measurement(en.timing()), Warmups: e.Warmups, Protocol: Protocol,
			}
			if en.timing() == runs.TimingHarness {
				r.SolveNS, r.Timing = en.solves, runs.TimingHarness
			}
			bd.Results = append(bd.Results, r)
		}
		// Keep earlier results of the same commit that this job did not
		// re-run (other parts or inputs); results of older commits go.
		if old, ok := existing[k.member][k.day]; ok && old.Commit == commit && old.Solution == sol {
			for _, r := range old.Results {
				if !replaced[fmt.Sprintf("%d/%s", r.Part, r.Input)] {
					bd.Results = append(bd.Results, r)
				}
			}
		}
		sort.Slice(bd.Results, func(a, b int) bool {
			if bd.Results[a].Part != bd.Results[b].Part {
				return bd.Results[a].Part < bd.Results[b].Part
			}
			return bd.Results[a].Input < bd.Results[b].Input
		})
		rel := filepath.ToSlash(filepath.Join("bench", e.MachineID, strconv.Itoa(year), k.member, fmt.Sprintf("d%02d.json", k.day)))
		b, _ := json.MarshalIndent(bd, "", "  ")
		p := filepath.Join(e.Stats.Dir(), filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := store.WriteFileAtomic(p, append(b, '\n')); err != nil {
			return nil, err
		}
		paths = append(paths, rel)
	}
	return paths, nil
}
