// Package cli is the `aoc` command grammar. It never touches os.Args, os.Exit
// or the process's stdio directly, so the same parser and handlers serve the
// terminal and the dashboard's `:` command bar.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
)

// Env is everything a command may use from its surroundings.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	Clock          clock.Clock
	// Interactive is true when a human can answer prompts on Stdin.
	Interactive bool
	// Confirm asks the user a yes/no question. Without it, actions that need
	// confirmation (submitting) refuse to proceed.
	Confirm func(prompt string) (bool, error)
	// Ask reads one line from the user after showing prompt; secret input is
	// not echoed. Nil when nobody can answer (then flags and defaults apply).
	Ask func(prompt string, secret bool) (string, error)
	// App, when set, is used instead of opening one from Getenv.
	App *app.App
	// TUI opens the terminal UI (nil: no terminal, e.g. pipes and the
	// dashboard); the returned func restores the terminal.
	TUI func() (tui.Terminal, func(), error)
}

// Command is one subcommand.
type Command struct {
	Name    string
	Summary string
	Usage   string // argument synopsis, e.g. "[-year Y] DAY"
	Hidden  bool
	// Sub lists subcommands (e.g. samples confirm); Run is then optional.
	Sub []*Command
	// Daemon marks commands that need the session cookie or the daemon's
	// state (fetch, submit, ...): while a daemon runs for this data dir,
	// they run inside it (no agent prompt per command); else locally.
	Daemon bool
	// Runs marks run, test and bench: they go to the daemon too (its warm
	// dev VM, its benchmark worker), with the repo resolved here (the daemon
	// does not know this directory), unless -native asks for this machine's
	// toolchain or -watch (which follows the daemon's watcher itself).
	Runs bool
	// Flags declares the command's flags on fs and returns the runner.
	Flags func(fs *flag.FlagSet, c *Ctx) func(args []string) error
}

// Ctx is passed to running commands.
type Ctx struct {
	context.Context
	Env
	year int
	app  *app.App
	path string // the command, e.g. "samples confirm"
}

// App opens the shared core on first use.
func (c *Ctx) App() (*app.App, error) {
	if c.app != nil {
		return c.app, nil
	}
	if c.Env.App != nil {
		c.app = c.Env.App
		return c.app, nil
	}
	level := slog.LevelInfo
	if c.Getenv("AOC_DEBUG") != "" {
		level = slog.LevelDebug
	}
	a, err := app.Open(app.Options{
		Getenv: c.Getenv, Clock: c.Clock,
		Log: slog.New(slog.NewTextHandler(c.Stderr, &slog.HandlerOptions{Level: level})),
	})
	if err != nil {
		return nil, err
	}
	c.app = a
	return a, nil
}

// Year is the -year flag, defaulting from the profile and date.
func (c *Ctx) Year() (int, error) {
	if c.year != 0 {
		return c.year, nil
	}
	a, err := c.App()
	if err != nil {
		return 0, err
	}
	return a.Config.DefaultYear(a.Clock.Now()), nil
}

// Printf writes to stdout.
func (c *Ctx) Printf(format string, args ...any) { fmt.Fprintf(c.Stdout, format, args...) }

// ErrUsage marks a usage error; the message is printed with the usage.
var ErrUsage = errors.New("usage")

func usageErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUsage, fmt.Sprintf(format, args...))
}

// Commands returns the command tree (also used for completion).
func Commands() []*Command { return commands }

var commands []*Command

func register(c *Command) { commands = append(commands, c) }

// Register adds a command from another package (e.g. serve, which needs the
// CLI itself for its command bar).
func Register(c *Command) { register(c) }

// UsageErr returns a usage error for commands defined outside this package.
func UsageErr(format string, args ...any) error { return usageErr(format, args...) }

// YearFlag returns the -year value (0 if not given).
func (c *Ctx) YearFlag() int { return c.year }

// Run executes args (without the program name) and returns an exit code.
func Run(ctx context.Context, env Env, args []string) int {
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	if env.Stdout == nil {
		env.Stdout = io.Discard
	}
	if env.Stderr == nil {
		env.Stderr = io.Discard
	}
	c := &Ctx{Context: ctx, Env: env}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printHelp(env.Stdout, args)
		return 0
	}
	cmd, rest, path, err := resolve(commands, args)
	if err != nil {
		fmt.Fprintf(env.Stderr, "aoc: %v\n", err)
		return 2
	}
	c.path = path
	if cmd == nil {
		fmt.Fprintf(env.Stderr, "aoc: unknown command %q (see `aoc help`)\n", args[0])
		return 2
	}
	// The full names from here on: forwarded to the daemon, recorded, shown.
	args = append(strings.Fields(path), rest...)
	if cmd.Flags == nil {
		printCommandHelp(env.Stderr, cmd, path)
		return 2
	}
	if cmd.Name == "run" && env.App == nil {
		runReminder(c, cmd, rest)
	}
	if (cmd.Daemon || cmd.Runs) && env.App == nil && env.Getenv("AOC_NO_DAEMON") == "" && !(cmd.Runs && (hasFlag(rest, "native") || hasFlag(rest, "watch"))) {
		fargs, timeout := args, 10*time.Minute
		if cmd.Runs {
			fargs, timeout = withRepo(c, args, rest), 40*time.Minute
		}
		if code, ok := forward(ctx, env, fargs, timeout); ok {
			return code
		}
	}
	fs := flag.NewFlagSet(path, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.IntVar(&c.year, "year", 0, "event year (default: profile year, else the current/upcoming event)")
	run := cmd.Flags(fs, c)
	fs.Usage = func() {
		fmt.Fprintf(env.Stderr, "usage: aoc %s %s\n\n%s\n\n", path, cmd.Usage, cmd.Summary)
		fs.PrintDefaults()
	}
	if err := fs.Parse(interleave(fs, rest)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	err = run(fs.Args())
	if c.app != nil && env.App == nil {
		c.app.Close() // this process's dev VMs
	}
	afterCommand(c, cmd.Name)
	if err != nil {
		if errors.Is(err, ErrUsage) {
			fmt.Fprintf(env.Stderr, "aoc %s: %s\n", path, strings.TrimPrefix(err.Error(), "usage: "))
			fs.Usage()
			return 2
		}
		fmt.Fprintf(env.Stderr, "aoc %s: %v\n", path, err)
		updateHint(c, err)
		return 1
	}
	return 0
}

func find(cmds []*Command, args []string) (*Command, []string, string) {
	cmd, rest, path, _ := resolve(cmds, args)
	return cmd, rest, path
}

// fullNameOnly lists the commands a prefix never runs: they act outside
// this machine (submit, team poll pushes) or delete (samples delete and
// reject, runs prune, cookie delete). Keyed by path.
var fullNameOnly = map[string]bool{
	"submit":         true,
	"team poll":      true,
	"samples delete": true,
	"samples reject": true,
	"runs prune":     true,
	"cookie delete":  true,
}

// FullNameOnly returns the paths that need their full name, sorted.
func FullNameOnly() []string {
	out := make([]string, 0, len(fullNameOnly))
	for p := range fullNameOnly {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// resolve walks args down the command tree. A word names a command by its
// full name, or by a prefix that only one visible command at that level
// starts with ("ver" is version); an exact name wins over longer ones (run,
// not runs). An ambiguous prefix is an error listing the matches, and so is
// a prefix of a full-name-only command. Flags are never prefix-matched. A
// word that matches nothing ends the walk (a positional argument).
func resolve(cmds []*Command, args []string) (*Command, []string, string, error) {
	var cur *Command
	path := []string{}
	for len(args) > 0 {
		w := args[0]
		var next *Command
		var matches []*Command
		for _, c := range cmds {
			if c.Name == w {
				next = c
				break
			}
			if !c.Hidden && w != "" && !strings.HasPrefix(w, "-") && strings.HasPrefix(c.Name, w) {
				matches = append(matches, c)
			}
		}
		if next == nil && len(matches) > 1 {
			names := make([]string, len(matches))
			for i, m := range matches {
				names[i] = m.Name
			}
			sort.Strings(names)
			return nil, args, strings.Join(path, " "), fmt.Errorf("%q is ambiguous: %s", strings.Join(append(path, w), " "), strings.Join(names, ", "))
		}
		if next == nil && len(matches) == 1 {
			full := strings.Join(append(append([]string{}, path...), matches[0].Name), " ")
			if fullNameOnly[full] {
				return nil, args, strings.Join(path, " "), fmt.Errorf("%q could be %s, which needs its full name: type the full name", strings.Join(append(path, w), " "), full)
			}
			next = matches[0]
		}
		if next == nil {
			break
		}
		cur, cmds, args = next, next.Sub, args[1:]
		path = append(path, next.Name)
	}
	return cur, args, strings.Join(path, " "), nil
}

// Resolve returns args with each command word written in full ("ver" is
// "version"), for callers that look at the command name before running it
// (the dashboard's refusals). The error is the one Run would print.
func Resolve(args []string) ([]string, error) {
	_, rest, path, err := resolve(commands, args)
	if err != nil {
		return args, err
	}
	return append(strings.Fields(path), rest...), nil
}

// interleave lets flags follow positional arguments ("aoc fetch 5 -year 2025").
func interleave(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") {
				if f := fs.Lookup(name); f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							flags = append(flags, args[i+1])
							i++
						}
					}
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func printHelp(w io.Writer, args []string) {
	if len(args) > 1 {
		if cmd, _, path := find(commands, args[1:]); cmd != nil {
			printCommandHelp(w, cmd, path)
			return
		}
	}
	fmt.Fprintln(w, "aoc — Advent of Code runner\n\nusage: aoc <command> [flags] [args]\n\ncommands:")
	list := append([]*Command(nil), commands...)
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for _, c := range list {
		if !c.Hidden {
			fmt.Fprintf(w, "  %-10s %s\n", c.Name, c.Summary)
		}
	}
	fmt.Fprintln(w, "\nRun `aoc help <command>` for details. Puzzle data lives in ~/.local/share/aoc.")
}

func printCommandHelp(w io.Writer, c *Command, path string) {
	fmt.Fprintf(w, "usage: aoc %s %s\n\n%s\n", path, c.Usage, c.Summary)
	if len(c.Sub) > 0 {
		fmt.Fprintln(w, "\nsubcommands:")
		for _, s := range c.Sub {
			fmt.Fprintf(w, "  %-10s %s\n", s.Name, s.Summary)
		}
	}
}

// parseDay accepts "5", "05" or "d05".
func parseDay(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(s), "d"))
	if err != nil || n < 1 {
		return 0, usageErr("invalid day %q", s)
	}
	return n, nil
}

// dayArg takes the day from -day or the first positional argument and checks
// it against the calendar.
func (c *Ctx) dayArg(flagDay int, args []string) (year, day int, rest []string, err error) {
	if year, err = c.Year(); err != nil {
		return
	}
	day, rest = flagDay, args
	if day == 0 {
		if len(args) == 0 {
			return 0, 0, nil, usageErr("which day?")
		}
		if day, err = parseDay(args[0]); err != nil {
			return
		}
		rest = args[1:]
	}
	a, err := c.App()
	if err != nil {
		return
	}
	if err = a.Calendar.Check(year, day); err != nil {
		return
	}
	c.started(year, day)
	return year, day, rest, nil
}

// started records that the day started (solve times): a command naming a
// day is about it. Every such command passes through dayArg, which makes
// this the one cheap hook for all of them, here and in the daemon (a
// forwarded command parses its day there, and the dashboard's submit box
// and sample buttons run commands). The trigger says which kind of work it
// was; solvetime.Start ignores anything before the day's unlock.
func (c *Ctx) started(year, day int) {
	a, err := c.App()
	if err != nil {
		return
	}
	trigger := solvetime.Command
	switch c.path {
	case "new":
		trigger = solvetime.New
	case "run":
		trigger = solvetime.Run
	case "submit":
		trigger = solvetime.Submit
	case "samples add", "samples confirm":
		trigger = solvetime.Sample
	}
	if _, _, err := solvetime.Start(a.DataDir(), year, day, trigger, c.path, a.Clock.Now()); err != nil {
		a.Log.Debug("recording the day's start", "day", day, "err", err)
	}
}

// hasFlag reports whether args set the boolean flag name (-name, --name,
// -name=true).
func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		a = strings.TrimLeft(a, "-")
		if a == name || a == name+"=true" {
			return true
		}
	}
	return false
}

// withRepo adds -repo with the repo resolved here (profile repo, else the
// current directory), unless the arguments name one.
func withRepo(c *Ctx, args, rest []string) []string {
	for _, a := range rest {
		if t := strings.TrimLeft(a, "-"); t == "repo" || strings.HasPrefix(t, "repo=") {
			return args
		}
	}
	a, err := c.App()
	if err != nil {
		return args
	}
	if a.Config.Profile.Repo != "" {
		return args // the daemon resolves the year's repo from the same profile
	}
	dir, err := filepath.Abs(a.Config.RepoDir("", c.home()))
	if err != nil {
		return args
	}
	return append(append([]string{}, args...), "-repo", dir)
}
