package cli

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
)

// ErrCommitRefused is a plan that cannot be committed: a refusal (an input
// or answer in a file, a merge in progress, foreign staged changes) or
// something missing from the request.
var ErrCommitRefused = errors.New("not committed")

func init() {
	register(&Command{
		Name:    "commit",
		Summary: "commit a part's code in the year's repo: a conventional subject (solution: the puzzle's title) and git trailers (runtime, solve times)",
		Usage:   "[-year Y] [-p 1|2] [-type solution|fix|perf|draw|refactor|lib|measure|repo] [-s NAME] [-m SUMMARY] [-lib SUMMARY] DAY | -type repo -m SUMMARY | -all [-lib SUMMARY]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "part 1 or 2 (default: the newest accepted part, else 1)")
			fs.IntVar(part, "p", 0, "short for -part")
			typ := fs.String("type", "", "solution, fix, perf, draw, refactor, lib, measure or repo (default: suggested from what changed; needed when nothing suggests one)")
			msg := fs.String("m", "", "the summary (fix, perf, draw, refactor, lib, repo), or a body for a solution or measure commit")
			all := fs.Bool("all", false, "catch up: every accepted part without a solution commit, one commit per day, in day order")
			lib := fs.String("lib", "", "the summary of the lib commit that goes first when shared code changed")
			sol := fs.String("solution", "", "the solution whose runtime the trailers carry (default main)")
			fs.StringVar(sol, "s", "", "short for -solution")
			exclude := fs.String("exclude", "", "paths to leave out, comma-separated (the dashboard's unticked files)")
			ack := fs.String("ack", "", "warning codes already acknowledged elsewhere, comma-separated (the dashboard's dialog)")
			fp := fs.String("plan", "", "the plan's fingerprint as it was shown: refuse if it changed since (the dashboard)")
			yes := fs.Bool("yes", false, "do not ask before committing (the dashboard's dialog was the question)")
			return func(args []string) error {
				var year, d int
				var rest []string
				var err error
				if *all || (*typ == commit.TypeRepo && *day == 0 && len(args) == 0) {
					// No day: a catch-up is about the year, a repo
					// commit about none of its days.
					year, err = c.Year()
					rest = args
				} else {
					year, d, rest, err = c.dayArg(*day, args)
				}
				if err != nil {
					return err
				}
				if *all && (*day != 0 || len(rest) > 0 || *part != 0 || *typ != "" || *msg != "") {
					return usageErr("-all takes no day, -part, -type or -m: every waiting part is a solution commit")
				}
				if len(rest) > 0 {
					return usageErr("unexpected %q (a summary goes in -m)", strings.Join(rest, " "))
				}
				if *part != 0 && *part != 1 && *part != 2 {
					return usageErr("-part must be 1 or 2")
				}
				if *typ != "" && !commit.KnownType(*typ) {
					return usageErr("unknown -type %q", *typ)
				}
				a, err := c.App()
				if err != nil {
					return err
				}
				req := commit.Request{Day: d, Part: *part, Type: *typ, Solution: *sol, Note: *msg, Lib: *lib, Exclude: splitList(*exclude)}
				plan := a.PlanCommit
				if *all {
					plan = a.PlanCatchUp
				}
				draft, err := plan(c, year, req)
				if err != nil {
					return err
				}
				p := draft.Plan
				printPlan(c, draft.Repo, p)
				if *fp != "" && *fp != p.Fingerprint {
					return fmt.Errorf("%w: the plan changed since it was shown (files or measurements changed); look again", ErrCommitRefused)
				}
				if len(p.Refusals) > 0 {
					return fmt.Errorf("%w: %s", ErrCommitRefused, strings.Join(p.Refusals, "; "))
				}
				if len(p.Needs) > 0 {
					return fmt.Errorf("%w: needs %s", ErrCommitRefused, strings.Join(p.Needs, "; "))
				}
				if open := p.Unacknowledged(splitList(*ack)); len(open) > 0 {
					if c.Confirm == nil {
						return errors.New("committing with warnings needs confirmation from a terminal")
					}
					ok, err := c.Confirm(fmt.Sprintf("⚠ %d warning%s above: commit anyway?", len(open), plural(len(open))))
					if err != nil {
						return err
					}
					if !ok {
						c.Printf("not committed\n")
						return nil
					}
				}
				if !*yes {
					if c.Confirm == nil {
						return errors.New("committing needs confirmation from a terminal (or -yes)")
					}
					n := len(p.Commits)
					ok, err := c.Confirm(fmt.Sprintf("Commit %s in %s?", countCommits(n), draft.Repo))
					if err != nil {
						return err
					}
					if !ok {
						c.Printf("not committed\n")
						return nil
					}
				}
				made, err := a.MakeCommits(c, draft)
				for _, m := range made {
					c.Printf("committed %s %s\n", m.Hash, m.Subject)
				}
				if err != nil {
					if len(made) > 0 {
						return fmt.Errorf("%w; the index is as it was before that commit, and the %s above stay", err, countCommits(len(made)))
					}
					return fmt.Errorf("%w; the index is as it was", err)
				}
				return nil
			}
		},
	})
}

func countCommits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

var statusLetter = map[string]string{"added": "A", "modified": "M", "deleted": "D"}

// printPlan shows what would be committed, message by message: the
// commits in order with their files and trailers, what stays out, the
// warnings, and what stops it.
func printPlan(c *Ctx, repo string, p commit.Plan) {
	switch {
	case p.All:
		days := make([]string, len(p.Days))
		for i, d := range p.Days {
			days[i] = strconv.Itoa(d)
		}
		what := "nothing waiting"
		if len(days) > 0 {
			what = fmt.Sprintf("day%s %s", plural(len(days)), strings.Join(days, ", "))
		}
		c.Printf("catch-up · %s · %s\n%s · plan %s\n", what, countCommits(len(p.Commits)), repo, p.Fingerprint)
		printCommits(c, p)
		return
	case p.Type == commit.TypeRepo && p.Day == 0:
		c.Printf("repo-level files · repo\n%s · plan %s\n", repo, p.Fingerprint)
		printCommits(c, p)
		return
	}
	if p.Type == "" {
		c.Printf("day %d part %d · no type suggested (%s): pick one with -type\n", p.Day, p.Part, p.Why)
		for _, t := range commit.Types {
			c.Printf("    %-9s %s\n", t.Name, t.Use)
		}
		for _, n := range p.Needs {
			c.Printf("✗ needs %s\n", n)
		}
		return
	}
	why := "suggested: " + p.Why
	switch {
	case p.Suggested == "":
		why = "nothing suggested: " + p.Why
	case p.Type != p.Suggested:
		why = fmt.Sprintf("suggested was %s: %s", p.Suggested, p.Why)
	}
	c.Printf("day %d part %d · %s (%s)\n%s · plan %s\n", p.Day, p.Part, p.Type, why, repo, p.Fingerprint)
	printCommits(c, p)
}

// printCommits is the plan below its first line: the commits, what stays
// out, the warnings, and what stops it.
func printCommits(c *Ctx, p commit.Plan) {
	for i, cm := range p.Commits {
		subject := cm.Subject()
		if cm.Summary == "" {
			subject += "(a summary is needed)"
		}
		c.Printf("\n%d/%d %s\n", i+1, len(p.Commits), subject)
		if b := strings.TrimSpace(cm.Body); b != "" {
			for _, l := range strings.Split(b, "\n") {
				c.Printf("    %s\n", l)
			}
		}
		for _, f := range cm.Files {
			note := ""
			if cm.Stats != nil && cm.Stats.Path == f.Path {
				note = " (stats table of this commit's code)"
			}
			c.Printf("    %s %s%s\n", statusLetter[f.Status], f.Path, note)
		}
		if cm.Empty {
			c.Printf("    (no files: a commit that only records)\n")
		}
		for _, t := range cm.Trailers {
			c.Printf("    %s: %s\n", t.Key, t.Value)
		}
	}
	if len(p.Others) > 0 {
		var items []string
		for _, o := range p.Others {
			items = append(items, fmt.Sprintf("%s (%s)", o.Path, o.Why))
		}
		c.Printf("\nnot included: %s\n", strings.Join(items, " · "))
	}
	if len(p.Warnings) > 0 || len(p.Refusals) > 0 || len(p.Needs) > 0 {
		c.Printf("\n")
	}
	for _, w := range p.Warnings {
		c.Printf("⚠ %s: %s\n", w.Code, w.Text)
	}
	if p.NoBenchmark && p.All {
		c.Printf("no benchmark of some days' code (the no_benchmark warnings): their Runtime is the fastest run; `%s` and the like first for a real one\n", p.Bench)
	} else if p.NoBenchmark {
		c.Printf("no benchmark of %s: run `%s` first for a real Runtime, or commit with the fastest run\n", commit.BenchOf(p.BenchParts), p.Bench)
	}
	if p.SpeedupHint != "" {
		c.Printf("%s\n", p.SpeedupHint)
	}
	if p.Stale > 0 {
		c.Printf("%d part%s went stale only through shared code (%s): `aoc bench -stale` first puts their times in these commits' stats tables\n", p.Stale, plural(p.Stale), p.StaleSummary)
	}
	for _, r := range p.Refusals {
		c.Printf("✗ refused: %s\n", r)
	}
	for _, n := range p.Needs {
		c.Printf("✗ needs %s\n", n)
	}
}
