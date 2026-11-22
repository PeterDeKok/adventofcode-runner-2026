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
		Usage: "status|sync|poll",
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
				Daemon: true,
				Usage:  "[-year Y] [-no-push]",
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

// InstallUserService writes and enables (or removes) a systemd user
// service, e.g. the daemon at login. show prints the unit instead.
func InstallUserService(c *Ctx, name, unit string, remove, show bool) error {
	cfgHome := c.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" || !filepath.IsAbs(cfgHome) {
		home := c.Getenv("HOME")
		if home == "" {
			return errors.New("HOME is not set")
		}
		cfgHome = filepath.Join(home, ".config")
	}
	path := filepath.Join(cfgHome, "systemd", "user", name+".service")
	if show {
		c.Printf("# %s\n%s", path, unit)
		return nil
	}
	if remove {
		runSystemctl(c, "disable", name+".service")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		runSystemctl(c, "daemon-reload")
		c.Printf("removed %s\n", name+".service")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return err
	}
	if err := runSystemctl(c, "daemon-reload"); err != nil {
		return err
	}
	if err := runSystemctl(c, "enable", name+".service"); err != nil {
		return err
	}
	c.Printf("enabled %s: it starts when you log in\n", name+".service")
	return nil
}

func runSystemctl(c *Ctx, args ...string) error {
	out, err := exec.CommandContext(c, Systemctl, append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
