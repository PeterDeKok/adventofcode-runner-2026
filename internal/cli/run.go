package cli

import (
	"errors"
	"flag"
	"fmt"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"io"
	"runtime"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runner"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submit"
)

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func init() {
	register(&Command{
		Name:    "run",
		Runs:    true,
		Summary: "build, run the samples (a failing confirmed sample blocks), then run your input (in the dev VM; -native: this machine)",
		Usage:   "[-year Y] [-part P] [-s NAME|all] [-samples] [-input ID]... [-mode auto|speed|debug|draw] [-native | -vm] [-o | -q] [-watch] [-repo DIR] [-timeout D] [-output-cap MiB] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "part 1 or 2 (default: the first part not yet solved)")
			fs.IntVar(part, "p", 0, "short for -part")
			samplesOnly := fs.Bool("samples", false, "run the samples only")
			repo := fs.String("repo", "", "solution repo (default: profile `repo`, else the current directory)")
			timeout := fs.Duration("timeout", 10*time.Minute, "time limit per phase")
			inVM := fs.Bool("vm", false, "isolated VMs as the benchmarks use them: a fresh VM per input (slower)")
			native := fs.Bool("native", false, "this machine's toolchain instead of the dev VM")
			var ids multiFlag
			fs.Var(&ids, "input", "run against this stored input (ID prefix) instead of your own; repeatable")
			sol := solutionFlag(fs)
			stdout := fs.Bool("o", false, "also show what the solution prints on stdout, as it prints it")
			quiet := fs.Bool("q", false, "don't show what the solution prints (it is still recorded)")
			mode := fs.String("mode", contract.ModeAuto, "run mode, passed to build and run as AOC_MODE and {tags}: speed, debug, draw, or auto (samples debug, your input speed)")
			outputCap := fs.Int("output-cap", 0, "MiB of this run's output to record, 1 to 256 (default: the profile's output_cap, else 16)")
			watchMode := fs.Bool("watch", false, "re-run on every save (samples, then your input) and print a line per run, until ctrl-c; with a daemon, its watcher (the dashboard shows it too)")
			return func(args []string) error {
				year, d, _, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				a, _ := c.App()
				p, err := c.defaultPart(year, d, *part)
				if err != nil {
					return err
				}
				sols, err := c.solutions(year, d, *repo, *sol)
				if err != nil {
					return err
				}
				if err := contract.CheckMode(*mode); err != nil {
					return usageErr("-mode: %v", err)
				}
				capSet := false
				fs.Visit(func(f *flag.Flag) { capSet = capSet || f.Name == "output-cap" })
				if capSet {
					if err := runs.CheckOutputCap(*outputCap); err != nil {
						return usageErr("-output-cap: %v", err)
					}
				}
				if *watchMode {
					if capSet {
						// A watcher may be the daemon's, which keeps running
						// after this command; it records with the profile's cap.
						return usageErr("-output-cap is for a single run; a watcher uses the profile's output_cap (aoc setup -output-cap)")
					}
					if *sol == "all" || len(sols) > 1 {
						return usageErr("-watch follows one solution: -s NAME, not -s all")
					}
					return runWatch(c, a, runOpts{year: year, day: d, part: p, sol: sols[0], repo: *repo, samplesOnly: *samplesOnly,
						native: *native, inVM: *inVM, ids: ids, mode: *mode})
				}
				var failed []string
				for _, s := range sols {
					if len(sols) > 1 {
						c.Printf("== solution %s\n", s)
					}
					o := runOpts{year: year, day: d, part: p, sol: s, repo: *repo, timeout: *timeout, samplesOnly: *samplesOnly,
						native: *native, inVM: *inVM, ids: ids, stdout: *stdout, quiet: *quiet, outputCap: *outputCap, mode: *mode}
					if err := runOne(c, a, o); err != nil {
						if len(sols) == 1 {
							return err
						}
						fmt.Fprintf(c.Stderr, "solution %s: %v\n", s, err)
						failed = append(failed, s)
					}
				}
				if len(failed) > 0 {
					return fmt.Errorf("failed: %s", strings.Join(failed, ", "))
				}
				return nil
			}
		},
	})
	register(&Command{
		Name:    "runs",
		Summary: "show a day's run history",
		Usage:   "[-year Y] [-part P] [-n N] DAY",
		Sub: []*Command{{
			Name:    "prune",
			Daemon:  true, // the daemon knows which recordings a dashboard is viewing
			Summary: fmt.Sprintf("trim old run output: per year, the newest %d recordings and each part's latest and latest correct run stay whole, others keep their first and last %d MiB", runs.PruneKeep, runs.PruneEdge>>20),
			Usage:   "[-year Y] [-keep N]",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				keep := fs.Int("keep", runs.PruneKeep, "recordings per year kept whole")
				return func(args []string) error {
					if len(args) > 0 {
						return usageErr("no arguments: -year Y for one year, else every year")
					}
					if *keep < 0 {
						return usageErr("-keep: 0 or more")
					}
					a, err := c.App()
					if err != nil {
						return err
					}
					var res runs.PruneResult
					if c.year != 0 {
						res, err = runs.PruneOutputs(a.Runs.Root, c.year, *keep, OutputBusy, time.Now())
					} else {
						res, err = runs.PruneYears(a.Runs.Root, *keep, OutputBusy, time.Now())
					}
					c.Printf("trimmed %d recordings (%s freed)", res.Trimmed, runs.HumanBytes(res.Saved))
					var whole []string
					if res.Latest > 0 {
						whole = append(whole, fmt.Sprintf("%d latest run of a part", res.Latest))
					}
					if res.Correct > 0 {
						whole = append(whole, fmt.Sprintf("%d latest correct run", res.Correct))
					}
					if len(whole) > 0 {
						c.Printf("; %s, left whole", strings.Join(whole, ", "))
					}
					if res.Busy > 0 {
						c.Printf("; %d in use or still recording, left whole", res.Busy)
					}
					c.Printf("\n")
					return err
				}
			},
		}},
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "only this part")
			n := fs.Int("n", 20, "show the last N runs")
			return func(args []string) error {
				year, d, _, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				a, _ := c.App()
				recs, issues, err := a.Runs.Read(year, d)
				if err != nil {
					return err
				}
				for _, i := range issues {
					fmt.Fprintf(c.Stderr, "warning: %s\n", i)
				}
				var shown []runs.Record
				for _, r := range recs {
					if *part == 0 || r.Part == *part {
						shown = append(shown, r)
					}
				}
				if len(shown) > *n {
					shown = shown[len(shown)-*n:]
				}
				tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
				fmt.Fprintln(tw, "WHEN\tPART\tSOLUTION\tMODE\tINPUT\tANSWER\tVERDICT\tWALL\tCPU\tMEM")
				for _, r := range shown {
					if e, err := a.Inputs.Find(year, d, r.Input); err == nil {
						r = runs.Rejudge(r, e.Answers)
					}
					in := r.InputKind
					if r.Personal {
						in = "mine"
					}
					fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s %s\t%s\t%s\t%s\t%s\t%s\n", r.At.Local().Format("Jan 02 15:04:05"), r.Part, orStr(r.Solution, contract.Main), contract.RunMode(r.Variant), in, r.Input[:8],
						orDash(r.Answer), verdictText(r), dur(r.Metrics.WallNS), cpu(r.Metrics), mem(r.Metrics.PeakRSS))
				}
				return tw.Flush()
			}
		},
	})
	register(&Command{
		Name:    "submit",
		Daemon:  true,
		Summary: "submit an answer (default: your latest run's) after showing cooldown, known-wrong answers and warnings",
		Usage:   "[-year Y] [-part P] [-s NAME] [-run ID] DAY [ANSWER]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "part 1 or 2 (default: the first part not yet solved)")
			fs.IntVar(part, "p", 0, "short for -part")
			sol := fs.String("solution", "", "take the answer from this solution's latest run (default: any solution's)")
			fs.StringVar(sol, "s", "", "short for -solution")
			runID := fs.String("run", "", "the run (id) the answer comes from; without ANSWER, that run's answer")
			ack := fs.String("ack", "", "warning codes already acknowledged elsewhere, comma-separated (the dashboard's \"submit anyway\")")
			return func(args []string) error {
				year, d, rest, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				a, _ := c.App()
				p, err := c.defaultPart(year, d, *part)
				if err != nil {
					return err
				}
				// Where the answer came from decides the warnings: a run's
				// (its code may have changed since, its samples may have
				// failed) or typed (the current code may say otherwise).
				answer, from := strings.Join(rest, " "), *runID
				switch {
				case answer == "" && from != "":
					if answer, err = runAnswer(a.Runs, year, d, from); err != nil {
						return err
					}
				case answer == "":
					if answer, from, err = latestAnswer(a.Runs, year, d, p, *sol); err != nil {
						return err
					}
				}
				warnDisagreement(c, a.Runs, year, d, p, answer)
				s, err := a.Submitter()
				if err != nil {
					return err
				}
				pv, err := s.Preview(year, d, p, answer, from)
				if err != nil {
					return err
				}
				printPreview(c, pv)
				if !pv.CanSubmit() {
					return fmt.Errorf("%w: %s", submit.ErrRefused, pv.Refusal)
				}
				// Warnings add one question before the usual one, which
				// stays as it is.
				if open := pv.Unacknowledged(splitList(*ack)); len(open) > 0 {
					if c.Confirm == nil {
						return errors.New("submitting needs confirmation from a terminal")
					}
					ok, err := c.Confirm(fmt.Sprintf("⚠ %d warning%s above: submit anyway?", len(open), plural(len(open))))
					if err != nil {
						return err
					}
					if !ok {
						c.Printf("not submitted\n")
						return nil
					}
				}
				if c.Confirm == nil {
					return errors.New("submitting needs confirmation from a terminal")
				}
				ok, err := c.Confirm(fmt.Sprintf("Submit %q for %d day %d part %d?", pv.Answer, year, d, p))
				if err != nil {
					return err
				}
				if !ok {
					c.Printf("not submitted\n")
					return nil
				}
				rec, err := s.Submit(c, pv)
				if err != nil {
					return err
				}
				c.Printf("%s\n", outcomeText(rec))
				if rec.Outcome == submissions.Accepted && a.Config.Profile.ReadmeStats {
					readmeAfter(c, a, year)
				}
				return nil
			}
		},
	})
}

// defaultPart: explicit, else the first part without an accepted answer.
func (c *Ctx) defaultPart(year, day, part int) (int, error) {
	if part != 0 {
		if part != 1 && part != 2 {
			return 0, usageErr("-part must be 1 or 2")
		}
		return part, nil
	}
	a, err := c.App()
	if err != nil {
		return 0, err
	}
	recs, _, err := a.Submissions.Read(year)
	if err != nil {
		return 0, err
	}
	_, solved := a.Inputs.Solved(year, day, 1)
	if _, ok := submissions.AcceptedAt(recs, day, 1); ok || solved {
		return 2, nil
	}
	return 1, nil
}

// latestAnswer is the answer `aoc submit` takes when given none, and the
// id of the run it comes from.
func latestAnswer(l runs.Log, year, day, part int, solution string) (string, string, error) {
	recs, _, err := l.Read(year, day)
	if err != nil {
		return "", "", err
	}
	if solution == contract.Main {
		solution = "" // records store main as ""
	}
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		if solution != "" && r.Solution != solution {
			continue
		}
		if r.Personal && r.Part == part && r.Answer != "" && (r.Verdict == runs.Unverified || r.Verdict == runs.Correct) {
			return r.Answer, r.ID, nil
		}
	}
	if solution != "" {
		return "", "", fmt.Errorf("no run of your input by solution %s for part %d; run `aoc run %d -s %s` or pass the answer", solution, part, day, solution)
	}
	return "", "", fmt.Errorf("no run of your input for part %d to take an answer from; run `aoc run %d` or pass the answer", part, day)
}

// verdictText is a run's verdict in `aoc runs`: a cancelled run says why
// ("cancelled · cancel button").
func verdictText(r runs.Record) string {
	if r.Cancelled() && r.Reason != "" {
		return r.Verdict + " · " + r.Reason
	}
	return r.Verdict
}

// runAnswer is what run id printed (`aoc submit -run ID` without ANSWER).
func runAnswer(l runs.Log, year, day int, id string) (string, error) {
	recs, _, err := l.Read(year, day)
	if err != nil {
		return "", err
	}
	for _, r := range recs {
		if r.ID == id {
			if r.Answer == "" {
				return "", fmt.Errorf("run %s printed no answer", id)
			}
			return r.Answer, nil
		}
	}
	return "", fmt.Errorf("no run %q for %d day %d", id, year, day)
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// warnDisagreement says when the latest answers of the day's solutions on
// your input differ from the one about to be submitted.
func warnDisagreement(c *Ctx, l runs.Log, year, day, part int, answer string) {
	recs, _, err := l.Read(year, day)
	if err != nil {
		return
	}
	latest := map[string]string{}
	for _, r := range recs {
		if r.Personal && r.Part == part && r.Answer != "" && r.Verdict != runs.Failed && r.Verdict != runs.TimedOut {
			latest[orStr(r.Solution, contract.Main)] = r.Answer
		}
	}
	var other []string
	for s, v := range latest {
		if v != answer {
			other = append(other, fmt.Sprintf("%s says %q", s, v))
		}
	}
	if len(other) > 0 {
		sort.Strings(other)
		fmt.Fprintf(c.Stderr, "warning: your solutions disagree: %s\n", strings.Join(other, ", "))
	}
}

func printPreview(c *Ctx, p submit.Preview) {
	c.Printf("%d day %d part %d: answer %q\n", p.Year, p.Day, p.Part, p.Answer)
	if len(p.Wrong) > 0 {
		var ws []string
		for _, w := range p.Wrong {
			s := w.Answer
			if w.Hint != "" {
				s += " (" + strings.ReplaceAll(w.Hint, "_", " ") + ")"
			}
			ws = append(ws, s)
		}
		c.Printf("  previously wrong: %s\n", strings.Join(ws, ", "))
	}
	if p.Bounds != "" {
		c.Printf("  AoC said the answer is %s\n", p.Bounds)
	}
	if !p.CooldownUntil.IsZero() {
		c.Printf("  cooldown until %s\n", p.CooldownUntil.Local().Format("15:04:05"))
	}
	for _, w := range p.Warnings {
		c.Printf("  ⚠ %s\n", w.Text)
	}
	for _, h := range p.Hints {
		c.Printf("  hint: %s\n", h.Text)
	}
}

func outcomeText(r submissions.Record) string {
	switch r.Outcome {
	case submissions.Accepted:
		return "★ accepted — that's the right answer"
	case submissions.Wrong:
		s := "✗ wrong"
		switch r.Hint {
		case "someone_else":
			s += ": it is the right answer for someone else's input (wrong account or input, or just unlucky)"
		case "":
		default:
			s += ": " + strings.ReplaceAll(r.Hint, "_", " ")
		}
		return fmt.Sprintf("%s; wait %ds before the next submission", s, r.WaitSecs)
	case submissions.TooSoon:
		return fmt.Sprintf("not judged: still in cooldown (%ds left)", r.WaitSecs)
	case submissions.WrongLevel:
		return "not judged: AoC says this part is solved or not available"
	}
	return "AoC's response was not understood; it is stored as " + r.Response
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func dur(ns *int64) string {
	if ns == nil {
		return "-"
	}
	d := time.Duration(*ns)
	switch {
	case d < 10*time.Microsecond:
		return d.Round(10 * time.Nanosecond).String() // solve times (the timing harness) are this small
	case d < time.Millisecond:
		return d.Round(time.Microsecond).String()
	case d < time.Second:
		return d.Round(10 * time.Microsecond).String()
	}
	return d.Round(time.Millisecond).String()
}

func cpu(m runs.Metrics) string {
	if m.UserNS == nil || m.SysNS == nil {
		return "-"
	}
	t := *m.UserNS + *m.SysNS
	return dur(&t)
}

func mem(b *int64) string {
	if b == nil {
		return "-"
	}
	return fmt.Sprintf("%.1fMB", float64(*b)/(1<<20))
}

func metricsLine(r runs.Record) string {
	s := fmt.Sprintf("wall %s  cpu %s  mem %s", dur(r.Metrics.WallNS), cpu(r.Metrics), mem(r.Metrics.PeakRSS))
	if r.Metrics.SolveNS != nil {
		s = fmt.Sprintf("solve %s  ", dur(r.Metrics.SolveNS)) + s
	}
	if r.Metrics.Instructions != nil {
		s += fmt.Sprintf("  instr %.3gG", float64(*r.Metrics.Instructions)/1e9)
	}
	if r.Metrics.SelfNS != nil {
		s += "  self " + dur(r.Metrics.SelfNS)
	}
	if r.Mode == "vm" {
		s += "  [vm]"
	}
	debugTimed := runs.DebugTiming(r)
	if v := contract.RunMode(r.Variant); v != contract.ModeSpeed {
		if debugTimed {
			s += "  [" + v + ", process-timed]" // expected in a harness repo: no more than that
		} else {
			s += "  [" + v + "]" // timings with debug code in them
		}
	}
	if r.TimingNote != "" && !debugTimed {
		s += "\n  ⚠ " + r.TimingNote // asked for the harness, got the process
	}
	return s
}

// printWarnings shows the first few repo warnings and counts the rest.
func printWarnings(c *Ctx, ws []string) {
	const show = 3
	for i, w := range ws {
		if i == show {
			fmt.Fprintf(c.Stderr, "warning: … and %d more like these\n", len(ws)-show)
			break
		}
		fmt.Fprintf(c.Stderr, "warning: %s\n", w)
	}
}

// runOne runs one solution of a day.
// runOpts is one `aoc run` of one solution.
type runOpts struct {
	year, day, part int
	sol, repo       string
	timeout         time.Duration
	samplesOnly     bool
	native, inVM    bool
	ids             []string
	stdout, quiet   bool   // show the solution's stdout too; show nothing it prints
	outputCap       int    // MiB of output recorded (0: the profile's)
	mode            string // run mode choice (contract.Modes)
}

func runOne(c *Ctx, a *app.App, o runOpts) error {
	year, d, p, sol := o.year, o.day, o.part, o.sol
	pt := &passthrough{w: c.Stderr, stdout: o.stdout}
	r := a.Runner(o.timeout, func(f string, args ...any) { pt.finish(); fmt.Fprintf(c.Stderr, f, args...) })
	ex, err := runExecutor(c, a, o.native, o.inVM)
	if err != nil {
		return err
	}
	r.Exec = ex
	if o.outputCap != 0 {
		r.OutputMax = o.outputCap << 20
	}
	if !o.quiet {
		r.Live = pt.run
	}
	out, err := r.Run(c, runner.Request{
		Year: year, Day: d, Part: p, RepoDir: a.Config.RepoFor(year, o.repo, c.home()), // not $HOME: empty inside the daemon
		SamplesOnly: o.samplesOnly, Inputs: o.ids, Solution: sol, Mode: o.mode,
	})
	pt.finish()
	printWarnings(c, out.Warnings)
	if err != nil {
		return err
	}
	for _, rec := range append(out.Samples, out.Main...) {
		if strings.HasPrefix(rec.Reason, "no executor for") {
			fmt.Fprintf(c.Stderr, "hint: this aoc does not know executor %q; a newer release may\n", rec.Executor)
			checkNow(c)
			break
		}
	}
	for _, rec := range out.Samples {
		if rec.Files > 0 {
			fmt.Fprintf(c.Stderr, "  sample %s: %d file(s) from $AOC_OUT in %s\n", rec.Input[:min(10, len(rec.Input))], rec.Files, runs.FilesDir(a.DataDir(), year, d, rec.ID))
		}
		for _, note := range []string{rec.OutputNote(), rec.FilesNote()} {
			if note != "" {
				fmt.Fprintf(c.Stderr, "  sample %s: %s\n", rec.Input[:min(10, len(rec.Input))], note)
			}
		}
	}
	if len(out.Samples) == 0 {
		fmt.Fprintf(c.Stderr, "no samples for part %d (see `aoc samples %d`)\n", p, d)
	}
	if out.Unconfirmed > 0 {
		fmt.Fprintf(c.Stderr, "warning: %d unconfirmed sample(s) disagree; confirm or reject them with `aoc samples`\n", out.Unconfirmed)
	}
	if out.Blocked {
		return errors.New("a confirmed sample failed; not running your input")
	}
	for _, rec := range out.Main {
		if strings.HasPrefix(rec.Bench, "non-canonical") {
			fmt.Fprintf(c.Stderr, "note: %s (timings are not comparable with benchmark runs)\n", rec.Bench)
		} else if strings.Contains(rec.Bench, executor.BenchModeNote) {
			fmt.Fprintf(c.Stderr, "note: %s: benchmark mode is on, so this run is slower than usual\n", executor.BenchModeNote)
		}
		c.Printf("day %d part %d%s: %s  [%s]  %s\n", d, p, solTag(sol), orDash(rec.Answer), rec.Verdict, metricsLine(rec))
		if rec.Reason != "" {
			c.Printf("  %s\n", rec.Reason)
		}
		if note := rec.OutputNote(); note != "" {
			c.Printf("  %s\n", note)
		}
		if rec.Files > 0 {
			c.Printf("  files: %d from $AOC_OUT, in %s (dashboard: the run's details)\n", rec.Files, runs.FilesDir(a.DataDir(), year, d, rec.ID))
		}
		if note := rec.FilesNote(); note != "" {
			c.Printf("  files: %s\n", note)
		}
	}
	return nil
}

// solTag names a non-main solution in output.
func solTag(s string) string {
	if s == "" || s == contract.Main {
		return ""
	}
	return " [" + s + "]"
}

// runExecutor picks where aoc run and aoc test execute: -native or
// run_mode = "native" on this machine; -vm in isolated VMs (fresh per
// input, as benchmarks); otherwise in the warm dev VM, which needs Linux on
// x86-64 (elsewhere native has to be chosen explicitly).
func runExecutor(c *Ctx, a *app.App, native, isolated bool) (executor.Executor, error) {
	if native || (!isolated && a.RunMode() == app.RunNative) {
		return executor.Native{}, nil
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("runs go through a VM, which needs Linux on x86-64 (this is %s/%s); to use this machine's toolchain instead, set run_mode = \"native\" in the profile (aoc setup) or pass -native (not well tested here)", runtime.GOOS, runtime.GOARCH)
	}
	if err := ensureVM(c, a); err != nil {
		return nil, fmt.Errorf("%w (or pass -native for this machine's toolchain)", err)
	}
	if isolated {
		return a.VMExecutor(c.Stderr), nil
	}
	return a.Dev(), nil
}

// passthrough shows what runs print, as they print it, under a header per
// run: stderr (and the build's output) always, stdout with -o. Bytes go
// through unchanged, so colours and cursor moves work; after each run the
// terminal's colours are reset and the line ended.
type passthrough struct {
	w      io.Writer
	stdout bool
	mu     sync.Mutex
	open   bool // something was printed since the last finish
	nl     bool // the last byte printed was a newline
	header string
	shown  bool // this run's header is printed
}

func (p *passthrough) run(rec runs.Record) executor.OutputFunc {
	p.finish()
	p.mu.Lock()
	what := "your input"
	switch {
	case rec.InputKind == inputs.KindSample:
		what = runs.Label("sample "+rec.Input[:min(10, len(rec.Input))], rec.Params)
	case !rec.Personal:
		what = "input " + rec.Input[:min(10, len(rec.Input))]
	}
	p.header, p.shown = fmt.Sprintf("── %s · part %d ", what, rec.Part), false
	p.mu.Unlock()
	return func(s executor.Stream, _ time.Duration, b []byte) {
		if s == executor.Stdout && !p.stdout {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.shown {
			label := p.header
			if s == 0 {
				label = "── build "
			}
			fmt.Fprintf(p.w, "\x1b[2m%s%s\x1b[0m\n", label, strings.Repeat("─", max(4, 44-utf8.RuneCountInString(label))))
			p.shown = s != 0 // the run's own header still follows the build's
		}
		p.w.Write(b)
		p.open, p.nl = true, b[len(b)-1] == '\n'
	}
}

// finish ends a run's output: colours reset, the line ended.
func (p *passthrough) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return
	}
	io.WriteString(p.w, "\x1b[0m")
	if !p.nl {
		io.WriteString(p.w, "\n")
	}
	p.open = false
}

// OutputBusy, set inside the daemon, reports recordings a dashboard is
// viewing: aoc runs prune leaves them whole (nil: none known).
var OutputBusy func(path string) bool
