package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
)

func init() {
	register(&Command{
		Name: "bench", Summary: "benchmark your own code in VMs (aoc bench DAY); maintainers: teammates' code (run)",
		Usage: "DAY [-p P] [-s NAME|all] [-force] [-no-team] | -stale [-all] [-year Y] [-older] [-dry-run] | stats DAY | run | jobs",
		Runs:  true,
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			part := fs.Int("p", 0, "part 1 or 2 (default: both)")
			sol := solutionFlag(fs)
			force := fs.Bool("force", false, "measure again even if this exact code was measured")
			noTeam := fs.Bool("no-team", false, "keep the results local even when they could go to the team")
			repo := fs.String("repo", "", "solutions repo (default: the profile's)")
			stl := fs.Bool("stale", false, "every part whose benchmark went stale only because shared code changed (and real inputs without a benchmark of the current code), over all days; asks once")
			older := fs.Bool("older", false, "with -stale: also benchmarks of an older method (°)")
			dry := fs.Bool("dry-run", false, "with -stale: list what would be measured and what is left out, and why; measure nothing")
			all := fs.Bool("all", false, "with -stale: also every part left out that is solved (own code changed, never benchmarked, ...): benchmark it anyway")
			return func(args []string) error {
				if *stl {
					if len(args) > 0 || *part != 0 || *sol != "" || *force || *repo != "" {
						return usageErr("-stale takes no day, -p, -s, -force or -repo: it covers every day of the year")
					}
					return staleBench(c, stale.Options{Older: *older, All: *all}, *dry, *noTeam)
				}
				if *older || *dry || *all {
					return usageErr("-older, -all and -dry-run go with -stale")
				}
				year, day, rest, err := c.dayArg(0, args)
				if err != nil {
					return err
				}
				if len(rest) > 0 {
					return usageErr("unexpected %q", rest[0])
				}
				a, err := c.App()
				if err != nil {
					return err
				}
				if err := ensureVM(c, a); err != nil {
					return err
				}
				dir, err := filepath.Abs(a.Config.RepoFor(year, *repo, c.home()))
				if err != nil {
					return err
				}
				m := &bench.Mine{Repo: dir, NoTeam: *noTeam}
				switch *part {
				case 0:
				case 1, 2:
					m.Parts = []int{*part}
				default:
					return usageErr("-p is 1 or 2")
				}
				if *sol != "" {
					if *sol == "all" {
						m.Solutions = []string{"all"}
					} else if m.Solutions, err = c.solutions(year, day, *repo, *sol); err != nil {
						return err
					}
				}
				got, err := a.BenchQueue().Request(bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerManual, Year: year,
					Days: []int{day}, Force: *force, Mine: m})
				if err != nil {
					return err
				}
				c.Printf("benchmarking your code, %d day %d: %s\n", year, day, got.Note())
				c.Printf("1 qualifying run, then %d measured runs per part and input, each in a fresh VM after %d warmup calls there\n",
					bench.DefaultReps, bench.DefaultWarmups)
				if err := mineWork(c, a, got.Job); err != nil {
					return err
				}
				printLocal(c, a, year, day, 3)
				return nil
			}
		},
		Sub: []*Command{
			{
				Name: "stats", Summary: "your benchmark history for a day: median and spread per solution, part and code version",
				Usage: "[-year Y] DAY [-n N]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					n := fs.Int("n", 10, "versions to show per solution and part")
					return func(args []string) error {
						year, day, _, err := c.dayArg(0, args)
						if err != nil {
							return err
						}
						a, err := c.App()
						if err != nil {
							return err
						}
						if !printLocal(c, a, year, day, *n) {
							c.Printf("no benchmarks of your code for %d day %d yet: aoc bench %d\n", year, day, day)
						}
						return nil
					}
				},
			},
			{
				Name: "run", Summary: "queue a benchmark job and work the queue now (entries with results are skipped)",
				Daemon: true,
				Usage:  "[-year Y] [-member a,b] [-day 1,2] [-force] [-no-push]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					members := fs.String("member", "", "only these member handles, comma-separated")
					days := fs.String("day", "", "only these days, comma-separated")
					force := fs.Bool("force", false, "re-run entries that already have results")
					noPush := fs.Bool("no-push", false, "commit results to the local stats clone only")
					return func(args []string) error {
						a, year, err := benchApp(c)
						if err != nil {
							return err
						}
						j := bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerManual, Year: year, Force: *force, NoPush: *noPush}
						if *members != "" {
							j.Members = strings.Split(*members, ",")
						}
						for _, d := range strings.Split(*days, ",") {
							if d = strings.TrimSpace(d); d == "" {
								continue
							}
							n, err := parseDay(d)
							if err != nil {
								return err
							}
							j.Days = append(j.Days, n)
						}
						got, err := a.BenchQueue().Request(j)
						if err != nil {
							return err
						}
						c.Printf("%s: %s\n", got.Note(), got.Job)
						return benchWork(c, a)
					}
				},
			},
			{
				Name: "jobs", Summary: "list benchmark jobs: queued, running and the latest done",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					n := fs.Int("n", 10, "done jobs to show")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						q := a.BenchQueue()
						for _, st := range []string{bench.Queued, bench.Running, bench.Done} {
							js, err := q.List(st)
							if err != nil {
								return err
							}
							if st == bench.Done && len(js) > *n {
								js = js[len(js)-*n:]
							}
							c.Printf("%s (%d)\n", st, len(js))
							for _, j := range js {
								c.Printf("  %s\n", j)
								if j.Deferred != "" {
									c.Printf("    waiting: %s\n", j.Deferred)
								}
								printJobResult(c, j)
							}
						}
						return nil
					}
				},
			},
		},
	})
}

// benchApp checks what a benchmark needs: a team and VM assets.
func benchApp(c *Ctx) (*app.App, int, error) {
	a, year, err := teamApp(c)
	if err != nil {
		return nil, 0, err
	}
	if err := ensureVM(c, a); err != nil {
		return nil, 0, err
	}
	return a, year, nil
}

// DaemonKick, set inside the daemon, hands a job to its scheduler (e.g.
// "bench" after a job was queued) instead of working it in the command.
var DaemonKick func(job string)

func benchWork(c *Ctx, a *app.App) error {
	if DaemonKick != nil {
		DaemonKick("bench")
		c.Printf("the daemon works the queue now; follow it with aoc bench jobs or the dashboard\n")
		return nil
	}
	e := a.BenchEngine(c.Stderr)
	err := e.Work(c, a.BenchQueue(), func(j bench.Job) {
		switch {
		case j.Deferred != "":
			c.Printf("%s: waiting (%s)\n", j.ID, j.Deferred)
		default:
			c.Printf("%s: done\n", j.ID)
			printJobResult(c, j)
		}
	})
	if errors.Is(err, bench.ErrBusy) {
		c.Printf("another benchmark worker is running; it will pick the job up\n")
		return nil
	}
	return err
}

// DaemonBenchWait, set inside the daemon, hands a job to its worker and
// relays the worker's log to w until that job is done.
var DaemonBenchWait func(ctx context.Context, id string, w io.Writer) (bench.Job, error)

// mineWork works a benchmark of your own code and waits for it: in the
// daemon through its worker (so it never runs beside team jobs), else here.
func mineWork(c *Ctx, a *app.App, j bench.Job) error {
	if DaemonBenchWait != nil {
		done, err := DaemonBenchWait(c, j.ID, c.Stderr)
		if err != nil {
			return err
		}
		printJobResult(c, done)
		if done.Error != "" {
			return errors.New(done.Error)
		}
		return nil // the daemon's worker updated the README
	}
	if err := benchWork(c, a); err != nil {
		return err
	}
	if a.Config.Profile.ReadmeStats {
		readmeAfter(c, a, j.Year)
	}
	return nil
}

// readmeAfter updates the year's README stats table and says so.
func readmeAfter(c *Ctx, a *app.App, year int) {
	changed, err := a.UpdateReadme(year)
	switch {
	case err != nil:
		fmt.Fprintf(c.Stderr, "warning: README stats: %v\n", err)
	case changed:
		c.Printf("README: stars and times updated in %s (not committed yet: each commit aoc makes carries the table of its own code)\n", filepath.Join(a.Config.RepoFor(year, "", c.home()), "README.md"))
	}
}

// printLocal prints the local benchmark history of a day, newest code
// first, n versions per solution and part. It reports whether there was any.
func printLocal(c *Ctx, a *app.App, year, day, n int) bool {
	rs, err := bench.ReadLocal(a.DataDir(), year, day)
	if err != nil || len(rs) == 0 {
		return false
	}
	c.Printf("%s", localTable(bench.History(rs, n)))
	return true
}

// localTable is the history as printLocal shows it. A nondeterministic
// version's times are marked (!) and explained under its row: its runs
// printed different answers, so they timed different work.
func localTable(vs []bench.Version) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%-10s %-4s %-26s %-10s %-21s %-12s %s\n", "SOLUTION", "PART", "CODE", "MEDIAN", "RANGE", "VERDICT", "WHEN")
	odd, solve, fellBack, older := false, false, false, false
	for _, v := range vs {
		med, rng := "-", "-"
		if v.Runs > 0 {
			med, rng = dur(&v.MedianNS), dur(&v.LoNS)+"–"+dur(&v.HiNS)
			switch v.Timing {
			case runs.TimingHarness:
				med, solve = med+" ⏱", true
			case runs.TimingProcess:
				med, fellBack = med+" ~", true
			}
			if v.Nondeterministic {
				med, rng = med+" !", rng+" !"
			}
		}
		verdict := strings.ReplaceAll(v.Verdict, "_", " ")
		if !v.Canonical {
			verdict += " ≈"
		}
		if v.Team {
			verdict += " ⇡"
		}
		if !v.Personal {
			verdict += " *"
		}
		if v.OlderMethod {
			verdict, older = verdict+" °", true
		}
		fmt.Fprintf(&b, "%-10s %-4d %-26s %-10s %-21s %-12s %s\n", v.Solution, v.Part, v.Code, med, rng, verdict, v.At.Local().Format("Jan 2 15:04"))
		if v.Nondeterministic {
			odd = true
			fmt.Fprintf(&b, "  ⚠ nondeterministic: its runs printed different answers (%s); the times are unreliable\n", v.Differs)
		}
		if v.Timing == runs.TimingProcess && v.Runs > 0 {
			note := v.TimingNote
			if note == "" {
				note = "timing harness: not used"
			}
			fmt.Fprintf(&b, "  ~ %s\n", note)
		}
	}
	fmt.Fprintf(&b, "median and range (without the fastest and slowest) of the measured runs on your input · ≈ benchmark gate failed (not comparable) · ⇡ also in the team's stats · * not your input")
	if solve {
		fmt.Fprintf(&b, " · ⏱ the solve call alone (aoc's timing harness), not the process")
	}
	if fellBack {
		fmt.Fprintf(&b, " · ~ the timing harness was asked for, but this is the process's time")
	}
	if odd {
		fmt.Fprintf(&b, " · ! unreliable: the code did different work between runs")
	}
	if older {
		fmt.Fprintf(&b, " · ° older method (each warmup in its own VM): not comparable; aoc bench measures it again")
	}
	b.WriteString("\n")
	return b.String()
}

func printJobResult(c *Ctx, j bench.Job) {
	if j.Error != "" {
		c.Printf("    error: %s\n", j.Error)
	}
	s := j.Summary
	if s == nil {
		return
	}
	var vs []string
	for v, n := range s.Verdicts {
		vs = append(vs, fmt.Sprintf("%d %s", n, strings.ReplaceAll(v, "_", " ")))
	}
	sort.Strings(vs)
	line := fmt.Sprintf("    %d entries: %d ran, %d had results", s.Entries, s.Ran, s.Cached)
	if len(vs) > 0 {
		line += " (" + strings.Join(vs, ", ") + ")"
	}
	c.Printf("%s; %s\n", line, s.Bench)
	for _, b := range s.Broken {
		c.Printf("    ✗ %s\n", b)
	}
	for _, sk := range s.Skipped {
		c.Printf("    skipped %s\n", sk)
	}
	switch {
	case s.Pushed:
		c.Printf("    results pushed (%s)\n", short(s.Commit))
	case s.Commit != "":
		c.Printf("    results committed locally (%s), not pushed\n", short(s.Commit))
	}
}

// staleBench is aoc bench -stale: the year's stale parts with their
// reasons and what is left out with its reason; then, unless a dry run,
// one confirmation and one job over every day, waited for like aoc bench
// DAY. -all (o.All) adds the left-out parts that are solved.
func staleBench(c *Ctx, o stale.Options, dry, noTeam bool) error {
	year, err := c.Year()
	if err != nil {
		return err
	}
	a, err := c.App()
	if err != nil {
		return err
	}
	s, err := a.StaleBench(year, o)
	if err != nil {
		return err
	}
	printStale(c, s)
	if dry || s.Count() == 0 {
		return nil
	}
	if c.Confirm == nil {
		return errors.New("a stale re-bench needs confirmation from a terminal (or -dry-run to list it)")
	}
	ok, err := c.Confirm(s.Confirm())
	if err != nil {
		return err
	}
	if !ok {
		c.Printf("nothing queued\n")
		return nil
	}
	if err := ensureVM(c, a); err != nil {
		return err
	}
	j, err := a.StaleJob(s)
	if err != nil {
		return err
	}
	j.Mine.NoTeam = noTeam
	got, err := a.BenchQueue().Request(j)
	if err != nil {
		return err
	}
	verb := "re-benchmarking"
	if s.All {
		verb = "benchmarking"
	}
	c.Printf("%s %d, %s: %s\n", verb, year, s.What(), got.Note())
	return mineWork(c, a, got.Job)
}

// printStale lists a stale re-bench in two groups: the stale parts with
// their reasons, then the parts that are not current but left out, with
// why (+: -all benchmarks it anyway); the parts not solved last, never
// offered. With -all, the job both groups make.
func printStale(c *Ctx, s app.Stale) {
	if s.Parts == 0 {
		c.Printf("stale benchmarks, %d: nothing is stale\n", s.Year)
	} else {
		c.Printf("stale benchmarks, %d: %s, %s\n", s.Year, s.Summary, app.EstimateText(s.Estimate))
		for _, u := range s.Units {
			c.Printf("  %-14s %s (%d measurement%s)\n", stale.Name(u.Day, u.Part, u.Solution), u.Why, u.Measurements, plural(u.Measurements))
		}
	}
	var left, unsolved []stale.Excluded
	for _, x := range s.Excluded {
		if x.Code == stale.NotSolved {
			unsolved = append(unsolved, x)
		} else {
			left = append(left, x)
		}
	}
	if len(left) > 0 {
		c.Printf("not current, left out: %d part%s; + -all benchmarks it anyway (%d part%s, %d measurement%s)\n", len(left), plural(len(left)),
			s.Anyway, plural(s.Anyway), s.AnywayMeasurements, plural(s.AnywayMeasurements))
		for _, x := range left {
			mark := " "
			if x.Anyway {
				mark = "+"
			}
			c.Printf("  %s %-14s %s\n", mark, stale.Name(x.Day, x.Part, x.Solution), x.Why)
		}
	}
	if len(unsolved) > 0 {
		c.Printf("not solved, never benchmarked by -stale:\n")
		for _, x := range unsolved {
			c.Printf("    %-14s %s\n", stale.Name(x.Day, x.Part, x.Solution), x.Why)
		}
	}
	if s.Unknown > 0 {
		c.Printf("%d part%s unknown: measured from uncommitted code before benchmarks recorded their own code; -all (or aoc bench DAY) measures them\n", s.Unknown, plural(s.Unknown))
	}
	if s.All {
		c.Printf("-all: %s, %s\n", s.AllSummary, app.EstimateText(s.AllEstimate))
	} else if s.AllParts > s.Parts {
		c.Printf("aoc bench -stale -all: %s, %s\n", s.AllSummary, app.EstimateText(s.AllEstimate))
	}
}
