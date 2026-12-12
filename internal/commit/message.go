// Package commit is `aoc commit`: a commit per part of a day (or one for
// both parts, `solution(d03)`) in the year's solutions repo, with a
// conventional subject (`solution(d03:p1): <the puzzle's title>`) and git
// trailers that later tooling can read back with `git interpret-trailers
// --parse`: the runtime and how it was measured, the solve times, the
// wrong answers, what ran it.
//
// aoc only proposes and runs a plain `git commit` in the repo: the user's own
// git config (signing, hooks) applies, nothing is pushed, and git history is
// the source of truth for what was committed before (a part's solution
// commit, its last Runtime). Puzzle text never enters a commit, except the
// title; inputs and answers never do: a file that holds your input is
// refused, one that holds an answer-like token is a warning.
package commit

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Commit types. The scope says what a commit is about: a part (`d03:p1`),
// several days (`d03,d05`, refactor) or nothing (lib, repo).
const (
	TypeSolution = "solution" // a newly solved part
	TypeLib      = "lib"      // shared code ([shared] paths)
	TypeFix      = "fix"      // a bug fix in a solution
	TypeRefactor = "refactor" // solutions adapted after a shared-code change
	TypePerf     = "perf"     // a runtime improvement
	TypeDraw     = "draw"     // a visualisation added or changed
	TypeMeasure  = "measure"  // a part's numbers, recorded after the fact: no files
	TypeRepo     = "repo"     // repo-level files (aoc.toml, go.mod, the README)
)

// Skeleton is the summary of the repo commit that goes first in a repo
// without commits: the repo-level files and the shared code, by themselves.
const Skeleton = "initial skeleton"

// TypeInfo is a type and what it is for, in one line: the dialog and
// `aoc help commit` show them.
type TypeInfo struct {
	Name string `json:"name"`
	Use  string `json:"use"`
}

// Types are every type, in the order they are offered.
var Types = []TypeInfo{
	{TypeSolution, "a newly solved part: the subject is the puzzle's title, with every trailer"},
	{TypeFix, "a bug fix in a solution: you write the summary; the runtime trailers"},
	{TypePerf, "a runtime improvement: Runtime, Runtime-Before (the part's last commit) and Speedup (benchmark medians on both sides)"},
	{TypeDraw, "a visualisation added or changed: you write the summary"},
	{TypeRefactor, "solutions adapted after a shared-code change: every changed day, one commit"},
	{TypeLib, "shared code alone: always its own commit, before the commit that needs it"},
	{TypeMeasure, "a part's numbers recorded after the fact: an empty commit with that part's trailers, no files"},
	{TypeRepo, "repo-level files (aoc.toml, go.mod, .gitignore, the README): you write the summary"},
}

// KnownType reports whether t is one of Types.
func KnownType(t string) bool {
	for _, x := range Types {
		if x.Name == t {
			return true
		}
	}
	return false
}

// partScoped types are about one part of one day.
func partScoped(t string) bool {
	return t == TypeSolution || t == TypeFix || t == TypePerf || t == TypeDraw || t == TypeMeasure
}

// Trailer keys. A commit about one part (scope `d03:p1`) uses them as they
// are; a commit about a whole day (`solution(d03)`, both parts at once)
// prefixes each part's own keys with the part (PartKey: `P1-Runtime`,
// `P2-Solve-Time`) and keeps the part-independent ones (Language,
// Solution, Runner) plain, once. Values are machine-readable, never prose: durations in Go's
// syntax (time.ParseDuration reads them back exactly), counts and bytes as
// integers, and fixed words.
const (
	KeyRuntime         = "Runtime"
	KeyRuntimeMethod   = "Runtime-Method"   // benchmark-median | fastest-run, -solve appended when the timing harness measured it
	KeyRuntimeSamples  = "Runtime-Samples"  // measured runs (benchmark only)
	KeyRuntimeGate     = "Runtime-Gate"     // canonical | non-canonical (benchmark only)
	KeyRuntimeExecutor = "Runtime-Executor" // vm-dev | native | vm (fastest-run only)
	KeyPeakMemory      = "Peak-Memory"      // bytes
	KeyRuntimeBefore   = "Runtime-Before"   // perf: the part's previous Runtime, from git
	KeySpeedup         = "Speedup"          // perf: Runtime-Before / Runtime
	KeySolveTime       = "Solve-Time"       // unlock to star
	KeySolveTimeMine   = "Solve-Time-Mine"  // your start to star
	KeyWrongAnswers    = "Wrong-Answers"    // only when > 0
	KeyLanguage        = "Language"         // the solution's executor
	KeySolution        = "Solution"         // only when not main
	KeyRunner          = "Runner"           // aoc and its version
)

// Runtime methods and gates. A Runtime the timing harness measured (the
// solve call alone, aoc.toml timing = "harness") says so in its
// Runtime-Method: MethodBenchmarkSolve, MethodFastestSolve.
const (
	MethodBenchmark      = "benchmark-median"
	MethodFastest        = "fastest-run"
	MethodBenchmarkSolve = MethodBenchmark + SolveSuffix
	MethodFastestSolve   = MethodFastest + SolveSuffix
	GateCanonical        = "canonical"
	GateNon              = "non-canonical"
)

// SolveSuffix ends the Runtime-Method of a solve time.
const SolveSuffix = "-solve"

// TimingHarness is Runtime.Timing for a solve time (runs.TimingHarness).
const TimingHarness = "harness"

// Trailer is one `Key: value` line.
type Trailer struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// File is one path a commit includes (relative to the contract's
// directory, slash-separated) and what happened to it.
type File struct {
	Path   string `json:"path"`
	Status string `json:"status"` // added | modified | deleted
}

// Commit is one commit of a plan, as it will be made.
type Commit struct {
	Type     string    `json:"type"`
	Scope    string    `json:"scope,omitempty"` // d03:p1, d03 (both parts), d03,d05; none for lib and repo
	Part     int       `json:"part,omitempty"`  // part-scoped commits; 0 for a day's
	Summary  string    `json:"summary"`
	Body     string    `json:"body,omitempty"`
	Trailers []Trailer `json:"trailers,omitempty"`
	Files    []File    `json:"files"`
	// Empty: the commit has no files, only its message (a measure commit,
	// or a solution commit of a part whose code was committed by hand).
	Empty bool `json:"empty,omitempty"`
	// Stats is the README this commit carries with the stats table of
	// its own tree (AttachStats): its path is also in Files.
	Stats *StatsFile `json:"stats,omitempty"`
}

// StatsFile is the README a commit carries: its path (relative to the
// contract's directory) and the whole content committed, which is the
// README the commit would otherwise have with only the stats section
// replaced.
type StatsFile struct {
	Path    string `json:"path"`
	Content string `json:"-"`
	// Table is the stats section it holds (markers included).
	Table string `json:"-"`
}

// Subject is the first line: `type(scope): summary`.
func (c Commit) Subject() string {
	if c.Scope == "" {
		return c.Type + ": " + c.Summary
	}
	return fmt.Sprintf("%s(%s): %s", c.Type, c.Scope, c.Summary)
}

// Message is the whole commit message: the subject, the body if any, then
// the trailers as the last paragraph, where git looks for them.
func (c Commit) Message() string {
	var b strings.Builder
	b.WriteString(c.Subject())
	b.WriteString("\n")
	if body := strings.TrimSpace(c.Body); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	if len(c.Trailers) > 0 {
		b.WriteString("\n")
		for _, t := range c.Trailers {
			b.WriteString(t.Key + ": " + t.Value + "\n")
		}
	}
	return b.String()
}

// PartScope is a part's scope, `d03:p1`.
func PartScope(day, part int) string { return fmt.Sprintf("d%02d:p%d", day, part) }

// DayScope is a whole day's scope, `d03`: a solution commit of both parts.
func DayScope(day int) string { return fmt.Sprintf("d%02d", day) }

// PartKey is a part's own trailer key in a day-scoped commit: `P1-Runtime`.
func PartKey(part int, key string) string { return fmt.Sprintf("P%d-%s", part, key) }

// DaysScope is a refactor's scope, `d03,d05`.
func DaysScope(days []int) string {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = fmt.Sprintf("d%02d", d)
	}
	return strings.Join(parts, ",")
}

// OneLine makes a summary one line: a subject cannot span lines.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Runtime is a part's runtime of exactly the code being committed: the
// median of its benchmark when there is one, else its fastest correct speed
// run on your input.
type Runtime struct {
	NS       int64  `json:"ns"`
	Method   string `json:"method"`             // MethodBenchmark | MethodFastest
	Samples  int    `json:"samples,omitempty"`  // benchmark: measured runs
	Gate     string `json:"gate,omitempty"`     // benchmark: GateCanonical | GateNon
	Executor string `json:"executor,omitempty"` // fastest run: where it ran
	PeakRSS  int64  `json:"peak_rss,omitempty"` // bytes; 0: not measured
	Run      int    `json:"run,omitempty"`      // fastest run: its #N in the day's log
	// Timing is TimingHarness when NS is the solve call alone (the timing
	// harness), "" for the process's time.
	Timing string `json:"timing,omitempty"`
}

// MethodValue is the Runtime-Method trailer's value: the method, with
// SolveSuffix for a solve time.
func (rt Runtime) MethodValue() string {
	if rt.Timing == TimingHarness {
		return rt.Method + SolveSuffix
	}
	return rt.Method
}

// Part is what is known about one part for its commit; nil pointers and
// zero values are unknown, and their trailers are left out.
type Part struct {
	Part     int    `json:"part"`
	Solution string `json:"solution,omitempty"` // "" for main
	Runtime  *Runtime
	// Before is the Runtime trailer of the part's latest commit that has
	// one (same solution), read from git; BeforeCommit is that commit and
	// BeforeMethod its Runtime-Method ("" when it has none).
	Before       *time.Duration
	BeforeCommit string
	BeforeMethod string
	Official     *time.Duration // unlock to star
	Yours        *time.Duration // your start to star
	Wrong        int            // wrong answers submitted
	Language     string
	Accepted     bool
	// Committed is the part's solution commit (short hash), "" when git
	// history has none: the part was never committed.
	Committed string
	// CodeRun is why the current code is not known to give the accepted
	// answer ("" when a run of it did): the code_changed warning.
	CodeRun string
	// Differs is the current code's disagreement on your input for the
	// part ("" when none was seen): the nondeterministic warning.
	Differs string
}

// Comparable reports whether the part's Runtime and its Runtime-Before can
// be compared: both benchmark medians (LastRuntime already keeps the
// timing the same). Only then is there a Speedup and a perf suggestion: a
// dev run is one call in a warm VM, often with turbo on, and a benchmark
// is a median under the benchmark gate; their ratio says nothing.
func (p Part) Comparable() bool {
	return p.Runtime != nil && p.Before != nil && p.Runtime.Method == MethodBenchmark && strings.HasPrefix(p.BeforeMethod, MethodBenchmark)
}

// Duration is d in Go's duration syntax, exactly (1.320412ms).
func Duration(d time.Duration) string { return d.String() }

// Speedup is before/now, rounded to two decimals and printed without
// trailing zeros: 3.2, 1.04, 12.35.
func Speedup(before, now time.Duration) string {
	if now <= 0 {
		return ""
	}
	x := float64(before) / float64(now)
	return strconv.FormatFloat(float64(int64(x*100+0.5))/100, 'f', -1, 64)
}

// runtimeTrailers are the runtime set: the Runtime with how it was
// measured, the peak memory, and the solution it belongs to.
func runtimeTrailers(p Part) []Trailer {
	rt := p.Runtime
	if rt == nil {
		return nil
	}
	ts := []Trailer{{KeyRuntime, Duration(time.Duration(rt.NS))}, {KeyRuntimeMethod, rt.MethodValue()}}
	if rt.Method == MethodBenchmark {
		if rt.Samples > 0 {
			ts = append(ts, Trailer{KeyRuntimeSamples, strconv.Itoa(rt.Samples)})
		}
		if rt.Gate != "" {
			ts = append(ts, Trailer{KeyRuntimeGate, rt.Gate})
		}
	} else if rt.Executor != "" {
		ts = append(ts, Trailer{KeyRuntimeExecutor, rt.Executor})
	}
	if rt.PeakRSS > 0 {
		ts = append(ts, Trailer{KeyPeakMemory, strconv.FormatInt(rt.PeakRSS, 10)})
	}
	return ts
}

func solutionTrailer(p Part) []Trailer {
	if p.Solution == "" || p.Solution == "main" {
		return nil
	}
	return []Trailer{{KeySolution, p.Solution}}
}

// partTrailers are everything a part has of its own: the runtime set
// (without Solution), the solve times and the wrong answers.
func partTrailers(p Part) []Trailer {
	ts := runtimeTrailers(p)
	if p.Official != nil {
		ts = append(ts, Trailer{KeySolveTime, Duration(*p.Official)})
	}
	if p.Yours != nil {
		ts = append(ts, Trailer{KeySolveTimeMine, Duration(*p.Yours)})
	}
	if p.Wrong > 0 {
		ts = append(ts, Trailer{KeyWrongAnswers, strconv.Itoa(p.Wrong)})
	}
	return ts
}

// commonTrailers are the part-independent ones: Language, Solution, Runner.
func commonTrailers(language string, p Part, runner string) []Trailer {
	var ts []Trailer
	if language != "" {
		ts = append(ts, Trailer{KeyLanguage, language})
	}
	ts = append(ts, solutionTrailer(p)...)
	if runner != "" {
		ts = append(ts, Trailer{KeyRunner, runner})
	}
	return ts
}

// Trailers are the trailers a commit of type t carries for a part, in a
// fixed order, each only when its data exists: solution the full set,
// measure the part's own (with Solution, which says whose numbers they
// are), fix the runtime set, perf the runtime set with Runtime-Before and
// (benchmark medians on both sides only: Part.Comparable) Speedup, the
// others none. runner is `aoc <version>`.
func Trailers(t string, p Part, runner string) []Trailer {
	var ts []Trailer
	switch t {
	case TypeSolution:
		ts = append(partTrailers(p), commonTrailers(p.Language, p, runner)...)
	case TypeMeasure:
		if ts = partTrailers(p); ts != nil {
			ts = append(ts, solutionTrailer(p)...)
		}
	case TypeFix:
		if ts = runtimeTrailers(p); ts != nil {
			ts = append(ts, solutionTrailer(p)...)
		}
	case TypePerf:
		if ts = runtimeTrailers(p); ts != nil {
			if p.Before != nil {
				ts = append(ts, Trailer{KeyRuntimeBefore, Duration(*p.Before)})
				if s := Speedup(*p.Before, time.Duration(p.Runtime.NS)); s != "" && p.Comparable() {
					ts = append(ts, Trailer{KeySpeedup, s})
				}
			}
			ts = append(ts, solutionTrailer(p)...)
		}
	}
	return ts
}

// DayTrailers are a day-scoped solution commit's trailers (both parts in
// one commit): each part's own under its prefix (P1- first), only for the
// parts that are accepted, then Language, Solution and Runner once. The
// language is the first part's that names one.
func DayTrailers(parts []Part, runner string) []Trailer {
	var ts []Trailer
	language := ""
	for _, p := range parts {
		if language == "" {
			language = p.Language
		}
		if !p.Accepted {
			continue
		}
		for _, t := range partTrailers(p) {
			ts = append(ts, Trailer{PartKey(p.Part, t.Key), t.Value})
		}
	}
	var sol Part
	if len(parts) > 0 {
		sol = parts[0]
	}
	return append(ts, commonTrailers(language, sol, runner)...)
}
