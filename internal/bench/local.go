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
	VMProfile       string    `json:"vm_profile" doc:"VM CPUs and memory"`
	Machine         string    `json:"machine" doc:"machine fingerprint"`
	Bench           string    `json:"bench" doc:"canonical (benchmark gate passed) or non-canonical: <failed checks>"`
	Verdict         string    `json:"verdict" doc:"correct | wrong | unverified | timed_out | failed"`
	Reason          string    `json:"reason,omitempty" doc:"why it is not correct"`
	WallNS          []int64   `json:"wall_ns,omitempty" doc:"measured wall times, one per measured run (warmups excluded)"`
	PeakRSS         int64     `json:"peak_rss,omitempty" doc:"highest peak memory over the measured runs, bytes"`
	Measurement     int       `json:"measurement" doc:"measurement method version"`
	Warmups         int       `json:"warmups" doc:"warmup runs before the measured ones"`
	Key             string    `json:"key" doc:"cache key: code, executor, input, part, profile, measurement, solution"`
	Team            string    `json:"team,omitempty" doc:"stats repo commit, when the result also went to the team"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "bench-local",
		Path:     "bench/mine/<year>/d<DD>.jsonl",
		Encoding: "JSON Lines, append-only",
		Schema:   LocalSchema,
		Doc:      "Benchmarks of your own code (aoc bench DAY): one record per part, input and solution each time it is measured, so the log is the history. Only these stay on this machine; results from a clean, pushed commit can also go to the team's stats repo.",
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
	Solution  string    `json:"solution"` // "main" for main
	Part      int       `json:"part"`
	Code      string    `json:"code"` // short commit, "+edits <tree>" when dirty
	Commit    string    `json:"commit,omitempty"`
	Dirty     bool      `json:"dirty,omitempty"`
	MedianNS  int64     `json:"median_ns,omitempty"`
	LoNS      int64     `json:"lo_ns,omitempty"`
	HiNS      int64     `json:"hi_ns,omitempty"`
	Runs      int       `json:"runs"`
	Verdict   string    `json:"verdict"`
	Reason    string    `json:"reason,omitempty"`
	Canonical bool      `json:"canonical"`
	Team      bool      `json:"team,omitempty"` // also in the team's stats
	Personal  bool      `json:"personal"`       // measured on your own input
	At        time.Time `json:"at"`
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
			v.MedianNS = team.Median(r.WallNS)
			v.LoNS, v.HiNS, v.Runs = team.TrimmedRange(r.WallNS)
			v.Verdict, v.Reason, v.Canonical, v.Team, v.Personal, v.At = r.Verdict, r.Reason, r.Bench == "canonical", r.Team != "", r.Personal, r.At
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
