package cli

import (
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
)

func init() {
	register(&Command{
		Name: "bench", Summary: "maintainers: benchmark teammates' code in VMs and push the results to the stats repo",
		Usage: "run|jobs",
		Sub: []*Command{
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
						j, err = a.BenchQueue().Add(j)
						if err != nil {
							return err
						}
						c.Printf("queued %s\n", j)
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
