package bench

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// LocalSchema is the current local-results schema.
const LocalSchema = 1

// LocalResult is one benchmark of the person's own code: one part, one
// input, one solution, measured by the benchmark protocol. Every benchmark
// appends one, so the log is the history of how the code performed.
type LocalResult struct {
	Schema          int       `json:"schema" doc:"format version"`
	At              time.Time `json:"at" doc:"when it was measured"`
	Job             string    `json:"job" doc:"benchmark job id"`
	Year            int       `json:"year" doc:"event year"`
	Day             int       `json:"day" doc:"puzzle day"`
	Part            int       `json:"part" doc:"1 or 2"`
	Solution        string    `json:"solution,omitempty" doc:"solution name (absent: main)"`
	Input           string    `json:"input" doc:"input id (sha256 of the input)"`
	Personal        bool      `json:"personal,omitempty" doc:"the input is the person's own"`
	Commit          string    `json:"commit,omitempty" doc:"HEAD of the repo when measured (absent: not a git repo)"`
	Dirty           bool      `json:"dirty,omitempty" doc:"the working tree had changes against HEAD"`
	Tree            string    `json:"tree" doc:"hash of the files that were measured (what the VM got)"`
	Executor        string    `json:"executor" doc:"VM executor"`
	ExecutorVersion string    `json:"executor_version" doc:"kernel and image of the executor"`
	Recipe          string    `json:"recipe,omitempty" doc:"hash of the executor recipe the image was built from (absent: an image without one)"`
	VMProfile       string    `json:"vm_profile" doc:"VM CPUs and memory"`
	Machine         string    `json:"machine" doc:"machine fingerprint"`
	Bench           string    `json:"bench" doc:"canonical (benchmark gate passed) or non-canonical: <failed checks>"`
	Verdict         string    `json:"verdict" doc:"correct | wrong | unverified | timed_out | failed"`
	Reason          string    `json:"reason,omitempty" doc:"why it is not correct"`
	WallNS          []int64   `json:"wall_ns,omitempty" doc:"measured wall times, one per measured run (warmups excluded)"`
	SolveNS         []int64   `json:"solve_ns,omitempty" doc:"the timing harness's solve times, one per measured run (timing = \"harness\" in aoc.toml; absent: process timing). When present they are the benchmark's runtime"`
	Timing          string    `json:"timing,omitempty" doc:"harness: solve_ns is the runtime; process: the harness was asked for but not used (timing_note says why); absent: process timing"`
	TimingNote      string    `json:"timing_note,omitempty" doc:"why a benchmark the contract wanted harness-timed is timed as a process"`
	PeakRSS         int64     `json:"peak_rss,omitempty" doc:"highest peak memory over the measured runs, bytes"`
	Measurement     int       `json:"measurement" doc:"measurement method version: 1 process timing, 2 the timing harness"`
	Warmups         int       `json:"warmups" doc:"warmup calls before each measured one"`
	Protocol        int       `json:"protocol,omitempty" doc:"benchmark protocol: 2, each measured run's warmups run in its own fresh VM just before it; absent (1): every warmup booted its own VM (an older method: measured again when benchmarked next)"`
	Key             string    `json:"key" doc:"cache key: code, executor, input, part, profile, measurement, protocol, solution"`
	Team            string    `json:"team,omitempty" doc:"stats repo commit, when the result also went to the team"`
	// Code and Answers feed the determinism check: Code ties a benchmark
	// to the runs of the same code, Answers shows whether its runs agreed.
	Code string `json:"code,omitempty" doc:"hash of the day's code that was measured, as runs record it (absent: older results)"`
	// OwnCode is Code without the shared files: the day's own directories
	// only (repofiles.OwnScope). Equal own code with a different Code
	// means only shared code changed since (a stale benchmark, aoc bench
	// -stale).
	OwnCode string   `json:"own_code,omitempty" doc:"hash of the day's own directories that were measured (Markdown excluded): Code without the shared files (absent: older results)"`
	Answers []string `json:"answers,omitempty" doc:"what each run printed, in order: the qualifying run, then each measured run's warmups and the measured run itself (failed and timed-out runs add nothing; absent: older results). More than one distinct answer: nondeterministic, and its times are unreliable"`
}

// OlderMethod reports whether the benchmark was measured by an older
// protocol than the current one (Protocol): its numbers stand, but are
// not comparable with current ones until it is measured again.
func (r LocalResult) OlderMethod() bool { return r.Protocol < Protocol }

// Headline is the benchmark's runtimes as shown: the solve times when the
// timing harness measured them, else the process wall times; timing says
// which (runs.TimingHarness, runs.TimingProcess).
func (r LocalResult) Headline() (ns []int64, timing string) {
	if r.Timing == runs.TimingHarness && len(r.SolveNS) > 0 {
		return r.SolveNS, runs.TimingHarness
	}
	return r.WallNS, runs.TimingProcess
}

// Nondeterministic reports whether the benchmark's runs printed more than
// one distinct answer: the code did different work between runs, so its
// times do not measure one thing.
func (r LocalResult) Nondeterministic() bool {
	for _, a := range r.Answers {
		if a != r.Answers[0] {
			return true
		}
	}
	return false
}

// answerCounts is each distinct answer with how many runs printed it, in
// the order they were first printed.
func (r LocalResult) answerCounts() ([]string, map[string]int) {
	var order []string
	n := map[string]int{}
	for _, a := range r.Answers {
		if n[a] == 0 {
			order = append(order, a)
		}
		n[a]++
	}
	return order, n
}

// Differs is a nondeterministic benchmark's answers in a few words, "7291
// ×8 · 7290 ×5" ("" when its runs agreed).
func (r LocalResult) Differs() string {
	if !r.Nondeterministic() {
		return ""
	}
	order, n := r.answerCounts()
	parts := make([]string, len(order))
	for i, a := range order {
		parts[i] = fmt.Sprintf("%s ×%d", a, n[a])
	}
	return strings.Join(parts, " · ")
}

// Sightings are the benchmarks' answers for the determinism check: one
// per distinct answer of each result with a code hash (older results have
// none and are never compared), counted by the runs that printed it.
func Sightings(rs []LocalResult) []runs.Sighting {
	var out []runs.Sighting
	for _, r := range rs {
		if r.Code == "" {
			continue
		}
		order, n := r.answerCounts()
		for _, a := range order {
			out = append(out, runs.Sighting{Code: r.Code, Input: r.Input, Personal: r.Personal, Part: r.Part, Solution: r.Solution,
				Answer: a, At: r.At, Count: n[a], Variant: contract.ModeSpeed})
		}
	}
	return out
}

func init() {
	formats.Register(formats.Format{
		Name:     "bench-local",
		Path:     "bench/mine/<year>/d<DD>.jsonl",
		Encoding: "JSON Lines, append-only",
		Schema:   LocalSchema,
		Doc:      "Benchmarks of your own code (aoc bench DAY): one record per part, input and solution each time it is measured, so the log is the history. Only these stay on this machine; results from a clean, pushed commit can also go to the team's stats repo (without code and answers). Contains answers: keep it local.",
		Example:  LocalResult{},
	})
}

func localPath(root string, year, day int) string {
	return filepath.Join(root, "bench", "mine", strconv.Itoa(year), fmt.Sprintf("d%02d.jsonl", day))
}

// ReadLocal returns a day's local results, oldest first.
func ReadLocal(root string, year, day int) ([]LocalResult, error) {
	rs, _, err := store.ReadJSONL[LocalResult](localPath(root, year, day), LocalSchema)
	return rs, err
}

func appendLocal(root string, r LocalResult) error {
	r.Schema = LocalSchema
	return store.AppendJSON(localPath(root, r.Year, r.Day), r)
}

// Version is one measured version of the code for a solution and part, as
// shown in the history: the result on your own input when there is one
// (else the latest), with its median and trimmed range.
type Version struct {
	Solution string `json:"solution"` // "main" for main
	Part     int    `json:"part"`
	Code     string `json:"code"`                // short commit, "+edits <tree>" when dirty
	CodeHash string `json:"code_hash,omitempty"` // the day's code measured (LocalResult.Code): current when it is DayView.code_hash, however git stood (absent: older results)
	Commit   string `json:"commit,omitempty"`
	Dirty    bool   `json:"dirty,omitempty"`
	// MedianNS, LoNS and HiNS are of the headline times: the solve times
	// when Timing is harness, else the process wall times.
	MedianNS int64 `json:"median_ns,omitempty"`
	LoNS     int64 `json:"lo_ns,omitempty"`
	HiNS     int64 `json:"hi_ns,omitempty"`
	// Timing: harness, the solve call alone; process, the contract asked
	// for the harness but this was timed as a process (TimingNote says
	// why); absent: the process, as the contract asks.
	Timing     string `json:"timing,omitempty"`
	TimingNote string `json:"timing_note,omitempty"`
	// WallMedianNS is the process wall time's median when the headline is
	// the solve time (for comparison).
	WallMedianNS int64     `json:"wall_median_ns,omitempty"`
	Runs         int       `json:"runs"`
	Verdict      string    `json:"verdict"`
	Reason       string    `json:"reason,omitempty"`
	Canonical    bool      `json:"canonical"`
	Team         bool      `json:"team,omitempty"` // also in the team's stats
	Personal     bool      `json:"personal"`       // measured on your own input
	At           time.Time `json:"at"`
	// Nondeterministic: its runs printed different answers, so the times
	// are unreliable (the code did different work between runs); Differs
	// says which, "7291 ×8 · 7290 ×5".
	Nondeterministic bool   `json:"nondeterministic,omitempty"`
	Differs          string `json:"differs,omitempty"`
	// OlderMethod: measured by an older benchmark protocol (each warmup
	// in its own VM), so not comparable with current benchmarks; the next
	// benchmark of this code measures it again.
	OlderMethod bool `json:"older_method,omitempty"`
}

// History groups local results by solution and part (main first), newest
// version first, at most n versions each.
func History(rs []LocalResult, n int) []Version {
	type group struct {
		sol  string
		part int
	}
	type acc struct {
		v    Version
		best *LocalResult
	}
	byGroup := map[group][]*acc{}
	var groups []group
	for i := len(rs) - 1; i >= 0; i-- {
		r := &rs[i]
		sol := r.Solution
		if sol == "" {
			sol = contract.Main
		}
		g := group{sol, r.Part}
		if byGroup[g] == nil {
			groups = append(groups, g)
		}
		code := shortSHA(r.Commit)
		if r.Dirty || r.Commit == "" {
			code = strings.TrimSpace(code + " +edits " + r.Tree[:min(8, len(r.Tree))])
		}
		var a *acc
		for _, x := range byGroup[g] {
			if x.v.Code == code {
				a = x
			}
		}
		if a == nil {
			if len(byGroup[g]) >= n {
				continue
			}
			a = &acc{v: Version{Solution: sol, Part: r.Part, Code: code, Commit: r.Commit, Dirty: r.Dirty}}
			byGroup[g] = append(byGroup[g], a)
		}
		if a.best == nil || (r.Personal && !a.best.Personal) {
			a.best = r
		}
		if a.v.CodeHash == "" {
			a.v.CodeHash = r.Code
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		mi, mj := groups[i].sol == contract.Main, groups[j].sol == contract.Main
		if mi != mj {
			return mi
		}
		if groups[i].sol != groups[j].sol {
			return groups[i].sol < groups[j].sol
		}
		return groups[i].part < groups[j].part
	})
	out := []Version{} // never null in JSON: the dashboard maps over it
	for _, g := range groups {
		for _, a := range byGroup[g] {
			r, v := a.best, a.v
			ns, timing := r.Headline()
			v.MedianNS = team.Median(ns)
			v.LoNS, v.HiNS, v.Runs = team.TrimmedRange(ns)
			if timing == runs.TimingHarness {
				v.Timing, v.WallMedianNS = timing, team.Median(r.WallNS)
			} else if r.Timing == runs.TimingProcess {
				v.Timing, v.TimingNote = runs.TimingProcess, r.TimingNote
			}
			v.Verdict, v.Reason, v.Canonical, v.Team, v.Personal, v.At = r.Verdict, r.Reason, r.Bench == "canonical", r.Team != "", r.Personal, r.At
			v.Nondeterministic, v.Differs = r.Nondeterministic(), r.Differs()
			v.OlderMethod = r.OlderMethod()
			out = append(out, v)
		}
	}
	return out
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
