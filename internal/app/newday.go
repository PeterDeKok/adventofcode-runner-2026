package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
)

// ScaffoldOptions are the templates' options for a year's repo (managed
// level only): the profile's language and layout, the repo RepoFor picks.
func (a *App) ScaffoldOptions(year int, explicitRepo, home string) (scaffold.Options, error) {
	p := a.Config.Profile
	if p.Level != "" && p.Level != config.LevelManaged {
		return scaffold.Options{}, fmt.Errorf("aoc new scaffolds managed repos; your profile says level = %q", p.Level)
	}
	if p.Lang == "" {
		return scaffold.Options{}, errors.New("no template language in the profile; run `aoc setup`")
	}
	repo, err := filepath.Abs(a.Config.RepoFor(year, explicitRepo, home))
	if err != nil {
		return scaffold.Options{}, err
	}
	layout := p.Layout
	if layout == "" {
		layout = config.DefaultLayout
	}
	return scaffold.Options{Repo: repo, Lang: p.Lang, Layout: layout, Year: year, GitHub: p.GitHub}, nil
}

// RepoStart is what EnsureRepo did to start a year's repo.
type RepoStart struct {
	Files   []string // created, relative to the repo (none: it had an aoc.toml)
	GitInit bool     // git init ran
	GitErr  error    // git init failed (the files are there regardless)
}

// EnsureRepo starts a year's repo when it has no aoc.toml yet (one repo
// per year: the first day of another year starts its repo): the templates'
// repo files, then git init unless it is inside a work tree already.
func EnsureRepo(o scaffold.Options) (RepoStart, error) {
	var rs RepoStart
	if _, err := os.Stat(filepath.Join(o.Repo, "aoc.toml")); !errors.Is(err, os.ErrNotExist) {
		return rs, nil
	}
	files, err := scaffold.InitRepo(o)
	rs.Files = files
	if err != nil {
		return rs, err
	}
	if !InsideGit(o.Repo) {
		if _, err := exec.LookPath("git"); err == nil {
			if out, err := exec.Command("git", "-C", o.Repo, "init", "-q").CombinedOutput(); err != nil {
				rs.GitErr = fmt.Errorf("git init: %v %s", err, out)
			} else {
				rs.GitInit = true
			}
		}
	}
	return rs, nil
}

// InsideGit reports whether dir is inside a git work tree.
func InsideGit(dir string) bool {
	if _, err := exec.LookPath("git"); err != nil {
		return false
	}
	return exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil
}

// NewDayResult is what NewDay did.
type NewDayResult struct {
	Repo  string    // the year's repo (absolute)
	Dir   string    // the day's directory, relative to the repo
	Start RepoStart // the repo was started first (Files empty: it existed)
	Files []string  // created, relative to the repo (none: the day had them all)
}

// NewDay is `aoc new DAY`: the day's code from the templates, creating only
// what is missing (never overwriting), and the year's repo first if it has
// none. The daemon's code before unlock does exactly the same.
func (a *App) NewDay(year, day int, explicitRepo, home string) (NewDayResult, error) {
	o, err := a.ScaffoldOptions(year, explicitRepo, home)
	if err != nil {
		return NewDayResult{}, err
	}
	res := NewDayResult{Repo: o.Repo, Dir: a.Config.Profile.DayDir(day)}
	if res.Start, err = EnsureRepo(o); err != nil {
		return res, err
	}
	res.Files, err = scaffold.NewDay(o, day)
	return res, err
}

// TemplateDayHash is the day's code hash (repofiles, the one runs record)
// with the day's directory as `aoc new DAY` would leave it: the repo as it
// is now, the day holding exactly the untouched templates. It comes from
// the same templates NewDay writes, so it matches a day nobody has edited
// yet. "" when there are no templates to compare with (not a managed
// repo, no contract).
func (a *App) TemplateDayHash(year, day int, repo, home string) string {
	o, err := a.ScaffoldOptions(year, repo, home)
	if err != nil {
		return ""
	}
	files, err := scaffold.DayFiles(o, day)
	if err != nil {
		return ""
	}
	c, err := contract.Find(o.Repo)
	if err != nil {
		return ""
	}
	return repofiles.TemplateDayHash(c, day, files)
}
