package cli

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// BenchTimerName is the systemd user unit of the benchmark timer.
const BenchTimerName = "aoc-bench"

// fullJobEvery is how often `bench tick` queues a full scheduled job.
const fullJobEvery = 24 * time.Hour

func init() {
	register(&Command{
		Name: "bench", Summary: "maintainers: benchmark teammates' code in VMs and push the results to the stats repo",
		Usage: "run|jobs|poll|tick|timer",
		Sub: []*Command{
			{
				Name: "run", Summary: "queue a benchmark job and work the queue now (entries with results are skipped)",
				Usage: "[-year Y] [-member a,b] [-day 1,2] [-force] [-no-push]",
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
			{
				Name: "poll", Summary: "queue a job for each member whose repo has new commits",
				Usage: "[-year Y]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, year, err := benchApp(c)
						if err != nil {
							return err
						}
						_, err = benchPoll(c, a, year)
						return err
					}
				},
			},
			{
				Name: "tick", Summary: "what the timer runs: poll for new commits, queue the daily full job when due, work the queue",
				Usage: "[-year Y]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, year, err := benchApp(c)
						if err != nil {
							return err
						}
						seen := bench.LoadSeen(a.DataDir())
						if now := a.Clock.Now(); now.Sub(seen.LastTimer) >= fullJobEvery {
							j, err := a.BenchQueue().Add(bench.Job{Created: now, Trigger: bench.TriggerTimer, Year: year})
							if err != nil {
								return err
							}
							seen.LastTimer = now
							if err := seen.Save(a.DataDir()); err != nil {
								return err
							}
							c.Printf("queued %s\n", j)
						}
						// Poll after queuing the full job, so it covers new commits.
						if _, err := benchPoll(c, a, year); err != nil {
							return err
						}
						return benchWork(c, a)
					}
				},
			},
			{
				Name: "timer", Summary: "install the benchmark timer (a systemd user timer running `aoc bench tick` every 30 minutes)",
				Usage: "[-remove] [-print]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					remove := fs.Bool("remove", false, "disable and remove the timer")
					show := fs.Bool("print", false, "print the units instead of installing them")
					return func(args []string) error {
						return installTimer(c, *remove, *show, "every 30 minutes: new commits, plus a full job daily", func(exe string, env map[string]string) team.Unit {
							return team.Unit{
								Name: BenchTimerName, Description: "aoc: benchmark teammates' code (queued jobs, new commits, daily full job)",
								TimerDescription: "aoc: benchmark tick every 30 minutes",
								Exe:              exe, Args: "bench tick", Env: env, Calendars: []string{"*:05/30:00"},
							}
						})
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

func benchWork(c *Ctx, a *app.App) error {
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

// benchPoll queues one commit job per member whose repo changed.
func benchPoll(c *Ctx, a *app.App, year int) (bench.Seen, error) {
	st := a.Team()
	if _, err := st.Sync(c); err != nil {
		return bench.Seen{}, fmt.Errorf("stats repo: %w", err)
	}
	f, err := team.ReadFile(st.Dir())
	if err != nil {
		return bench.Seen{}, err
	}
	seen := bench.LoadSeen(a.DataDir())
	changed, problems := bench.PollCommits(c, f.Members, &seen, a.GitEnv)
	for _, p := range problems {
		c.Printf("poll: %s\n", p)
	}
	queued, _ := a.BenchQueue().List(bench.Queued)
	covered := func(h string) bool {
		for _, j := range queued {
			if j.Year == year && (len(j.Days) == 0) && (len(j.Members) == 0 || slices.Contains(j.Members, h)) {
				return true
			}
		}
		return false
	}
	for _, h := range changed {
		if covered(h) {
			c.Printf("new commits from %s: a queued job already covers them\n", h)
			continue
		}
		j, err := a.BenchQueue().Add(bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerCommit, Year: year, Members: []string{h}})
		if err != nil {
			return seen, err
		}
		c.Printf("new commits from %s: queued %s\n", h, j.ID)
	}
	if len(changed) == 0 {
		c.Printf("no new commits (%s members polled)\n", strconv.Itoa(len(f.Members)))
	}
	return seen, seen.Save(a.DataDir())
}
