package cli

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	timingharness "github.com/PeterDeKok/adventofcode-runner-2026/internal/harness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runner"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

func init() {
	register(&Command{
		Name: "profile",
		Runs: true,
		Summary: "where a solution's time goes: solve in a loop with pprof (dev VM, or -native), heaviest paths, facts, " +
			"flame graphs and the diff against the last committed code; not a benchmark",
		Usage: "[-year Y] [-part P] [-s NAME] [-input mine|ID] [-samples N] [-native] [-repo DIR] [-timeout D] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "part 1 or 2 (default: the first part not yet solved)")
			fs.IntVar(part, "p", 0, "short for -part")
			sol := fs.String("solution", "", "which of the day's solutions (default main)")
			fs.StringVar(sol, "s", "", "short for -solution")
			input := fs.String("input", "mine", "the input: mine, or a stored input's ID prefix (a sample, someone's input)")
			samples := fs.Int("samples", timingharness.DefaultSamples, "CPU samples to collect (100 per second of CPU): the loop runs until about this many, or until the time limit is near")
			repo := fs.String("repo", "", "solution repo (default: profile `repo`, else the current directory)")
			timeout := fs.Duration("timeout", 10*time.Minute, "time limit per phase (the loop stops well before it)")
			native := fs.Bool("native", false, "this machine's toolchain instead of the dev VM")
			return func(args []string) error {
				year, d, _, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				if *samples < 1 {
					return usageErr("-samples must be at least 1")
				}
				if *sol == "all" {
					return usageErr("-s all: a profile is of one solution")
				}
				a, _ := c.App()
				p, err := c.defaultPart(year, d, *part)
				if err != nil {
					return err
				}
				r := a.Runner(*timeout, func(f string, args ...any) { fmt.Fprintf(c.Stderr, f, args...) })
				ex, err := runExecutor(c, a, *native, false)
				if err != nil {
					return err
				}
				r.Exec = ex
				if recipes, _, err := vmRecipes(c, a, false); err == nil {
					r.Profilers = func(name string) []string { return recipes[name].Recipe.Profilers }
				}
				out, err := r.Profile(c, runner.ProfileRequest{Year: year, Day: d, Part: p, Solution: *sol, Input: *input, Samples: *samples,
					RepoDir: a.Config.RepoFor(year, *repo, c.home())})
				printWarnings(c, out.Warnings)
				if err != nil {
					if errors.Is(err, runner.ErrNoProfiler) {
						return fmt.Errorf("%w (executors.toml profilers)", err)
					}
					return err
				}
				printProfile(c, out)
				if out.Run.Report == nil {
					return errors.New("the profile run failed")
				}
				return nil
			}
		},
	})
}

// printProfile is aoc profile's output: never the answer or the input.
func printProfile(c *Ctx, out runner.ProfileOutcome) {
	if h := out.Head; h != nil {
		if h.Report != nil {
			c.Printf("HEAD profiled first as the baseline: %s, %s\n", profile.CallsText(h.Report.Meta), h.Record.Profile.Repeatable)
		} else {
			c.Printf("HEAD profiled first as the baseline, and failed: %s\n", h.Record.Reason)
		}
	}
	rec, rep := out.Run.Record, out.Run.Report
	if rep == nil {
		c.Printf("profile of %s failed: %s\n", profileWhat(rec), orDash(rec.Reason))
		if rec.Files > 0 || out.Run.Dir != "" {
			c.Printf("  files: %s\n", out.Run.Dir)
		}
		return
	}
	m := rep.Meta
	c.Printf("profile of %s — %s\n", profileWhat(rec), whereLabel(rec))
	c.Printf("  calls          %s\n", profile.CallsText(m))
	c.Printf("  samples        %s\n", profile.SamplesText(rep))
	c.Printf("  repeatability  %s\n", profile.RepeatableText(m))
	c.Printf("  solve          %s per call, median of the loop (profiled, not a benchmark)\n", profile.Dur(m.MedianNS))
	c.Printf("  verdict        %s\n", rec.Verdict)
	if len(rep.Paths) > 0 {
		c.Printf("heaviest paths:\n")
		for i, p := range rep.Paths {
			if i == 5 {
				break
			}
			c.Printf("  %-60s %6.1f%%\n", p.Text(), p.Share*100)
		}
	}
	if len(rep.Hot) > 0 {
		c.Printf("hot functions:\n")
		for i, f := range rep.Hot {
			if i == 5 {
				break
			}
			c.Printf("  %-24s %s\n", f.Display, profile.FuncFacts(f, rep.HasAllocs))
		}
	}
	if len(rep.Patterns) > 0 {
		c.Printf("patterns:\n")
		for i, p := range rep.Patterns {
			if i == 5 {
				break
			}
			c.Printf("  %s\n", p.Text())
		}
	}
	c.Printf("baseline: %s\n", profile.BaselineText(rep.Baseline))
	if d := rep.Diff; d != nil {
		c.Printf("diff: %s\n", d.Headline())
		for i, x := range d.Funcs {
			if i == 3 {
				break
			}
			c.Printf("  %s\n", x.Text())
		}
	}
	for _, n := range rep.Notes {
		c.Printf("note: %s\n", n)
	}
	report, _ := filepath.Abs(filepath.Join(out.Run.Dir, profile.ReportFile))
	c.Printf("report: %s\n", report)
}

func profileWhat(rec runs.Record) string {
	sol := rec.Solution
	if sol == "" {
		sol = contract.Main
	}
	in := "your input"
	switch {
	case rec.InputKind == "sample":
		in = "sample " + rec.Input[:min(10, len(rec.Input))]
	case !rec.Personal:
		in = "input " + rec.Input[:min(10, len(rec.Input))]
	}
	return fmt.Sprintf("%d day %d part %d (%s) · %s", rec.Year, rec.Day, rec.Part, sol, in)
}

func whereLabel(rec runs.Record) string {
	switch rec.Mode {
	case "native":
		return "this machine (native), not a benchmark"
	case "vm-dev":
		return "dev VM, not a benchmark"
	}
	return rec.Mode + ", not a benchmark"
}
