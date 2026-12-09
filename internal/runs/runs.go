// Package runs is the append-only run log: runs/<year>/d<DD>.jsonl, one run
// per line, with verdict and metrics.
package runs

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Schema is the current run record schema.
const Schema = 1

// MeasurementVersion changes whenever how anything is measured changes.
// It is the version of process-timed runs and benchmarks; harness-timed
// ones (aoc.toml timing = "harness") have MeasurementHarness, so the two
// are never compared as the same thing (Measurement).
const MeasurementVersion = 1

// MeasurementHarness is the measurement version of runs and benchmarks
// the timing harness measured: solve_ns next to the process times, and
// the process is the harness binary (the solution's package with aoc's
// main), not the solution's own.
const MeasurementHarness = 2

// Measurement is the measurement version for a timing (TimingHarness or
// anything else: process).
func Measurement(timing string) int {
	if timing == TimingHarness {
		return MeasurementHarness
	}
	return MeasurementVersion
}

// Timing methods a record names (contract.TimingProcess and
// contract.TimingHarness). Records from before the field have none:
// process.
const (
	TimingProcess = "process"
	TimingHarness = "harness"
)

// DebugTimingNote ends the timing note of adoc:"run mode: speed | debug | draw (AOC_MODE, {tags}); profile: a profile run (aoc profile; the speed build in a loop, never counted as a runtime); absent: older runs, which count as speed"or draw run in a repo
// with timing = "harness" (after the mode: "debug mode: ..."): expected,
// so the views mark it quietly rather than as a fallback (DebugTiming).
const DebugTimingNote = " mode: timed as a process (the timing harness times speed runs only)"

// DebugTiming reports whether a run fell back to process timing because it
// is a debug or draw run (expected: marked quietly), rather than a speed
// run that wanted the harness and did not get it (worth a warning).
func DebugTiming(r Record) bool {
	return r.Timing == TimingProcess && (r.Variant == "debug" || r.Variant == "draw")
}

// Headline is what a run's runtime is shown as: the solve time when the
// timing harness measured it (TimingHarness), else the process wall time
// (TimingProcess). ok is false when the run has neither.
func (m Metrics) Headline() (ns int64, timing string, ok bool) {
	switch {
	case m.SolveNS != nil:
		return *m.SolveNS, TimingHarness, true
	case m.WallNS != nil:
		return *m.WallNS, TimingProcess, true
	}
	return 0, "", false
}

// Faster reports whether a runtime (ns, timing) beats another as a part's
// best: a solve time beats any process time (the two do not measure the
// same thing, and the solve time is the one asked for), else the lower
// wins. An empty other timing means there is none yet.
func Faster(ns int64, timing string, otherNS int64, otherTiming string) bool {
	if otherTiming == "" {
		return true
	}
	if (timing == TimingHarness) != (otherTiming == TimingHarness) {
		return timing == TimingHarness
	}
	return ns < otherNS
}

// Verdicts.
const (
	Correct    = "correct"    // output matches a proven answer
	Wrong      = "wrong"      // output differs from a proven answer
	Unverified = "unverified" // no proven answer exists for this input
	TimedOut   = "timed_out"  // hit the time limit
	Failed     = "failed"     // build error, crash, or no executor
	// Cancelled: the run was stopped before it finished (Reason says why:
	// ReasonCancelButton, ...). It never counts: no best time,
	// determinism check, README, commit Runtime or benchmark takes it.
	Cancelled = "cancelled"
)

// VariantProfile is the variant of a profile run (aoc profile): the
// solution's speed build, called in a loop with profiling on, in the dev VM
// or natively. It never counts toward a part's runtime (besttime), the
// determinism check, the README, a commit's Runtime or benchmarks.
const VariantProfile = "profile"

// Profiled reports whether the record is a profile run (VariantProfile).
func (r Record) Profiled() bool { return r.Variant == VariantProfile }

// TriggerWatch marks runs the watcher started after a save.
const TriggerWatch = "watch"

// Tiers say how comparable a metric is.
const (
	TierComparable = "comparable"
	TierIndicative = "indicative"
	TierFun        = "fun"
)

// MetricTiers maps each metric key to its tier, so no UI presents a fun
// number as a comparable one.
var MetricTiers = map[string]string{
	"wall_ns":      TierComparable,
	"user_ns":      TierComparable,
	"sys_ns":       TierComparable,
	"peak_rss":     TierComparable,
	"instructions": TierComparable,
	"solve_ns":     TierComparable,
	"self_ns":      TierIndicative,
	"build_ns":     TierIndicative,
}

// Record is one run.
type Record struct {
	Schema int       `json:"schema" doc:"format version"`
	ID     string    `json:"id" doc:"unique run id"`
	At     time.Time `json:"at" doc:"when the run finished"`
	Year   int       `json:"year" doc:"event year"`
	Day    int       `json:"day" doc:"puzzle day"`
	Part   int       `json:"part" doc:"1 or 2"`
	// Solution is which of the day's solutions ran; absent means main.
	Solution string `json:"solution,omitempty" doc:"the day's solution that ran (absent: main)"`

	Input     string `json:"input" doc:"sha256 of the input (its directory under inputs/)"`
	InputKind string `json:"input_kind" doc:"input | sample"`
	Personal  bool   `json:"personal,omitempty" doc:"the user's own input"`
	// Params are the sample part's params the run got (AOC_PARAM_*).
	Params map[string]string `json:"params,omitempty" doc:"samples: the part's params the run got as AOC_PARAM_<NAME> (absent: none, every run on a real input, and older runs)"`

	Answer             string `json:"answer,omitempty" doc:"what the solution printed (last non-empty stdout line)"`
	Expected           string `json:"expected,omitempty" doc:"the answer it was judged against"`
	ExpectedProvenance string `json:"expected_provenance,omitempty" doc:"provenance of expected: accepted | attested | confirmed | suggested"`
	Verdict            string `json:"verdict" doc:"correct | wrong | unverified | timed_out | failed | cancelled (stopped before it finished: it never counts)"`
	Reason             string `json:"reason,omitempty" doc:"why a run failed; for cancelled: cancel button | client gone | watcher | shutdown | interrupted"`
	Gate               bool   `json:"gate,omitempty" doc:"a confirmed sample: failing it blocks the personal run"`

	Executor string `json:"executor,omitempty" doc:"declared executor (go, node)"`
	Mode     string `json:"mode" doc:"native | vm"`
	Repo     string `json:"repo,omitempty" doc:"solution repo path"`
	Form     string `json:"form,omitempty" doc:"aoc.toml | Makefile"`
	Commit   string `json:"commit,omitempty" doc:"git commit of the solution repo"`
	Dirty    bool   `json:"dirty,omitempty" doc:"the working tree had uncommitted changes"`
	// Code tells runs of the same code apart from runs of code that changed
	// since, whether committed or not (the submit card's "current code").
	Code string `json:"code,omitempty" doc:"hash of the day's code the run saw: the files a VM gets, without other days' directories and Markdown files at any depth (absent: older runs)"`
	// Variant is the run mode (contract.ModeFor). Named so because Mode
	// was taken by where the run happened.
	Variant string `json:"variant,omitempty" doc:"run mode: speed | debug | draw (AOC_MODE, {tags}); absent: older runs, which count as speed"`
	// Trigger is absent for runs someone asked for (aoc run, r, t).
	Trigger string `json:"trigger,omitempty" doc:"what started the run: absent for a command (aoc run, the dashboard's r and t); watch for a re-run on save"`

	Metrics            Metrics `json:"metrics" doc:"measurements; absent means unavailable, never faked"`
	MeasurementVersion int     `json:"measurement_version" doc:"bumped whenever measurement changes: 1 process timing, 2 the timing harness (solve_ns)"`
	// Timing and TimingNote: how the run was timed when the contract asks
	// for the timing harness (aoc.toml timing = "harness").
	Timing      string `json:"timing,omitempty" doc:"harness: metrics.solve_ns is the solve call alone (aoc.toml timing = \"harness\"); process: the contract asked for the harness but the run is timed as a process (timing_note says why); absent: process timing, as the contract asks"`
	TimingNote  string `json:"timing_note,omitempty" doc:"why a run the contract wanted harness-timed is timed as a process"`
	Bench       string `json:"bench,omitempty" doc:"VM runs: canonical (benchmark gate passed) or non-canonical: <failed checks>"`
	ToolVersion string `json:"tool_version,omitempty" doc:"aoc version that made the run (release tag, or a git description for source builds)"`
	Output      bool   `json:"output,omitempty" doc:"what the run printed is recorded (runs/<year>/d<DD>/<id>.out.jsonl)"`
	Files       int    `json:"files,omitempty" doc:"files the run wrote to AOC_OUT, kept in runs/<year>/d<DD>/<id>.files/"`
	FilesCut    bool   `json:"files_cut,omitempty" doc:"some AOC_OUT files were dropped (over 1000 files or 64 MiB, or links)"`
	// Printed and FilesDropped say what the output and files cost, kept or
	// not: a run that prints in a hot loop shows it here.
	Printed      *OutputCost   `json:"printed,omitempty" doc:"what the run printed, recorded or not (absent: nothing, or older runs)"`
	FilesDropped *FilesDropped `json:"files_dropped,omitempty" doc:"AOC_OUT files that were not kept (absent: none, or older runs)"`
	// Profile is a profile run's facts (Variant VariantProfile); its report
	// files are in the run's files directory.
	Profile *ProfileInfo `json:"profile,omitempty" doc:"profile runs: the loop, its repeatability and the baseline (absent: every other run)"`
}

// OutputCost counts the bytes a run printed per stream, including what the
// recording cap cut (counted, never stored).
type OutputCost struct {
	Out   int64 `json:"out,omitempty" doc:"bytes on stdout"`
	Err   int64 `json:"err,omitempty" doc:"bytes on stderr"`
	Build int64 `json:"build,omitempty" doc:"bytes of build output"`
	// CutAtNS is when the recording reached its cap, since that phase
	// started; Cap the cap then (it can differ per run).
	CutAtNS *int64 `json:"cut_at_ns,omitempty" doc:"when the recording reached its cap, ns since its phase started (absent: not cut)"`
	Cap     int64  `json:"cap,omitempty" doc:"the recording cap in bytes, when it cut"`
	// More: a VM sends only the first 256 MiB of each stream (16 MiB from an
	// older guest agent), so the run
	// printed more than was counted.
	More bool `json:"more,omitempty" doc:"a VM sent only the first 256 MiB (an older guest agent: 16 MiB) of a stream: the run printed more than counted"`
}

// Total is every byte counted.
func (p OutputCost) Total() int64 { return p.Out + p.Err + p.Build }

// FilesDropped is what a run wrote to AOC_OUT that was not kept.
type FilesDropped struct {
	Files int      `json:"files" doc:"files not kept"`
	Bytes int64    `json:"bytes,omitempty" doc:"their size (counted, never stored)"`
	Why   []string `json:"why,omitempty" doc:"the limits: 1000-file limit, 64 MiB limit, not regular files"`
}

// Metrics are best effort: a nil field was not available.
type Metrics struct {
	WallNS       *int64 `json:"wall_ns,omitempty" doc:"run wall time: the process's own, measured next to it in the VM (older VM runs: the host's round trip); native runs: measured by the host (comparable)"`
	UserNS       *int64 `json:"user_ns,omitempty" doc:"user CPU time (comparable)"`
	SysNS        *int64 `json:"sys_ns,omitempty" doc:"system CPU time (comparable)"`
	PeakRSS      *int64 `json:"peak_rss,omitempty" doc:"peak memory in bytes (native: max RSS; vm: cgroup memory.peak) (comparable)"`
	Instructions *int64 `json:"instructions,omitempty" doc:"instruction count from perf counters (comparable; vm only)"`
	SolveNS      *int64 `json:"solve_ns,omitempty" doc:"the solve call alone, timed by aoc's harness around solve(part, input) (comparable; timing = \"harness\" only)"`
	SelfNS       *int64 `json:"self_ns,omitempty" doc:"the solution's own reported timing (indicative)"`
	BuildNS      *int64 `json:"build_ns,omitempty" doc:"build phase wall time (indicative)"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "runs",
		Path:     "runs/<year>/d<DD>.jsonl",
		Encoding: "JSON Lines",
		Schema:   Schema,
		Doc: `One line per run of a solution against one input. "correct" only ever means "matches an
answer AoC accepted" (or an attested one); there is no consensus fallback. Runs recorded as
unverified can be re-judged later against answers that became proven since. Contains answers:
keep it local.`,
		Example: Record{},
	})
}

// I64 returns a pointer for metric fields.
func I64(v int64) *int64 { return &v }

// Log is rooted at the data dir.
type Log struct{ Root string }

func (l Log) path(year, day int) string {
	return filepath.Join(l.Root, "runs", fmt.Sprint(year), fmt.Sprintf("d%02d.jsonl", day))
}

// Append adds a record.
func (l Log) Append(r Record) error {
	r.Schema = Schema
	return store.AppendJSON(l.path(r.Year, r.Day), r)
}

// Read returns a day's runs, oldest first.
func (l Log) Read(year, day int) ([]Record, []store.Issue, error) {
	return store.ReadJSONL[Record](l.path(year, day), Schema)
}

// Judge returns the verdict of an answer against an input's answers for a
// part, plus what it was judged against. Samples are judged against confirmed
// or suggested answers; inputs only against proven ones.
func Judge(answer string, a inputs.Answers, part int) (verdict, expected, provenance string) {
	exp := a.Part(part)
	if exp == nil {
		return Unverified, "", ""
	}
	if a.Kind == inputs.KindInput && !exp.Proven() {
		return Unverified, "", ""
	}
	if answer == exp.Value {
		return Correct, exp.Value, exp.Provenance
	}
	return Wrong, exp.Value, exp.Provenance
}

// ParamsStale reports whether a sample run ran with other params than its
// sample's part has now (a: the sample's answers): its result no longer
// says anything about the sample, as when the code changed since.
func ParamsStale(r Record, a inputs.Answers) bool {
	if r.InputKind != inputs.KindSample {
		return false
	}
	exp := a.Part(r.Part)
	return exp != nil && !inputs.SameParams(exp.Params, r.Params)
}

// Label is how a run's input is shown: what (sample 3, input 3f9a1c, your
// input), then the params it ran with, "sample 3 · steps=6".
func Label(what string, params map[string]string) string {
	if len(params) == 0 {
		return what
	}
	return what + " · " + inputs.ParamsText(params)
}

// Rejudge returns a record's verdict in the light of current answers: an
// unverified run becomes correct or wrong once its input has a proven answer,
// and a sample run follows its sample's expected answer when that was
// corrected since (aoc samples confirm -answer), so its verdict always
// matches the expected answer shown beside it. A sample whose answer was
// dropped keeps the verdict it was given. Failed and timed-out runs keep
// theirs. The log itself is never edited.
func Rejudge(r Record, a inputs.Answers) Record {
	if r.Answer == "" {
		return r
	}
	if r.InputKind == inputs.KindSample && (r.Verdict == Correct || r.Verdict == Wrong) {
		// A run with other params than the sample has now answered another
		// question: it keeps its verdict and shows as stale (ParamsStale).
		if exp := a.Part(r.Part); exp != nil && inputs.SameParams(exp.Params, r.Params) && (exp.Value != r.Expected || exp.Provenance != r.ExpectedProvenance) {
			r.Verdict, r.Expected, r.ExpectedProvenance = Judge(r.Answer, a, r.Part)
		}
		return r
	}
	if r.Verdict != Unverified {
		return r
	}
	v, exp, prov := Judge(r.Answer, a, r.Part)
	if v != Unverified {
		r.Verdict, r.Expected, r.ExpectedProvenance = v, exp, prov
	}
	return r
}

// ProfileInfo is what a profile run's record says about it; the rest is in
// its files (profile.json, summary.txt, report.html, ...).
type ProfileInfo struct {
	// Calls is how many times solve was called in all (the CPU loop, the
	// allocation and trace windows); Samples the CPU samples collected.
	Calls   int `json:"calls" doc:"solve calls in all: the CPU loop plus the allocation and trace windows"`
	Samples int `json:"samples,omitempty" doc:"CPU samples collected (100 per second of CPU)"`
	Target  int `json:"target,omitempty" doc:"the CPU sample target the loop ran for (aoc profile -samples)"`
	// MedianNS is the median solve call of the CPU loop: profiled, not a
	// benchmark.
	MedianNS int64 `json:"median_ns,omitempty" doc:"median solve call of the CPU loop, profiling on (not a benchmark)"`
	// Repeatable is "consistent" (every call gave the first call's answer)
	// or "unchecked" (one call fit in the time limit).
	Repeatable string `json:"repeatable,omitempty" doc:"consistent: every call gave the first call's answer; unchecked: only one call fit in the time limit"`
	// Of is "head" for the profile of the HEAD snapshot made as the
	// baseline of a working-tree profile in the same invocation.
	Of string `json:"of,omitempty" doc:"head: the committed code (a snapshot of HEAD), profiled as the baseline; absent: the working tree"`
	// Baseline is the run this one was compared with ("" none) and
	// BaselineKind how it was chosen.
	Baseline     string `json:"baseline,omitempty" doc:"id of the profile run this one is compared with (absent: none)"`
	BaselineKind string `json:"baseline_kind,omitempty" doc:"committed: the last committed code's profile; previous: the previous profile run of the part"`
	// Report is the report's file name in the run's files directory.
	Report string `json:"report,omitempty" doc:"the self-contained report in the run's files directory (report.html)"`
}
