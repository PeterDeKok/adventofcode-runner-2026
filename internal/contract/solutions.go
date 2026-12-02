package contract

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// Main is the solution every day has.
const Main = "main"

const solutionNameExpr = `[a-z0-9][a-z0-9-]{0,31}`

var solutionNameRe = regexp.MustCompile(`^` + solutionNameExpr + `$`)

// CheckSolutionName validates the name of an extra solution.
func CheckSolutionName(n string) error {
	switch {
	case n == Main || n == "all":
		return fmt.Errorf("solution name %q is reserved", n)
	case !solutionNameRe.MatchString(n):
		return fmt.Errorf("solution name %q: use lowercase letters, digits and -, at most 32", n)
	}
	return nil
}

// checkRel accepts a relative directory pattern inside the repo.
func checkRel(p string) error {
	if p == "" {
		return nil
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~") || slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..") {
		return fmt.Errorf("%q must be a relative path inside the repo", p)
	}
	return nil
}

// DefaultLayout is the day directory when aoc.toml does not say.
const DefaultLayout = "d{dd}"

// DefaultSolutionDir is where an extra solution lives when aoc.toml does not say.
const DefaultSolutionDir = "{daydir}/{solution}"

// ErrSameAsMain refuses an extra solution that would build or run main.
var ErrSameAsMain = errors.New("resolves to the same commands as main")

// dayDir is a day directory's contract file, if any.
type dayDir struct {
	rel  string // day directory, relative to the repo
	file *DayFile
}

// DayDir is the day's directory, relative to the repo.
func (c *Contract) DayDir(day int) string {
	l := DefaultLayout
	if c.toml != nil && c.toml.Layout != "" {
		l = c.toml.Layout
	}
	return strings.NewReplacer("{day}", strconv.Itoa(day), "{dd}", fmt.Sprintf("%02d", day)).Replace(l)
}

// SolutionDir is a solution's directory, relative to the repo.
func (c *Contract) SolutionDir(day int, solution string) string {
	dd := c.DayDir(day)
	if solution == Main || solution == "" {
		return dd
	}
	p := DefaultSolutionDir
	if c.toml != nil && c.toml.SolutionDir != "" {
		p = c.toml.SolutionDir
	}
	return filepath.Clean(strings.NewReplacer("{daydir}", dd, "{solution}", solution,
		"{day}", strconv.Itoa(day), "{dd}", fmt.Sprintf("%02d", day)).Replace(p))
}

// DayFilePath is where the day file lives (it may not exist).
func (c *Contract) DayFilePath(day int) string {
	return filepath.Join(c.Dir, c.DayDir(day), "aoc.toml")
}

func (c *Contract) day(day int) (*dayDir, error) {
	if d, ok := c.days[day]; ok {
		return d, nil
	}
	d := &dayDir{rel: filepath.Join(c.DayDir(day), "aoc.toml")}
	path := filepath.Join(c.Dir, d.rel)
	if c.NoLinks {
		// Every component below the repo must be a plain directory or file.
		cur := c.Dir
		for _, part := range strings.Split(filepath.ToSlash(d.rel), "/") {
			cur = filepath.Join(cur, part)
			st, err := os.Lstat(cur)
			if errors.Is(err, fs.ErrNotExist) {
				break // no day file
			}
			if err != nil {
				return nil, err
			}
			if st.Mode()&fs.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s: a symbolic link", d.rel)
			}
		}
	}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		var f DayFile
		if err := tomlx.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if err := store.CheckSchema(path, f.Schema, Schema); err != nil {
			return nil, err
		}
		d.file = &f
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	if c.days == nil {
		c.days = map[int]*dayDir{}
	}
	c.days[day] = d
	return d, nil
}

// rootDays are the root [day.NN] tables for a day ("7" and "07" both count).
func (f *File) rootDays(day int) []DayFile {
	var keys []string
	for k := range f.Day {
		if n, err := strconv.Atoi(k); err == nil && n == day {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []DayFile
	for _, k := range keys {
		out = append(out, f.Day[k])
	}
	return out
}

func partOf(m map[string]Settings, part int) (Settings, bool) {
	for k, s := range m {
		if n, err := strconv.Atoi(k); err == nil && n == part {
			return s, true
		}
	}
	return Settings{}, false
}

// Layer is one place a setting can come from.
type Layer struct {
	From     string // e.g. "aoc.toml [day.07]", "d07/aoc.toml [solution.fast]"
	Settings Settings
}

// Layers lists the layers for a day, part (0: the day only) and solution,
// from general to specific.
func (c *Contract) Layers(day, part int, solution string) ([]Layer, error) {
	if c.toml == nil {
		return nil, errors.New("only aoc.toml has layers")
	}
	if solution == "" {
		solution = Main
	}
	dd, err := c.day(day)
	if err != nil {
		return nil, err
	}
	f := c.toml
	tag := fmt.Sprintf("%02d", day)
	out := []Layer{{From: "aoc.toml", Settings: Settings{Executor: f.Executor, Build: f.Build, Run: f.Run, Test: f.Test}}}
	roots := f.rootDays(day)
	for _, d := range roots {
		out = append(out, Layer{From: "aoc.toml [day." + tag + "]", Settings: d.settings()})
	}
	if dd.file != nil {
		out = append(out, Layer{From: dd.rel, Settings: dd.file.settings()})
	}
	if part > 0 {
		for _, d := range roots {
			if p, ok := partOf(d.Part, part); ok {
				out = append(out, Layer{From: fmt.Sprintf("aoc.toml [day.%s.part.%d]", tag, part), Settings: p})
			}
		}
		if dd.file != nil {
			if p, ok := partOf(dd.file.Part, part); ok {
				out = append(out, Layer{From: fmt.Sprintf("%s [part.%d]", dd.rel, part), Settings: p})
			}
		}
	}
	if solution != Main {
		var sols []struct {
			from string
			s    SolutionFile
		}
		for _, d := range roots {
			if s, ok := d.Solution[solution]; ok {
				sols = append(sols, struct {
					from string
					s    SolutionFile
				}{fmt.Sprintf("aoc.toml [day.%s.solution.%s]", tag, solution), s})
			}
		}
		if dd.file != nil {
			if s, ok := dd.file.Solution[solution]; ok {
				sols = append(sols, struct {
					from string
					s    SolutionFile
				}{fmt.Sprintf("%s [solution.%s]", dd.rel, solution), s})
			}
		}
		for _, s := range sols {
			out = append(out, Layer{From: s.from, Settings: s.s.settings()})
		}
		if part > 0 {
			for _, s := range sols {
				if p, ok := partOf(s.s.Part, part); ok {
					out = append(out, Layer{From: fmt.Sprintf("%s.part.%d]", strings.TrimSuffix(s.from, "]"), part), Settings: p})
				}
			}
		}
	}
	return out, nil
}

// Resolved is the layered settings with, per key, the layer that set it.
type Resolved struct {
	Settings
	From map[string]string // "executor", "build", "run", "test" -> Layer.From
}

// Settings resolves the layers of a day, part and solution.
func (c *Contract) Settings(day, part int, solution string) (Resolved, error) {
	ls, err := c.Layers(day, part, solution)
	if err != nil {
		return Resolved{}, err
	}
	r := Resolved{From: map[string]string{}}
	for _, l := range ls {
		set := func(key, v string, dst *string) {
			if v != "" {
				*dst, r.From[key] = v, l.From
			}
		}
		set("executor", l.Settings.Executor, &r.Executor)
		set("build", l.Settings.Build, &r.Build)
		set("run", l.Settings.Run, &r.Run)
		set("test", l.Settings.Test, &r.Test)
	}
	return r, nil
}

// Solutions lists a day's solutions: main first, then the declared ones.
func (c *Contract) Solutions(day int) ([]string, error) {
	var names []string
	if c.make != nil {
		names = c.make.solutions(day)
	} else {
		dd, err := c.day(day)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		add := func(m map[string]SolutionFile, where string) error {
			for n := range m {
				if err := CheckSolutionName(n); err != nil {
					return fmt.Errorf("%s: %w", where, err)
				}
				if !seen[n] {
					seen[n] = true
					names = append(names, n)
				}
			}
			return nil
		}
		for _, d := range c.toml.rootDays(day) {
			if err := add(d.Solution, "aoc.toml"); err != nil {
				return nil, err
			}
		}
		if dd.file != nil {
			if err := add(dd.file.Solution, dd.rel); err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(names)
	return append([]string{Main}, names...), nil
}

// HasSolution reports whether the day declares the solution (main always).
func (c *Contract) HasSolution(day int, solution string) (bool, error) {
	all, err := c.Solutions(day)
	if err != nil {
		return false, err
	}
	return slices.Contains(all, orMain(solution)), nil
}

// BenchSolution is the solution the team benchmarks for a day: the day
// file's bench, else the root [day.NN] bench, else main.
func (c *Contract) BenchSolution(day int) (string, error) {
	if c.make != nil {
		return Main, nil
	}
	dd, err := c.day(day)
	if err != nil {
		return "", err
	}
	pick := ""
	for _, d := range c.toml.rootDays(day) {
		if d.Bench != "" {
			pick = d.Bench
		}
	}
	if dd.file != nil && dd.file.Bench != "" {
		pick = dd.file.Bench
	}
	if pick == "" {
		return Main, nil
	}
	if ok, err := c.HasSolution(day, pick); err != nil || !ok {
		return "", fmt.Errorf("day %d: bench = %q is not a declared solution", day, pick)
	}
	return pick, nil
}

func orMain(s string) string {
	if s == "" {
		return Main
	}
	return s
}

func (c *Contract) unknown(day int, solution string) error {
	all, _ := c.Solutions(day)
	return fmt.Errorf("day %d has no solution %q (declared: %s; add one with aoc new %d %s)", day, solution, strings.Join(all, ", "), day, solution)
}

// expand substitutes placeholders in a command. mode is the run's mode
// ("" is speed): {tags} and {mode} carry it to the build tool.
func (c *Contract) expand(cmd string, day, part int, solution, input, mode string) string {
	dir := c.SolutionDir(day, solution)
	mode = RunMode(mode)
	return strings.NewReplacer(
		"{tags}", Tags(mode),
		"{mode}", mode,
		"{day}", strconv.Itoa(day),
		"{dd}", fmt.Sprintf("%02d", day),
		"{part}", strconv.Itoa(part),
		"{input}", ShellQuote(input),
		"{solution}", orMain(solution),
		"{dir}", ShellQuote(dir),
		"{bin}", ShellQuote(strings.ReplaceAll(dir, "/", "-")),
	).Replace(cmd)
}

// Resolve returns the plan for a day, part and solution ("" is main) in a
// run mode ("" is speed). inputPath is substituted into the commands
// (shell-quoted). A missing executor yields ErrNoExecutor.
func (c *Contract) Resolve(day, part int, solution, inputPath, mode string) (Plan, error) {
	solution = orMain(solution)
	if ok, err := c.HasSolution(day, solution); err != nil {
		return Plan{}, err
	} else if !ok {
		return Plan{}, c.unknown(day, solution)
	}
	if c.make != nil {
		return c.make.resolve(day, part, solution, inputPath, mode)
	}
	r, err := c.Settings(day, part, solution)
	if err != nil {
		return Plan{}, err
	}
	if r.Run == "" {
		return Plan{}, fmt.Errorf("aoc.toml: no run command for day %d part %d", day, part)
	}
	plan := Plan{Executor: r.Executor, Build: c.expand(r.Build, day, part, solution, inputPath, mode), Run: c.expand(r.Run, day, part, solution, inputPath, mode)}
	plan.BuildKey = BuildKey(plan.Build, mode)
	plan.Timing = c.Timing()
	if solution != Main {
		if err := c.checkOwn(day, part, solution, plan, r, mode); err != nil {
			return Plan{}, err
		}
	}
	if plan.Executor == "" {
		return plan, ErrNoExecutor
	}
	return plan, nil
}

// checkOwn refuses an extra solution that would build or run main's code,
// and one whose directory is missing while its commands use it.
func (c *Contract) checkOwn(day, part int, solution string, plan Plan, r Resolved, mode string) error {
	m, err := c.Settings(day, part, Main)
	if err != nil {
		return err
	}
	mainBuild := c.expand(m.Build, day, part, Main, "", mode)
	mainRun := c.expand(m.Run, day, part, Main, "", mode)
	if (plan.Build != "" && c.expand(r.Build, day, part, solution, "", mode) == mainBuild) || c.expand(r.Run, day, part, solution, "", mode) == mainRun {
		return fmt.Errorf("day %d solution %s %w (use {dir} or {bin} in the commands, or give [solution.%s] its own)", day, solution, ErrSameAsMain, solution)
	}
	uses := func(s string) bool { return strings.Contains(s, "{dir}") || strings.Contains(s, "{bin}") }
	if uses(r.Build) || uses(r.Run) {
		dir := c.SolutionDir(day, solution)
		if st, err := os.Stat(filepath.Join(c.Dir, dir)); err != nil || !st.IsDir() {
			return fmt.Errorf("day %d solution %s: %s does not exist (aoc new %d %s creates it)", day, solution, dir, day, solution)
		}
	}
	return nil
}

// BuildKey ties runs to their build: the expanded build command, and the
// mode, which reaches the build as AOC_MODE even when the command has no
// placeholder for it. Each mode's build is therefore its own.
func BuildKey(build, mode string) string {
	if build == "" {
		return ""
	}
	return RunMode(mode) + "\x00" + build
}

// TestPlan returns a day's test command for a solution (aoc test) in a run
// mode. Its Run field is the test command; nothing is built first, since
// test tools build for themselves.
func (c *Contract) TestPlan(day int, solution, mode string) (Plan, error) {
	solution = orMain(solution)
	var p Plan
	if ok, err := c.HasSolution(day, solution); err != nil {
		return p, err
	} else if !ok {
		return p, c.unknown(day, solution)
	}
	if c.make != nil {
		t := fmt.Sprintf("test-d%02d%s", day, suffix(solution))
		if !c.make.has(t) {
			return p, fmt.Errorf("Makefile: no target %s: %w", t, ErrNoTest)
		}
		p = Plan{Executor: c.make.executor, Run: "make --no-print-directory -s " + t}
	} else {
		r, err := c.Settings(day, 0, solution)
		if err != nil {
			return p, err
		}
		if r.Test == "" {
			return p, fmt.Errorf("aoc.toml: %w for day %d", ErrNoTest, day)
		}
		p = Plan{Executor: r.Executor, Run: c.expand(r.Test, day, 0, solution, "", mode)}
	}
	if p.Executor == "" {
		return p, ErrNoExecutor
	}
	return p, nil
}
