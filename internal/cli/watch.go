package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runner"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// WatchCycle is what a watcher does after a save, the same as `aoc run`
// (and r): the part's samples, then the personal input unless a confirmed
// sample failed or samples-only is on. Its runs are recorded as watch runs,
// with their output; a cancelled run is recorded as cancelled (runner).
func WatchCycle(a *app.App, ex executor.Executor) watch.Cycle {
	return func(ctx context.Context, set watch.Settings, state func(string)) (watch.Result, bool) {
		cur := watch.StateSamples
		state(cur)
		r := a.Runner(10*time.Minute, nil)
		r.Exec = ex
		r.Live = func(rec runs.Record) executor.OutputFunc {
			if rec.InputKind != inputs.KindSample {
				cur = watch.StateInput
				state(cur)
			}
			return nil
		}
		// Each recorded run, at once: the state again (watch.Cycle).
		r.Recorded = func(runs.Record) { state(cur) }
		out, err := r.Run(ctx, runner.Request{
			Year: set.Year, Day: set.Day, Part: set.Part, Solution: set.Solution, RepoDir: set.Repo,
			SamplesOnly: set.SamplesOnly, Trigger: runs.TriggerWatch, Mode: set.Mode,
		})
		if ctx.Err() != nil || errors.Is(err, runner.ErrCancelled) {
			return watch.Result{}, false
		}
		return WatchResult(a.Clock.Now(), set, out, err), true
	}
}

// WatchBaseline is what a watcher's code must differ from to run: the code
// hash of the latest run (not cancelled: its code never finished running)
// of the day and part (any trigger: aoc run, r, t, a
// watch run) of the same solution in the same repo; with none, the
// untouched template's (app.TemplateDayHash), so a freshly scaffolded day
// is not run. A run without a code hash (older runs), or a repo without
// templates, gives no baseline: the code runs.
//
// Without samples only, the baseline must have reached the input: a sample
// run counts only when it was a failing gate (the input was blocked, so
// running again could do no more). Turning samples only off therefore runs
// the input for code that only ran its samples, as turning watch off and on
// with the new setting would.
//
// The baseline is also of the watcher's mode: a run counts only when it ran
// in the mode this watcher would give it (samples and input may differ
// under auto; runs from before modes count as speed). Switching to draw
// therefore runs once to draw, as switching part or solution would.
func WatchBaseline(a *app.App, home string) func(watch.Settings) watch.Baseline {
	return func(set watch.Settings) watch.Baseline {
		recs, _, _ := a.Runs.Read(set.Year, set.Day)
		for i := len(recs) - 1; i >= 0; i-- {
			r := recs[i]
			if r.Cancelled() || r.Part != set.Part || solutionName(r.Solution) != solutionName(set.Solution) ||
				(r.Repo != "" && set.Repo != "" && filepath.Clean(r.Repo) != filepath.Clean(set.Repo)) {
				continue
			}
			if !set.SamplesOnly && r.InputKind == "sample" && (!r.Gate || r.Verdict == runs.Correct) {
				continue // never reached the input
			}
			if contract.RunMode(r.Variant) != contract.ModeFor(set.Mode, r.InputKind == inputs.KindSample) {
				continue // another mode: other code ran
			}
			return watch.Baseline{Code: r.Code, Run: i + 1} // #N as the run list numbers them
		}
		return watch.Baseline{Code: a.TemplateDayHash(set.Year, set.Day, set.Repo, home), Template: true}
	}
}

func solutionName(s string) string {
	if s == "" {
		return contract.Main
	}
	return s
}

// WatchResult sums one watch run up.
func WatchResult(at time.Time, set watch.Settings, out runner.Outcome, err error) watch.Result {
	res := watch.Result{At: at.UTC(), Part: set.Part, Blocked: out.Blocked}
	if err != nil {
		res.Error = err.Error()
	}
	for _, rec := range out.Samples {
		res.Samples++
		if rec.Verdict == runs.Correct {
			res.Passed++
		} else if res.SampleNote == "" && rec.Gate {
			res.SampleNote = sampleNote(rec)
		}
		res.Code = rec.Code
	}
	for _, rec := range out.Main {
		res.Input = &watch.RunResult{ID: rec.ID, Verdict: rec.Verdict, Answer: rec.Answer, Reason: rec.Reason, WallNS: rec.Metrics.WallNS, SolveNS: rec.Metrics.SolveNS}
		res.Code = rec.Code
	}
	if res.Code == "" && set.Repo != "" {
		res.Code = repofiles.DayHash(set.Repo, set.Day)
	}
	return res
}

func sampleNote(rec runs.Record) string {
	what := runs.Label("sample "+rec.Input[:min(6, len(rec.Input))], rec.Params)
	switch rec.Verdict {
	case runs.Wrong:
		return fmt.Sprintf("%s: got %s, want %s", what, rec.Answer, rec.Expected)
	case runs.Failed, runs.TimedOut, runs.Cancelled:
		return what + ": " + rec.Reason
	}
	return what + ": " + rec.Verdict
}

// WatchExecutor is where the daemon's watch runs execute: natively with
// run_mode = "native", else in the warm dev VM, which must be usable now.
// Missing or outdated images are the daemon's to build (in the background,
// as soon as nothing runs); until then a watch run says so.
func WatchExecutor(a *app.App) (executor.Executor, error) {
	if a.RunMode() == app.RunNative {
		return executor.Native{}, nil
	}
	if err := vm.Platform(); err != nil {
		return nil, fmt.Errorf("%w; for this machine's toolchain set run_mode = \"native\" (aoc setup)", err)
	}
	stale, err := VMStale(a)
	if err != nil {
		return nil, fmt.Errorf("%w (or set run_mode = \"native\")", err)
	}
	if len(stale) > 0 {
		if vm.Building(a.VMAssets()) {
			return nil, fmt.Errorf("the VM images are being built in the background (%s); watch runs work again when they are ready", StaleText(stale))
		}
		if DaemonBuildVM != nil {
			DaemonBuildVM()
		}
		return nil, fmt.Errorf("the VM images need building (%s); the daemon builds them as soon as nothing runs (or now: aoc vm build)", StaleText(stale))
	}
	return a.Dev(), nil
}

// RunsCode reports whether a command line runs solution code (run, test,
// bench): in the daemon such a command takes precedence over a watch run.
func RunsCode(args []string) bool {
	cmd, _, _ := find(commands, args)
	return cmd != nil && cmd.Runs
}

// HasWatchFlag reports whether args ask for watch mode (aoc run -watch).
func HasWatchFlag(args []string) bool { return hasFlag(args, "watch") }

// runWatch is `aoc run -watch`: attached to the daemon's watcher for the
// repo and day (started if there is none), else a watcher in this process.
// It prints a line per run, folding repeats, until ctrl-c.
func runWatch(c *Ctx, a *app.App, o runOpts) error {
	switch {
	case o.inVM:
		return usageErr("-watch runs in the dev VM (or natively), not in fresh VMs: drop -vm")
	case len(o.ids) > 0:
		return usageErr("-watch runs your input: drop -input")
	}
	set := watch.Settings{Year: o.year, Day: o.day, Part: o.part, Solution: o.sol, SamplesOnly: o.samplesOnly,
		Repo: a.Config.RepoFor(o.year, o.repo, c.home()), Mode: o.mode}
	if abs, err := filepath.Abs(set.Repo); err == nil {
		set.Repo = abs
	}
	// ctrl-c ends the watch (and this command) cleanly: the summary is
	// printed, the daemon's watcher let go of, a local run cancelled.
	ctx, stop := signal.NotifyContext(c, os.Interrupt, syscall.SIGTERM)
	defer stop()
	p := &watchPrinter{w: c.Stdout, tty: isTerminal(c.Stdout)}
	if c.Env.App == nil && c.Getenv("AOC_NO_DAEMON") == "" && !o.native {
		if ok, err := followDaemon(ctx, c, set, p); ok {
			return err
		}
	}
	ex, err := runExecutor(c, a, o.native, false)
	if err != nil {
		return err
	}
	sess, err := watch.Start(ctx, set, WatchCycle(a, ex), watch.Options{Now: a.Clock.Now, Baseline: WatchBaseline(a, c.home())})
	if err != nil {
		return err
	}
	events, unsub := sess.Subscribe()
	defer unsub()
	detach := sess.Attach()
	defer detach()
	p.header(sess.Status(), "")
	for {
		select {
		case <-ctx.Done():
			p.end("stopped")
			return nil
		case ev, ok := <-events:
			if !ok {
				p.end(sess.Stopped())
				return nil
			}
			if p.event(ev) {
				return nil
			}
		}
	}
}

// followRequest asks the daemon to start (or join) a watcher.
type followRequest struct {
	watch.Settings
}

// followStart is the daemon's first line on a follow stream.
type followStart struct {
	Created bool          `json:"created"`
	Status  *watch.Status `json:"status"`
}

// followDaemon attaches to the daemon's watcher and prints its runs until
// ctx ends or the watcher stops. ok is false when no daemon answers.
func followDaemon(ctx context.Context, c *Ctx, set watch.Settings, p *watchPrinter) (ok bool, err error) {
	sock, err := DaemonSocketFor(c.Getenv)
	if err != nil {
		return false, nil
	}
	b, _ := json.Marshal(followRequest{set})
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://aoc/api/watch/follow", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := DaemonClient(sock, 0).Do(req) // no timeout: it follows until ctrl-c
	if err != nil {
		if ctx.Err() != nil {
			return true, nil
		}
		return false, nil // no daemon
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return true, errors.New("the daemon runs an older aoc without watch mode; `aoc daemon restart` updates it")
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return true, fmt.Errorf("daemon: %s", e.Error)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	first := true
	for sc.Scan() {
		if first {
			first = false
			var st followStart
			if json.Unmarshal(sc.Bytes(), &st) == nil && st.Status != nil {
				how := "joined the daemon's watcher"
				if st.Created {
					how = "the daemon watches"
				}
				p.header(*st.Status, how)
			}
			continue
		}
		var ev watch.Event
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if p.event(ev) {
			return true, nil
		}
	}
	if ctx.Err() != nil {
		p.end("detached")
		return true, nil
	}
	p.end("the daemon went away")
	return true, nil
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// watchPrinter prints one line per watch run. On a terminal, a run with
// the same outcome as the line above (samples, verdict, answer, failure)
// rewrites that line with a count instead of adding one: "✓ 42 ×7 · 3
// versions · 1.2–1.5 ms". Elsewhere every run gets its line, with the count.
type watchPrinter struct {
	w     io.Writer
	tty   bool
	key   string
	n     int
	codes map[string]bool
	lo    int64
	hi    int64
	total int
	last  string
	idle  string // the "no change since" line last printed ("" after a run)
}

func (p *watchPrinter) header(st watch.Status, how string) {
	what := fmt.Sprintf("day %d part %d", st.Day, st.Part)
	if s := solTag(st.Solution); s != "" {
		what += s
	}
	if st.SamplesOnly {
		what += ", samples only"
	}
	if st.Mode != "" && st.Mode != contract.ModeAuto {
		what += ", mode " + st.Mode
	}
	if how == "" {
		how = "watching here (no daemon)"
	}
	fmt.Fprintf(p.w, "watch: %s · %s (%s) · stops after %d min without saves · ctrl-c detaches\n",
		what, how, st.How, int(time.Duration(st.IdleNS).Minutes()))
	p.unchanged(st)
}

// UnchangedText says why a watcher ran nothing: "no change since run #12",
// or "template unchanged" for a day nobody has edited yet.
func UnchangedText(b watch.Baseline) string {
	if b.Template {
		return "template unchanged"
	}
	return fmt.Sprintf("no change since run #%d", b.Run)
}

// unchanged prints, once, that the watcher is idle because the code is
// what it was last checked against, so a silent watcher does not look stuck.
func (p *watchPrinter) unchanged(st watch.Status) {
	if st.Unchanged == nil {
		return
	}
	line := "watching · " + UnchangedText(*st.Unchanged)
	if line != p.idle {
		p.idle = line
		p.key = "" // the next run cannot fold into the line above: this is it
		fmt.Fprintln(p.w, line)
	}
}

// event handles one event; true when the watcher has stopped.
func (p *watchPrinter) event(ev watch.Event) bool {
	if ev.Result != nil {
		p.result(*ev.Result)
	} else if ev.Status != nil {
		p.unchanged(*ev.Status)
	}
	if ev.Stopped != "" {
		p.end(ev.Stopped)
		return true
	}
	return false
}

// WatchFoldKey is what must match for runs to fold: the samples' outcome,
// the input's verdict and answer, and a failure's reason.
func WatchFoldKey(r watch.Result) string {
	k := fmt.Sprintf("%d/%d|%v|%s|%s", r.Passed, r.Samples, r.Blocked, r.SampleNote, r.Error)
	if in := r.Input; in != nil {
		k += "|" + in.Verdict + "|" + in.Answer + "|" + in.Reason
	}
	return k
}

// WatchLine is a run's outcome in words, without time or count.
func WatchLine(r watch.Result) string {
	if r.Error != "" {
		return "✗ " + r.Error
	}
	var parts []string
	switch {
	case r.Samples == 0:
		parts = append(parts, "– no samples")
	case r.Passed == r.Samples:
		parts = append(parts, fmt.Sprintf("✓ samples %d/%d", r.Passed, r.Samples))
	default:
		s := fmt.Sprintf("✗ samples %d/%d", r.Passed, r.Samples)
		if r.SampleNote != "" {
			s += " (" + r.SampleNote + ")"
		}
		parts = append(parts, s)
	}
	switch in := r.Input; {
	case r.Blocked:
		parts = append(parts, "input not run")
	case in == nil:
	case in.Verdict == runs.Failed || in.Verdict == runs.TimedOut:
		parts = append(parts, "✗ "+strings.ReplaceAll(in.Verdict, "_", " ")+": "+in.Reason)
	case in.Verdict == runs.Wrong:
		parts = append(parts, "✗ "+in.Answer+" (wrong)")
	default:
		parts = append(parts, "✓ "+in.Answer)
	}
	return strings.Join(parts, " · ")
}

func (p *watchPrinter) result(r watch.Result) {
	p.total++
	var wall int64 = -1
	if r.Input != nil && r.Input.SolveNS != nil {
		wall = *r.Input.SolveNS // the timing harness's solve time
	} else if r.Input != nil && r.Input.WallNS != nil {
		wall = *r.Input.WallNS
	}
	key := WatchFoldKey(r)
	if key != p.key {
		p.key, p.n, p.codes, p.lo, p.hi = key, 0, map[string]bool{}, -1, -1
	}
	p.n++
	if r.Code != "" {
		p.codes[r.Code] = true
	}
	if wall >= 0 {
		if p.lo < 0 || wall < p.lo {
			p.lo = wall
		}
		if wall > p.hi {
			p.hi = wall
		}
	}
	line := r.At.Local().Format("15:04:05") + "  " + WatchLine(r)
	if p.n > 1 {
		line += fmt.Sprintf(" ×%d", p.n)
		if len(p.codes) > 1 {
			line += fmt.Sprintf(" · %d versions", len(p.codes))
		}
	}
	if p.lo >= 0 {
		lo, hi := p.lo, p.hi
		if p.n > 1 && lo != hi {
			line += " · " + dur(&lo) + "–" + dur(&hi)
		} else {
			line += " · " + dur(&hi)
		}
	}
	if p.tty && p.n > 1 {
		io.WriteString(p.w, "\x1b[1A\x1b[2K") // over the line it folds into
	}
	fmt.Fprintln(p.w, line)
	p.last = WatchLine(r)
	p.idle = ""
}

func (p *watchPrinter) end(why string) {
	if why == "" {
		why = "stopped"
	}
	s := fmt.Sprintf("watch: %s after %d run", why, p.total)
	if p.total != 1 {
		s += "s"
	}
	if p.last != "" {
		s += "; last: " + p.last
	}
	fmt.Fprintln(p.w, s)
}
