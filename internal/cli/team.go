package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Systemctl is the systemctl binary `aoc team timer` runs (tests replace it).
var Systemctl = "systemctl"

func init() {
	register(&Command{
		Name: "team", Summary: "the team's stats repo: sync, status, leaderboard poller",
		Usage: "status|sync|poll|timer",
		Sub: []*Command{
			{
				Name: "status", Summary: "show the team data held locally (no network)",
				Usage: "[-year Y]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, year, err := teamApp(c)
						if err != nil {
							return err
						}
						printTeam(c, a, year)
						return nil
					}
				},
			},
			{
				Name: "sync", Summary: "fetch the stats repo with git (your own credentials)",
				Usage: "[-year Y]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, year, err := teamApp(c)
						if err != nil {
							return err
						}
						st, err := a.Team().Sync(c)
						if err != nil {
							return errors.New(team.Describe(st))
						}
						c.Printf("%s at %s\n", team.Describe(st), short(st.Head))
						printTeam(c, a, year)
						return nil
					}
				},
			},
			{
				Name: "poll", Summary: "maintainers: snapshot the private leaderboard into the stats repo and push it",
				Usage: "[-year Y] [-no-push]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					noPush := fs.Bool("no-push", false, "commit locally only")
					return func(args []string) error {
						a, year, err := teamApp(c)
						if err != nil {
							return err
						}
						return pollTeam(c, a, year, !*noPush)
					}
				},
			},
			{
				Name: "timer", Summary: "maintainers: install the poller as a systemd user timer",
				Usage: "[-remove] [-print]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					remove := fs.Bool("remove", false, "disable and remove the timer")
					show := fs.Bool("print", false, "print the units instead of installing them")
					return func(args []string) error {
						return teamTimer(c, *remove, *show)
					}
				},
			},
		},
	})
}

func teamApp(c *Ctx) (*app.App, int, error) {
	a, err := c.App()
	if err != nil {
		return nil, 0, err
	}
	year, err := c.Year()
	if err != nil {
		return nil, 0, err
	}
	if a.Config.Profile.Team.Repo == "" {
		return nil, 0, errors.New("no team configured: set [team] repo = \"<git URL of the stats repo>\" in the profile")
	}
	return a, year, nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// TeamView builds the Team view for a year from local data only.
func TeamView(a *app.App, year int) team.View {
	return team.Build(a.Team(), year, a.Calendar.DaysIn(year), a.Clock.Now(), version.Version)
}

func printTeam(c *Ctx, a *app.App, year int) {
	v := TeamView(a, year)
	c.Printf("stats repo: %s\n", v.URL)
	c.Printf("sync: %s\n", team.Describe(v.Sync))
	if v.Stale {
		c.Printf("showing data from the last successful sync (%s)\n", v.Sync.SyncedAt.Format(time.RFC3339))
	}
	if !v.HasData {
		c.Printf("no team data yet\n")
		return
	}
	for _, p := range v.Problems {
		c.Printf("problem: %s\n", p)
	}
	if v.NeedUpdate != "" {
		c.Printf("the team needs %s (you have %s): aoc update\n", v.NeedUpdate, version.Version)
		checkNow(c)
	}
	name := v.Name
	if name == "" {
		name = "team"
	}
	board := "no leaderboard snapshot for " + fmt.Sprint(year)
	if v.Board != nil {
		board = "leaderboard " + v.Board.ID + " as of " + v.Board.FetchedAt.Format(time.RFC3339)
	}
	c.Printf("%s, %d: %d members; %s\n", name, year, len(v.Members), board)
	for _, m := range v.Members {
		stars := "-"
		switch m.Board {
		case "on":
			stars = fmt.Sprintf("%d*", m.Stars)
		case "no_id":
			stars = "(no aoc_id in team.toml)"
		case "absent":
			stars = "(not on the leaderboard)"
		}
		bench := ""
		if n := len(m.Bench); n > 0 {
			bench = fmt.Sprintf("  bench: %d days", n)
		}
		c.Printf("  %-16s %s%s\n", m.Name, stars, bench)
	}
	if len(v.Others) > 0 {
		c.Printf("  + %d on the leaderboard but not in team.toml\n", len(v.Others))
	}
}

func pollTeam(c *Ctx, a *app.App, year int, push bool) error {
	gw, err := a.Gateway()
	if err != nil {
		return err
	}
	fetch := func(ctx context.Context, year int, id string) ([]byte, time.Time, error) {
		r, err := gw.Leaderboard(ctx, year, id)
		return r.BodyBytes, r.FetchedAt, err
	}
	res, err := team.Poll(c, a.Team(), fetch, year, a.Config.Profile.Leaderboard, push)
	if err != nil {
		if errors.Is(err, store.ErrNewerSchema) {
			return err
		}
		return fmt.Errorf("poll: %w", err)
	}
	switch {
	case !res.Changed:
		c.Printf("leaderboard %s (%d): unchanged, %d members, %d stars\n", res.Leaderboard, year, res.Members, res.Stars)
	case res.Pushed:
		c.Printf("leaderboard %s (%d): committed and pushed %s (%d members, %d stars)\n", res.Leaderboard, year, short(res.Commit), res.Members, res.Stars)
	default:
		c.Printf("leaderboard %s (%d): committed %s locally, not pushed; the next sync discards it\n", res.Leaderboard, year, short(res.Commit))
	}
	return nil
}

func teamTimer(c *Ctx, remove, show bool) error {
	return installTimer(c, remove, show, "every 15 minutes in December, daily otherwise", func(exe string, env map[string]string) team.Unit {
		svc := team.Unit{Name: team.TimerName}
		svc.Description, svc.TimerDescription = "aoc: snapshot the team's private leaderboard into the stats repo",
			"aoc: poll the team leaderboard (every 15 minutes in December, daily otherwise)"
		svc.Exe, svc.Args, svc.Env = exe, "team poll", env
		svc.Calendars = []string{"*-12-* *:07/15:00", "*-01..11-* 06:07:00"}
		return svc
	})
}

// installTimer writes, enables, prints or removes a systemd user timer.
func installTimer(c *Ctx, remove, show bool, schedule string, unit func(exe string, env map[string]string) team.Unit) error {
	cfgHome := c.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" || !filepath.IsAbs(cfgHome) {
		home := c.Getenv("HOME")
		if home == "" {
			return errors.New("HOME is not set")
		}
		cfgHome = filepath.Join(home, ".config")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	env := map[string]string{}
	for _, k := range []string{"AOC_CONFIG_DIR", "AOC_DATA_DIR", "AOC_CACHE_DIR"} {
		env[k] = c.Getenv(k)
	}
	u := unit(exe, env)
	dir := team.UnitDir(cfgHome)
	svcPath := filepath.Join(dir, u.Name+".service")
	tmrPath := filepath.Join(dir, u.Name+".timer")
	if remove {
		if !show {
			runSystemctl(c, "disable", "--now", u.Name+".timer")
		}
		for _, p := range []string{tmrPath, svcPath} {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		runSystemctl(c, "daemon-reload")
		c.Printf("removed %s\n", u.Name+".timer")
		return nil
	}
	svc, tmr := team.UnitsFor(u)
	if show {
		c.Printf("# %s\n%s\n# %s\n%s", svcPath, svc, tmrPath, tmr)
		return nil
	}
	if a, _, err := teamApp(c); err != nil {
		return err
	} else if a.BaseURL != "" {
		return errors.New("refusing to install a timer against a fake server (AOC_BASE_URL is set)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for p, body := range map[string]string{svcPath: svc, tmrPath: tmr} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
	}
	if err := runSystemctl(c, "daemon-reload"); err != nil {
		return err
	}
	if err := runSystemctl(c, "enable", "--now", u.Name+".timer"); err != nil {
		return err
	}
	c.Printf("installed %s (%s); logs: journalctl --user -u %s\n", u.Name+".timer", schedule, u.Name)
	return nil
}

func runSystemctl(c *Ctx, args ...string) error {
	out, err := exec.CommandContext(c, Systemctl, append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
