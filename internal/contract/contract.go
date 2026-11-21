// Package contract reads a solution repo's contract: aoc.toml, or else a
// Makefile. The runtime contract is the same for both: the tool passes the
// input path and the part number, the solution prints its answer on stdout,
// and may report its own timing on a structured stderr line.
package contract

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// Schema is the current aoc.toml schema.
const Schema = 1

// Settings layer global → day → part. Empty fields inherit.
type Settings struct {
	Executor string `toml:"executor,omitempty" doc:"executor name: go | node"`
	Build    string `toml:"build,omitempty" doc:"build command (shell), run once before the run phase; placeholders allowed"`
	Run      string `toml:"run,omitempty" doc:"run command (shell); placeholders {day} {dd} {part} {input}"`
	Test     string `toml:"test,omitempty" doc:"optional test command (shell) for aoc test; placeholders {day} {dd}; sample data in $PUZZLE_SAMPLES"`
}

// File is aoc.toml.
type File struct {
	Schema   int    `toml:"schema" doc:"format version"`
	Executor string `toml:"executor,omitempty" doc:"default executor"`
	Build    string `toml:"build,omitempty" doc:"default build command"`
	Run      string `toml:"run,omitempty" doc:"default run command"`
	Test     string `toml:"test,omitempty" doc:"default test command (aoc test), e.g. go test ./d{dd}"`
	// Day is keyed by the day number ("07" or "7").
	Day map[string]DayFile `toml:"day,omitempty" doc:"per-day overrides, keyed by day number ([day.07])"`
}

// DayFile is a [day.NN] table.
type DayFile struct {
	Executor string              `toml:"executor,omitempty" doc:"executor for this day"`
	Build    string              `toml:"build,omitempty" doc:"build command for this day"`
	Run      string              `toml:"run,omitempty" doc:"run command for this day"`
	Test     string              `toml:"test,omitempty" doc:"test command for this day"`
	Part     map[string]Settings `toml:"part,omitempty" doc:"per-part overrides ([day.12.part.2])"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "aoc.toml",
		Path:     "<solution repo>/aoc.toml (lives in the solution repo, not the data dir)",
		Encoding: "TOML",
		Schema:   Schema,
		Doc: `The solution contract. Settings layer global -> [day.NN] -> [day.NN.part.P]. The run
command gets the input path and part through placeholders and prints the answer on stdout.
Optional self-timing: print a line {"aoc_timing_ns": N} on stderr. Without aoc.toml, a
Makefile with targets run-dDD-pP (INPUT=<path>), optional build-dDD, and AOC_EXECUTOR := <name>
follows the same contract. The optional test command (aoc test; Makefile target test-dDD)
delegates to the language's own test tool; $PUZZLE_SAMPLES names a JSON file of the day's
confirmed samples: [{"part": 1, "input": "<path>", "answer": "<expected>"}].`,
		Example: File{},
	})
}

// Form says which contract file was found.
type Form string

const (
	FormTOML     Form = "aoc.toml"
	FormMakefile Form = "Makefile"
)

// Contract is a loaded contract.
type Contract struct {
	Dir  string
	Form Form
	toml *File
	make *makefile
}

// Plan is what to execute for one day and part. Commands are shell commands
// with placeholders already substituted.
type Plan struct {
	Executor string
	Build    string // empty: nothing to build
	Run      string
	// BuildKey identifies the build so identical builds run once per invocation.
	BuildKey string
}

// ErrNoContract means neither aoc.toml nor a Makefile exists.
var ErrNoContract = errors.New("no aoc.toml or Makefile")

// ErrNoTest means the contract declares no test command for the day.
var ErrNoTest = errors.New("no test command declared")

// ErrNoExecutor is the "failed (no executor declared)" verdict reason.
var ErrNoExecutor = errors.New("no executor declared")

// Find looks for the contract in dir and its parents (aoc.toml anywhere up the
// tree wins over a Makefile in dir itself).
func Find(dir string) (*Contract, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "aoc.toml")); err == nil {
			return Load(d)
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return Load(abs)
}

// Load reads the contract of the repo at dir: aoc.toml first, else Makefile.
func Load(dir string) (*Contract, error) {
	c := &Contract{Dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "aoc.toml"))
	switch {
	case err == nil:
		var f File
		if err := tomlx.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "aoc.toml"), err)
		}
		if err := store.CheckSchema(filepath.Join(dir, "aoc.toml"), f.Schema, Schema); err != nil {
			return nil, err
		}
		c.Form, c.toml = FormTOML, &f
		return c, nil
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	b, err = os.ReadFile(filepath.Join(dir, "Makefile"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", dir, ErrNoContract)
	}
	if err != nil {
		return nil, err
	}
	c.Form, c.make = FormMakefile, parseMakefile(string(b))
	return c, nil
}

// Resolve returns the plan for a day and part. inputPath is substituted into
// the commands (shell-quoted). A missing executor yields ErrNoExecutor.
func (c *Contract) Resolve(day, part int, inputPath string) (Plan, error) {
	if c.make != nil {
		return c.make.resolve(day, part, inputPath)
	}
	s := c.toml.settings(day, part)
	if s.Run == "" {
		return Plan{}, fmt.Errorf("aoc.toml: no run command for day %d part %d", day, part)
	}
	plan := Plan{Executor: s.Executor, Build: expand(s.Build, day, part, inputPath), Run: expand(s.Run, day, part, inputPath)}
	plan.BuildKey = plan.Build
	if plan.Executor == "" {
		return plan, ErrNoExecutor
	}
	return plan, nil
}

// settings layers global -> day -> part (part 0: the day only).
func (f *File) settings(day, part int) Settings {
	s := Settings{Executor: f.Executor, Build: f.Build, Run: f.Run, Test: f.Test}
	for k, d := range f.Day {
		if n, err := strconv.Atoi(k); err != nil || n != day {
			continue
		}
		s = overlay(s, Settings{Executor: d.Executor, Build: d.Build, Run: d.Run, Test: d.Test})
		for pk, p := range d.Part {
			if n, err := strconv.Atoi(pk); err == nil && n == part {
				s = overlay(s, p)
			}
		}
	}
	return s
}

// TestPlan returns the day's test command (aoc test). Its Run field is the
// test command; nothing is built first, since test tools build for themselves.
func (c *Contract) TestPlan(day int) (Plan, error) {
	var p Plan
	if c.make != nil {
		t := fmt.Sprintf("test-d%02d", day)
		if !c.make.has(t) {
			return p, fmt.Errorf("Makefile: no target %s: %w", t, ErrNoTest)
		}
		p = Plan{Executor: c.make.executor, Run: "make --no-print-directory -s " + t}
	} else {
		s := c.toml.settings(day, 0)
		if s.Test == "" {
			return p, fmt.Errorf("aoc.toml: %w for day %d", ErrNoTest, day)
		}
		p = Plan{Executor: s.Executor, Run: expand(s.Test, day, 0, "")}
	}
	if p.Executor == "" {
		return p, ErrNoExecutor
	}
	return p, nil
}

func overlay(base, over Settings) Settings {
	if over.Executor != "" {
		base.Executor = over.Executor
	}
	if over.Build != "" {
		base.Build = over.Build
	}
	if over.Run != "" {
		base.Run = over.Run
	}
	if over.Test != "" {
		base.Test = over.Test
	}
	return base
}

func expand(cmd string, day, part int, input string) string {
	return strings.NewReplacer(
		"{day}", strconv.Itoa(day),
		"{dd}", fmt.Sprintf("%02d", day),
		"{part}", strconv.Itoa(part),
		"{input}", ShellQuote(input),
	).Replace(cmd)
}

// ShellQuote quotes s for POSIX sh.
func ShellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r == '/' || r == '.' || r == '-' || r == '_' || r == '+' || r == ':' || r == '=' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ---- Makefile fallback ----------------------------------------------------

type makefile struct {
	executor string
	targets  map[string]bool
}

var (
	makeExecRe   = regexp.MustCompile(`(?m)^\s*(?:override\s+)?AOC_EXECUTOR\s*(?::{1,3}=|\?=|=)\s*([A-Za-z0-9_.-]+)\s*$`)
	makeTargetRe = regexp.MustCompile(`(?m)^([A-Za-z0-9_./%-]+(?:[ \t]+[A-Za-z0-9_./%-]+)*)[ \t]*:([^=]|$)`)
)

func parseMakefile(src string) *makefile {
	m := &makefile{targets: map[string]bool{}}
	if x := makeExecRe.FindStringSubmatch(src); x != nil {
		m.executor = x[1]
	}
	for _, x := range makeTargetRe.FindAllStringSubmatch(src, -1) {
		for _, t := range strings.Fields(x[1]) {
			m.targets[t] = true
		}
	}
	return m
}

// has reports whether a target exists, literally or through a pattern rule
// (e.g. run-d%-p1).
func (m *makefile) has(name string) bool {
	if m.targets[name] {
		return true
	}
	for t := range m.targets {
		if pre, suf, ok := strings.Cut(t, "%"); ok && !strings.Contains(suf, "%") &&
			len(name) > len(pre)+len(suf) && strings.HasPrefix(name, pre) && strings.HasSuffix(name, suf) {
			return true
		}
	}
	return false
}

func (m *makefile) resolve(day, part int, input string) (Plan, error) {
	run := fmt.Sprintf("run-d%02d-p%d", day, part)
	if !m.has(run) {
		return Plan{}, fmt.Errorf("Makefile: no target %s", run)
	}
	p := Plan{
		Executor: m.executor,
		Run:      fmt.Sprintf("make --no-print-directory -s %s INPUT=%s", run, ShellQuote(input)),
	}
	if b := fmt.Sprintf("build-d%02d", day); m.has(b) {
		p.Build = "make --no-print-directory -s " + b
		p.BuildKey = p.Build
	}
	if p.Executor == "" {
		return p, ErrNoExecutor
	}
	return p, nil
}
