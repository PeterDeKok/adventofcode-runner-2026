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
	Build    string `toml:"build,omitempty" doc:"build command (shell), run once per mode before the run phase; placeholders allowed, {tags} for go build -tags"`
	Run      string `toml:"run,omitempty" doc:"run command (shell); placeholders {day} {dd} {part} {input} {tags} {mode}"`
	Test     string `toml:"test,omitempty" doc:"optional test command (shell) for aoc test; placeholders {day} {dd}; sample data in $PUZZLE_SAMPLES"`
}

// File is aoc.toml.
type File struct {
	Schema   int    `toml:"schema" doc:"format version"`
	Executor string `toml:"executor,omitempty" doc:"default executor"`
	Build    string `toml:"build,omitempty" doc:"default build command"`
	Run      string `toml:"run,omitempty" doc:"default run command"`
	Test     string `toml:"test,omitempty" doc:"default test command (aoc test), e.g. go test ./{dir}"`
	// Timing is how speed runs and benchmarks are timed (TimingProcess,
	// TimingHarness); "" is process.
	Timing string `toml:"timing,omitempty" doc:"how speed runs and benchmarks are timed: process (default: the run's process, start to exit) | harness (Go: aoc builds the solution's package with its own main around solve(part int, input string) (R, error) and times that one call; process timing when the package has no such solve)"`
	// Layout and SolutionDir say where a day's code lives (dNN/aoc.toml is
	// read from the day directory).
	Layout      string `toml:"layout,omitempty" doc:"day directory, placeholders {day} {dd} (default d{dd})"`
	SolutionDir string `toml:"solution_dir,omitempty" doc:"directory of an extra solution, placeholders {daydir} {solution} (default {daydir}/{solution})"`
	// Day is keyed by the day number ("07" or "7").
	Day map[string]DayFile `toml:"day,omitempty" doc:"per-day overrides, keyed by day number ([day.07])"`
	// Shared tells aoc about the repo's shared code, whatever its layout.
	Shared *Shared `toml:"shared,omitempty" doc:"optional: the repo's shared code ([shared]); without it nothing layout-specific happens"`
}

// Shared is the [shared] table: where the repo's shared code is, and how to
// test it. aoc knows "shared code", never a fixed layout such as lib/.
type Shared struct {
	Paths []string `toml:"paths,omitempty" doc:"directories (or files) of shared code, relative to the repo, e.g. [\"lib\"]; aoc setup copies them into a new year's repo"`
	Test  string   `toml:"test,omitempty" doc:"the command aoc test shared runs (shell), e.g. go test ./lib/...; placeholders {tags} {mode}"`
}

// DayFile is a [day.NN] table, and the content of a day file dNN/aoc.toml
// (which also has a schema).
type DayFile struct {
	Schema   int                     `toml:"schema,omitempty" doc:"format version (day files only)"`
	Executor string                  `toml:"executor,omitempty" doc:"executor for this day"`
	Build    string                  `toml:"build,omitempty" doc:"build command for this day"`
	Run      string                  `toml:"run,omitempty" doc:"run command for this day"`
	Test     string                  `toml:"test,omitempty" doc:"test command for this day"`
	Bench    string                  `toml:"bench,omitempty" doc:"the solution the team benchmarks (default main)"`
	Part     map[string]Settings     `toml:"part,omitempty" doc:"per-part overrides ([day.12.part.2])"`
	Solution map[string]SolutionFile `toml:"solution,omitempty" doc:"extra solutions, declared by name ([day.12.solution.fast]); main always exists"`
}

// SolutionFile is a [solution.NAME] table: overrides for one solution.
type SolutionFile struct {
	Executor string              `toml:"executor,omitempty" doc:"executor for this solution"`
	Build    string              `toml:"build,omitempty" doc:"build command for this solution"`
	Run      string              `toml:"run,omitempty" doc:"run command for this solution"`
	Test     string              `toml:"test,omitempty" doc:"test command for this solution"`
	Part     map[string]Settings `toml:"part,omitempty" doc:"per-part overrides for this solution"`
}

func (d DayFile) settings() Settings {
	return Settings{Executor: d.Executor, Build: d.Build, Run: d.Run, Test: d.Test}
}

func (s SolutionFile) settings() Settings {
	return Settings{Executor: s.Executor, Build: s.Build, Run: s.Run, Test: s.Test}
}

func init() {
	formats.Register(formats.Format{
		Name:     "aoc.toml",
		Path:     "<solution repo>/aoc.toml (lives in the solution repo, not the data dir)",
		Encoding: "TOML",
		Schema:   Schema,
		Doc: `The solution contract. Settings layer global -> day ([day.NN], then the day file
dNN/aoc.toml) -> day part -> solution ([solution.NAME]) -> solution part; aoc contract DAY
shows where each value comes from. A day has the solution main plus the ones declared. The run
command gets the input path and part through placeholders and prints the answer on stdout.
Every build and run has a mode (speed, debug, draw; aoc run -mode, the dashboard's switch;
default debug for samples, speed for your input, always speed for benchmarks): AOC_MODE in the
environment, {mode} in commands, and {tags} = "" | DEBUG | DEBUG,DRAW for go build -tags "{tags}".
Each mode is built separately. Channels: stdout is the answer (last line), stderr debug output,
drawings are .jsonl frames files in $AOC_OUT.
Optional self-timing: print a line {"aoc_timing_ns": N} on stderr. timing = "harness" (Go) times
only the solve call: aoc builds the package with a generated main (the solution's main renamed,
nothing in the repo changed) that reads the input, calls solve(part, input) once between two
clock reads, prints the answer as fmt.Println does (an error: "part N: <err>" on stderr, exit
status 3) and reports the time on a private descriptor; speed runs and benchmarks then record
solve_ns next to the process times. Without aoc.toml, a
Makefile with targets run-dDD-pP (INPUT=<path>), optional build-dDD, and AOC_EXECUTOR := <name>
(extra solutions: run-dDD-pP-NAME, build-dDD-NAME, test-dDD-NAME)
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
	days map[int]*dayDir // day files read so far
	// NoLinks refuses day files reached through a symbolic link (teammates'
	// checkouts: a link could point at host files).
	NoLinks bool
}

// Plan is what to execute for one day and part. Commands are shell commands
// with placeholders already substituted.
type Plan struct {
	Executor string
	Build    string // empty: nothing to build
	Run      string
	// BuildKey identifies the build so identical builds run once per
	// invocation: the expanded command and the mode.
	BuildKey string
	// Timing is the contract's timing method (TimingProcess or
	// TimingHarness); the runner and benchmarks decide per run whether
	// the harness can be used (package harness).
	Timing string
}

// Timing methods (aoc.toml timing).
const (
	// TimingProcess times the run's process, start to exit (the default).
	TimingProcess = "process"
	// TimingHarness times the solve call alone, with a harness main aoc
	// builds around the solution's solve function (Go).
	TimingHarness = "harness"
)

// CheckTiming validates an aoc.toml timing value ("" is process).
func CheckTiming(t string) error {
	switch t {
	case "", TimingProcess, TimingHarness:
		return nil
	}
	return fmt.Errorf("timing %q: use %s or %s", t, TimingProcess, TimingHarness)
}

// Timing is the repo's timing method: TimingProcess unless aoc.toml says
// harness (a Makefile contract has no setting).
func (c *Contract) Timing() string {
	if c.toml != nil && c.toml.Timing == TimingHarness {
		return TimingHarness
	}
	return TimingProcess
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
		for _, p := range []struct{ key, v string }{{"layout", f.Layout}, {"solution_dir", f.SolutionDir}} {
			if err := checkRel(p.v); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", filepath.Join(dir, "aoc.toml"), p.key, err)
			}
		}
		if err := CheckTiming(f.Timing); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "aoc.toml"), err)
		}
		if f.Shared != nil {
			for _, p := range f.Shared.Paths {
				if err := checkRel(p); err != nil || p == "" {
					return nil, fmt.Errorf("%s: shared.paths: %q must be a relative path inside the repo", filepath.Join(dir, "aoc.toml"), p)
				}
			}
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

// solutions lists the extra solutions named by literal run-dDD-pP-NAME targets.
func (m *makefile) solutions(day int) []string {
	re := regexp.MustCompile(fmt.Sprintf(`^run-d%02d-p[12]-(%s)$`, day, solutionNameExpr))
	seen := map[string]bool{}
	var out []string
	for t := range m.targets {
		if x := re.FindStringSubmatch(t); x != nil && !seen[x[1]] && x[1] != Main && x[1] != "all" {
			seen[x[1]] = true
			out = append(out, x[1])
		}
	}
	return out
}

func suffix(solution string) string {
	if solution == Main || solution == "" {
		return ""
	}
	return "-" + solution
}

func (m *makefile) resolve(day, part int, solution, input, mode string) (Plan, error) {
	run := fmt.Sprintf("run-d%02d-p%d%s", day, part, suffix(solution))
	if !m.has(run) {
		return Plan{}, fmt.Errorf("Makefile: no target %s", run)
	}
	p := Plan{
		Timing:   TimingProcess,
		Executor: m.executor,
		Run:      fmt.Sprintf("make --no-print-directory -s %s INPUT=%s", run, ShellQuote(input)),
	}
	if b := fmt.Sprintf("build-d%02d%s", day, suffix(solution)); m.has(b) {
		p.Build = "make --no-print-directory -s " + b
		p.BuildKey = BuildKey(p.Build, mode)
	}
	if p.Executor == "" {
		return p, ErrNoExecutor
	}
	return p, nil
}
