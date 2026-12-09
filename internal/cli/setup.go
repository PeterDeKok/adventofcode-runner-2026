package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/daycode"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

func init() {
	register(&Command{
		Name: "setup", Summary: "write the profile, prepare the solution repo and scaffold a day (asks; every answer is also a flag)",
		Usage: "[-year Y] [-default-year Y|current] [-contact ADDR] [-repo DIR] [-level managed|assisted|byo] [-lang go|node] [-day N] [-yes]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			var o setupOpts
			fs.StringVar(&o.contact, "contact", "", "contact address sent in the User-Agent to adventofcode.com (required)")
			fs.StringVar(&o.github, "github", "", "your GitHub account (Go module paths of new repos)")
			fs.StringVar(&o.readme, "readme", "", "yes|no: keep a stars and benchmark table in each year's README")
			fs.StringVar(&o.earlyCode, "early-code", "", "yes|no: the daemon creates each day's code 5 minutes before its unlock (managed)")
			fs.StringVar(&o.notifyUnlock, "notify-unlock", "", "yes|no: the dashboard notifies 10 minutes before each day's unlock")
			fs.StringVar(&o.shared, "shared", "", "managed: where shared code lives, written to aoc.toml as [shared]: lib, another path (comma-separated for several), or none")
			fs.StringVar(&o.carryShared, "carry-shared", "", "yes|no: a new repo starts with a copy of the previous year's [shared] code (tracked files; never overwrites; default yes)")
			fs.StringVar(&o.buildTags, "build-tags", "", "yes|no: add -tags \"{tags}\" to an older managed repo's go build and go test, so the run mode reaches the compiler (asked; never done silently)")
			fs.StringVar(&o.outputCap, "output-cap", "", "MiB of each run's output to record, 1 to 256 (default 16)")
			fs.StringVar(&o.repo, "repo", "", "the year's solution repo (default: as runs find it, else ~/adventofcode-YEAR; created if missing); for a year other than the profile repo's it is saved as [years.YEAR] repo")
			fs.StringVar(&o.defaultYear, "default-year", "", "YEAR|current: the default event year in the profile (current: the current or upcoming event); -year only picks which year's repo setup works on")
			fs.StringVar(&o.level, "level", "", "handholding: managed (scaffolded days), assisted (your commands), byo (existing aoc.toml or Makefile)")
			fs.StringVar(&o.lang, "lang", "", "managed: template language, go or node")
			fs.StringVar(&o.layout, "layout", "", "managed: day directory pattern (default d{dd})")
			fs.StringVar(&o.executor, "executor", "", "assisted: executor (go or node)")
			fs.StringVar(&o.build, "build", "", "assisted: build command template")
			fs.StringVar(&o.run, "run", "", "assisted: run command template ({day} {dd} {part} {input})")
			fs.StringVar(&o.test, "test", "", "assisted: test command template ({day} {dd})")
			fs.StringVar(&o.cookieFile, "cookie-file", "", "read the session cookie from this file instead of asking")
			fs.StringVar(&o.store, "secrets", "", "where to keep the cookie: agent (encrypted via your SSH agent), file (plain, readable by you alone), none (no cookie, no requests)")
			fs.StringVar(&o.agentKey, "agent-key", "", "secrets agent: fingerprint (SHA256:...) of the ssh-ed25519 key in your SSH agent")
			fs.IntVar(&o.day, "day", 0, "day to scaffold (default: the latest unlocked day, else day 1)")
			fs.BoolVar(&o.git, "git", true, "git init a new repo")
			fs.BoolVar(&o.yes, "yes", false, "do not ask; use flags, the current profile and defaults")
			fs.BoolVar(&o.force, "force", false, "use -repo even if it has files but no aoc.toml or Makefile")
			fs.BoolVar(&o.autostart, "autostart", false, "start the aoc daemon when you log in (systemd user service)")
			return func(args []string) error {
				if len(args) > 0 {
					return usageErr("unexpected arguments %q", args)
				}
				return setup(c, o)
			}
		},
	})
	register(&Command{
		Name: "new", Summary: "scaffold a day from the templates, or add a solution to a day (managed); never overwrites",
		Usage: "[-year Y] [-carry-shared yes|no] [DAY [NAME [-from SOLUTION | -blank]]]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			repo := fs.String("repo", "", "solution repo (default: profile `repo`)")
			carryFlag := fs.String("carry-shared", "", "yes|no: when this creates the year's repo, copy the previous year's [shared] code into it (default: ask; without a terminal, no)")
			from := fs.String("from", "", "NAME: copy this solution (default main)")
			blank := fs.Bool("blank", false, "NAME: start from the day template instead of a copy")
			return func(args []string) error {
				a, err := c.App()
				if err != nil {
					return err
				}
				name := ""
				if len(args) == 2 {
					name, args = args[1], args[:1]
				}
				if name == "" && (*from != "" || *blank) {
					return usageErr("-from and -blank need a solution NAME")
				}
				year, day, err := c.optionalDay(args)
				if err != nil {
					return err
				}
				if name != "" {
					o, err := a.ScaffoldOptions(year, *repo, c.home())
					if err != nil {
						return err
					}
					rs, err := app.EnsureRepo(o)
					printRepoStart(c, year, o.Repo, rs)
					if err != nil {
						return err
					}
					return newSolution(c, o, day, scaffold.SolutionOptions{Name: name, From: *from, Blank: *blank})
				}
				carry, err := askCarry(c, a, year, *repo, *carryFlag)
				if err != nil {
					return err
				}
				res, err := a.NewDay(year, day, *repo, c.home())
				printRepoStart(c, year, res.Repo, res.Start)
				if err != nil {
					return err
				}
				if carry != nil && len(res.Start.Files) > 0 {
					carry(res.Repo)
				}
				// The time it was made, for the day card (the same record the
				// daemon's code before unlock writes; it leaves the day alone).
				rec := daycode.Result{Repo: res.Repo, Dir: res.Dir, Files: res.Files, RepoFiles: res.Start.Files, GitInit: res.Start.GitInit}
				if _, err := daycode.RecordNew(a.DataDir(), year, day, rec, a.Clock.Now()); err != nil {
					a.Log.Warn("recording the day's code", "day", day, "err", err)
				}
				if len(res.Files) == 0 {
					c.Printf("day %d: %s already exists; nothing changed\n", day, res.Dir)
				} else {
					c.Printf("day %d: created %s in %s\n", day, strings.Join(res.Files, ", "), res.Repo)
				}
				c.Printf("next: aoc test %d · aoc run %d\n", day, day)
				return nil
			}
		},
	})
	register(&Command{
		Name: "test", Runs: true, Summary: "run the day's tests (the contract's test command) with its confirmed samples in $PUZZLE_SAMPLES (in the dev VM; -native: this machine)",
		Usage: "[-year Y] [-repo DIR] [-s NAME|all] [-native] DAY | shared",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			repo := fs.String("repo", "", "solution repo (default: profile `repo`, else the current directory)")
			timeout := fs.Duration("timeout", 10*time.Minute, "time limit")
			native := fs.Bool("native", false, "this machine's toolchain instead of the dev VM")
			sol := solutionFlag(fs)
			return func(args []string) error {
				if len(args) == 1 && args[0] == "shared" {
					if *sol != "" {
						return usageErr("-s is for a day's solutions; shared code has one test command")
					}
					return runSharedTests(c, *repo, *timeout, *native)
				}
				year, day, _, err := c.dayArg(0, args)
				if err != nil {
					return err
				}
				sols, err := c.solutions(year, day, *repo, *sol)
				if err != nil {
					return err
				}
				var failed []string
				for _, s := range sols {
					if len(sols) > 1 {
						c.Printf("== solution %s\n", s)
					}
					if err := runTests(c, year, day, s, *repo, *timeout, *native); err != nil {
						if len(sols) == 1 {
							return err
						}
						fmt.Fprintf(c.Stderr, "solution %s: %v\n", s, err)
						failed = append(failed, s)
					}
				}
				if len(failed) > 0 {
					return fmt.Errorf("tests failed for: %s", strings.Join(failed, ", "))
				}
				return nil
			}
		},
	})
	register(&Command{
		Name: "version", Summary: "print the version",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			return func([]string) error {
				c.Printf("%s\n", version.String())
				return nil
			}
		},
	})
}

type setupOpts struct {
	contact, repo, level, lang, layout string
	github, readme, earlyCode          string
	notifyUnlock, outputCap, buildTags string
	shared, carryShared, defaultYear   string
	executor, build, run, test         string
	cookieFile                         string
	store, agentKey                    string
	force, autostart                   bool
	day                                int
	git, yes                           bool
}

func oneOf(opts ...string) func(string) error {
	return func(v string) error {
		for _, o := range opts {
			if v == o {
				return nil
			}
		}
		return fmt.Errorf("choose one of: %s", strings.Join(opts, ", "))
	}
}

func required(what string) func(string) error {
	return func(v string) error {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is required", what)
		}
		return nil
	}
}

// first returns the first non-empty value.
func first(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func (c *Ctx) home() string {
	if h := c.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

func setup(c *Ctx, o setupOpts) error {
	a, err := c.App()
	if err != nil {
		return err
	}
	year, err := c.Year()
	if err != nil {
		return err
	}
	d := NewDraft(c, a, year)
	d.Git, d.Day, d.Force = o.git, o.day, o.force
	if o.autostart {
		d.Autostart = true
	}
	// Flags set fields first, in field order (the level decides what the
	// repo has to look like).
	flags := map[string]string{"github": o.github, "readme_stats": o.readme, "early_code": o.earlyCode, "notify_unlock": o.notifyUnlock, "output_cap": o.outputCap, "build_tags": o.buildTags, "shared": o.shared, "carry_shared": o.carryShared, "contact": o.contact, "default_year": o.defaultYear, "level": o.level, "repo": o.repo, "lang": o.lang,
		"executor": o.executor, "build": o.build, "run": o.run, "test": o.test, "store": o.store, "agent_key": o.agentKey}
	for _, f := range Fields() {
		if v := flags[f.Key]; v != "" {
			if f.Confirm != nil && !o.force {
				if q := f.Confirm(d, v); q != "" && (o.yes || c.Ask == nil) {
					return usageErr("-%s: %s (pass -force)", f.Key, strings.TrimSuffix(q, " Use it anyway?"))
				}
			}
			if err := f.Set(d, v); err != nil {
				return usageErr("-%s: %v", strings.ReplaceAll(f.Key, "_", "-"), err)
			}
		}
	}
	if o.layout != "" {
		if err := scaffold.CheckLayout(o.layout); err != nil {
			return usageErr("-layout: %v", err)
		}
		d.P.Layout = o.layout
	}
	if o.cookieFile != "" {
		b, err := os.ReadFile(o.cookieFile)
		if err != nil {
			return err
		}
		if d.Cookie, err = ExtractCookie(string(b)); err != nil {
			return fmt.Errorf("%s: %w", o.cookieFile, err)
		}
	}

	// The year and the repo every repo question and edit applies to (the
	// terminal UI and the line-by-line questions put it in their title).
	interactive := !o.yes && (c.TUI != nil || c.Ask != nil)
	if !interactive {
		c.Printf("setup: %s\n", d.Target())
	}
	switch {
	case !o.yes && c.TUI != nil:
		t, done, err := c.TUI()
		if err == nil {
			defer done()
			return setupScreens(c, d, t, tui.NewStyle(c.Getenv))
		}
		fallthrough
	case !o.yes && c.Ask != nil:
		if err := plainQuestions(c, d); err != nil {
			return err
		}
	default:
		// Non-interactive: every asked field must hold up with its current
		// (flag, profile or default) value.
		for _, f := range Fields() {
			if !f.First || !f.Shown(d) || f.Kind == KindSecret {
				continue
			}
			v := f.Get(d)
			if f.Confirm != nil && !d.Force {
				if q := f.Confirm(d, v); q != "" {
					return fmt.Errorf("%s (pass -force)", strings.TrimSuffix(q, " Use it anyway?"))
				}
			}
			if err := f.Set(d, v); err != nil {
				return fmt.Errorf("%s: %w (flag -%s)", f.Title, err, strings.ReplaceAll(f.Key, "_", "-"))
			}
		}
	}
	res, err := Apply(c, d)
	for _, r := range res {
		mark := map[string]string{"ok": "ok  ", "warn": "warn", "info": "note"}[r.Level]
		w := c.Stdout
		if r.Level == "warn" {
			w = c.Stderr
		}
		fmt.Fprintf(w, "%s %s\n", mark, r.Text)
	}
	if err != nil {
		return err
	}
	if d.FirstRun || d.Scaffolded > 0 {
		c.Printf("\n")
		for i, st := range NextSteps(d) {
			c.Printf("%-5s %-18s %s\n", map[bool]string{true: "next:", false: ""}[i == 0], st.Cmd, st.Why)
		}
	}
	return nil
}

// plainQuestions asks the first-run settings one per line (no terminal UI:
// a pipe, NO_COLOR terminals still use the UI; AOC_PLAIN forces this).
func plainQuestions(c *Ctx, d *Draft) error {
	var st tui.Style // no colors into a pipe or with AOC_PLAIN
	if c.TUI != nil {
		st = tui.NewStyle(c.Getenv)
	}
	c.Printf("%s\n%s\n\n", st.Bold(title(d)), st.Dim(d.Target()))
	all := Fields()
	for i := 0; i < len(all); i++ {
		f := all[i]
		if !f.First || !f.Shown(d) {
			continue
		}
		c.Printf("%s\n", st.Bold(f.Title))
		for _, l := range tui.Wrap(f.Help, 76) {
			c.Printf("%s\n", st.Dim(l))
		}
		prompt := f.Title
		var opts []tui.Option
		if f.Kind == KindChoice || f.Kind == KindBool {
			opts = f.Options(d)
			if len(opts) == 0 {
				return fmt.Errorf("%s: nothing to choose from (%s)", f.Title, f.Help)
			}
			var vals []string
			for i, o := range opts {
				vals = append(vals, o.Label)
				c.Printf("  %d) %-10s %s\n", i+1, o.Label, st.Dim(o.Help))
			}
			prompt += " (" + strings.Join(vals, " | ") + ")"
		}
		def := f.Get(d)
		for i, o := range opts {
			if o.Value == def {
				def = map[bool]string{true: o.Label, false: strconv.Itoa(i + 1)}[len(o.Label) <= 12]
			}
		}
		if def != "" && f.Kind != KindSecret {
			prompt += " [" + def + "]"
		}
		for {
			v, err := c.Ask(prompt+": ", f.Kind == KindSecret)
			if err != nil {
				return err
			}
			if v == "" && f.Kind != KindSecret {
				v = def
			}
			v = pickOption(opts, v)
			if f.Confirm != nil {
				if q := f.Confirm(d, v); q != "" {
					ans, err := c.Ask("  "+q+" [y/N]: ", false)
					if err != nil {
						return err
					}
					if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
						continue
					}
					d.Force = true
				}
			}
			if err := f.Set(d, v); err != nil {
				fmt.Fprintf(c.Stderr, "  %s\n", st.Red("✗ "+err.Error()))
				continue
			}
			break
		}
		c.Printf("  %s\n\n", doneLine(st, d, f))
	}
	return nil
}

// pickOption maps an answer to an option value: its number (1-based), its
// label, or the value itself.
func pickOption(opts []tui.Option, v string) string {
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= len(opts) {
		return opts[n-1].Value
	}
	for _, o := range opts {
		if strings.EqualFold(o.Label, v) {
			return o.Value
		}
	}
	return v
}

// foreignFiles lists (up to five) entries of an existing, non-empty
// directory that has no aoc.toml or Makefile; nil when the directory is
// missing, empty, or already a solutions repo.
func foreignFiles(dir string) []string {
	es, err := os.ReadDir(dir)
	if err != nil || len(es) == 0 {
		return nil
	}
	for _, n := range []string{"aoc.toml", "Makefile"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return nil
		}
	}
	var out []string
	for _, e := range es {
		if e.Name() == ".git" {
			continue
		}
		if len(out) == 5 {
			out = append(out, "...")
			break
		}
		out = append(out, e.Name())
	}
	return out
}

// validContact accepts an email address or a URL.
func validContact(v string) error {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return errors.New("a contact address is required: adventofcode.com asks automated tools for one")
	case strings.Contains(v, "@") && !strings.ContainsAny(v, " \t"):
		return nil
	case strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://"):
		return nil
	}
	return errors.New("give an email address or a URL (https://...)")
}

func defaultLang() string {
	if _, err := exec.LookPath("go"); err != nil {
		if _, err := exec.LookPath("node"); err == nil {
			return "node"
		}
	}
	return "go"
}

// printRepoStart says that a year's repo was started (aoc new).
func printRepoStart(c *Ctx, year int, repo string, rs app.RepoStart) {
	if len(rs.Files) > 0 {
		c.Printf("%d: new repo %s (%s)\n", year, repo, strings.Join(rs.Files, ", "))
	}
	if rs.GitErr != nil {
		fmt.Fprintf(c.Stderr, "%v\n", rs.GitErr)
	}
}

// latestUnlocked is the newest unlocked day, else day 1.
func latestUnlocked(a *app.App, year int) int {
	now := a.Clock.Now()
	for d := a.Calendar.DaysIn(year); d >= 1; d-- {
		if calendar.Unlocked(year, d, now) {
			return d
		}
	}
	return 1
}

// optionalDay is the positional day, else the latest unlocked day.
func (c *Ctx) optionalDay(args []string) (int, int, error) {
	if len(args) > 0 {
		y, d, _, err := c.dayArg(0, args)
		return y, d, err
	}
	y, err := c.Year()
	if err != nil {
		return 0, 0, err
	}
	a, _ := c.App()
	d := latestUnlocked(a, y)
	c.started(y, d)
	return y, d, nil
}

// testSample is one $PUZZLE_SAMPLES entry.
type testSample struct {
	Part   int    `json:"part"`
	Input  string `json:"input"`
	Answer string `json:"answer"`
}

func runTests(c *Ctx, year, day int, solution, explicitRepo string, timeout time.Duration, native bool) error {
	a, _ := c.App()
	ct, err := contract.Find(a.Config.RepoFor(year, explicitRepo, c.home()))
	if err != nil {
		return err
	}
	// Tests run against the samples, so they get the samples' mode: debug
	// ({tags}, AOC_MODE), as aoc run gives samples by default.
	plan, err := ct.TestPlan(day, solution, contract.ModeDebug)
	if err != nil {
		return err
	}
	list, err := a.Inputs.Samples(year, day)
	if err != nil {
		return err
	}
	samples := []testSample{}
	unconfirmed := 0
	for _, e := range list {
		for part := 1; part <= 2; part++ {
			x := e.Answers.Part(part)
			switch {
			case x == nil:
			case x.Provenance == inputs.Confirmed:
				samples = append(samples, testSample{Part: part, Input: e.InputPath(), Answer: x.Value})
			default:
				unconfirmed++
			}
		}
	}
	b, _ := json.MarshalIndent(samples, "", "  ")
	tmp := filepath.Join(a.DataDir(), "tmp", fmt.Sprintf("samples-%d-d%02d-%d.json", year, day, os.Getpid()))
	if err := store.WriteFileAtomic(tmp, b); err != nil {
		return err
	}
	defer os.Remove(tmp)
	c.Printf("test: %s (%d confirmed sample(s))\n", plan.Run, len(samples))
	if unconfirmed > 0 {
		c.Printf("note: %d suggested sample answer(s) not confirmed yet: aoc samples %d\n", unconfirmed, day)
	}
	ex, err := runExecutor(c, a, native, false)
	if err != nil {
		return err
	}
	// The test output as it is written, in full (the result keeps only tails).
	res := ex.Run(c, executor.Spec{Phase: "test",
		Executor: plan.Executor, Dir: ct.Dir, Command: plan.Run, Timeout: timeout,
		Env: []string{"PUZZLE_SAMPLES=" + tmp}, Mode: contract.ModeDebug,
		Output: func(s executor.Stream, _ time.Duration, p []byte) {
			if s == executor.Stdout {
				c.Stdout.Write(p)
			} else {
				c.Stderr.Write(p)
			}
		},
	})
	if res.Err != nil {
		return fmt.Errorf("tests failed: %v", res.Err)
	}
	return nil
}

// askCarry decides, before aoc new creates a year's repo, whether it
// starts with a copy of the previous year's shared code: only when there
// is no repo yet and last year's declares [shared] paths; -carry-shared
// says, else the user is asked (no terminal: no). The returned function
// does it once the repo exists (nil: nothing to do).
func askCarry(c *Ctx, a *app.App, year int, explicitRepo, flagValue string) (func(repo string), error) {
	if flagValue != "" && flagValue != "yes" && flagValue != "no" {
		return nil, usageErr("-carry-shared: yes or no")
	}
	o, err := a.ScaffoldOptions(year, explicitRepo, c.home())
	if err != nil {
		return nil, nil // NewDay says why
	}
	if _, err := os.Stat(filepath.Join(o.Repo, "aoc.toml")); err == nil {
		return nil, nil // the repo exists: never changed here
	}
	prev := a.Config.RepoFor(year-1, "", c.home())
	paths, test := scaffold.PreviousShared(prev)
	if len(paths) == 0 || filepath.Clean(prev) == filepath.Clean(o.Repo) {
		return nil, nil
	}
	yes := flagValue == "yes"
	if flagValue == "" && c.Confirm != nil {
		if yes, err = c.Confirm(fmt.Sprintf("Start %d's repo with a copy of your shared code (%s) from %s? Tracked files only; nothing is overwritten.", year, strings.Join(paths, ", "), prev)); err != nil {
			return nil, err
		}
	}
	if !yes {
		return nil, nil
	}
	return func(repo string) {
		if _, err := scaffold.WriteShared(repo, paths, test); err != nil {
			fmt.Fprintf(c.Stderr, "warning: [shared] in %s/aoc.toml: %v\n", repo, err)
		}
		if _, err := scaffold.AllowShared(repo, o.Lang, paths); err != nil {
			fmt.Fprintf(c.Stderr, "warning: .gitignore: %v\n", err)
		}
		copied, kept, err := scaffold.CopyShared(prev, repo, paths)
		if err != nil {
			fmt.Fprintf(c.Stderr, "warning: copying shared code from %s: %v\n", prev, err)
		}
		c.Printf("shared code (%s): copied %d file(s) from %s", strings.Join(paths, ", "), len(copied), prev)
		if len(kept) > 0 {
			c.Printf(", kept %d that were there", len(kept))
		}
		c.Printf("\n")
	}, nil
}

// runSharedTests is aoc test shared: the repo's [shared] test command,
// through the same executor as aoc test (the dev VM, or natively), with its
// output shown in full. Like a day's tests it runs in debug.
func runSharedTests(c *Ctx, explicitRepo string, timeout time.Duration, native bool) error {
	a, _ := c.App()
	year, err := c.Year()
	if err != nil {
		return err
	}
	ct, err := contract.Find(a.Config.RepoFor(year, explicitRepo, c.home()))
	if err != nil {
		return err
	}
	plan, err := ct.SharedTestPlan(contract.ModeDebug)
	if errors.Is(err, contract.ErrNoSharedTest) {
		return fmt.Errorf("%w: add one to %s, e.g.\n\n[shared]\npaths = [\"lib\"]\ntest = \"go test ./lib/...\"", err, filepath.Join(ct.Dir, "aoc.toml"))
	}
	if err != nil {
		return err
	}
	c.Printf("test shared: %s\n", plan.Run)
	ex, err := runExecutor(c, a, native, false)
	if err != nil {
		return err
	}
	res := ex.Run(c, executor.Spec{Phase: "test", Executor: plan.Executor, Dir: ct.Dir, Command: plan.Run, Timeout: timeout, Mode: contract.ModeDebug,
		Output: func(s executor.Stream, _ time.Duration, p []byte) {
			if s == executor.Stdout {
				c.Stdout.Write(p)
			} else {
				c.Stderr.Write(p)
			}
		},
	})
	if res.Err != nil {
		return fmt.Errorf("shared tests failed: %v", res.Err)
	}
	return nil
}

func newSolution(c *Ctx, o scaffold.Options, day int, so scaffold.SolutionOptions) error {
	res, err := scaffold.NewSolution(o, day, so)
	if err != nil {
		return err
	}
	src := "a copy of " + orStr(so.From, contract.Main)
	if so.Blank {
		src = "the template"
	}
	c.Printf("day %d solution %s: created %s from %s\n", day, so.Name, strings.Join(res.Files, ", "), src)
	c.Printf("  declared in %s\n", res.DayFile)
	if res.Commands {
		c.Printf("  with its own build/run/test commands: aoc.toml's commands do not use {dir}, so they would run main\n")
	}
	if res.Ignore {
		c.Printf("  .gitignore: day files may now be committed (the team bench reads them)\n")
	}
	c.Printf("next: aoc run %d -s %s · aoc test %d -s %s\n", day, so.Name, day, so.Name)
	return nil
}

// solutionFlag adds -s (and -solution).
func solutionFlag(fs *flag.FlagSet) *string {
	s := fs.String("solution", "", "which of the day's solutions (default main; all: each in turn)")
	fs.StringVar(s, "s", "", "short for -solution")
	return s
}

// solutions expands a -s value: "" is main, "all" every declared solution;
// a named one must be declared.
func (c *Ctx) solutions(year, day int, explicitRepo, s string) ([]string, error) {
	if s == "" || s == contract.Main {
		return []string{contract.Main}, nil
	}
	a, err := c.App()
	if err != nil {
		return nil, err
	}
	ct, err := contract.Find(a.Config.RepoFor(year, explicitRepo, c.home()))
	if err != nil {
		return nil, err
	}
	all, err := ct.Solutions(day)
	if err != nil {
		return nil, err
	}
	if s == "all" {
		return all, nil
	}
	for _, x := range all {
		if x == s {
			return []string{s}, nil
		}
	}
	return nil, fmt.Errorf("day %d has no solution %q (declared: %s; add one with aoc new %d %s)", day, s, strings.Join(all, ", "), day, s)
}
