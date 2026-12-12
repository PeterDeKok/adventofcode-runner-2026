package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// BenchSchema is the current benchmark result schema.
const BenchSchema = 1

// BenchDay is bench/<machine>/<year>/<handle>/dDD.json: one member's
// benchmark results for one day on one machine. Milestone 7 writes these;
// this milestone only reads them.
type BenchDay struct {
	Schema   int           `json:"schema" doc:"format version"`
	Machine  string        `json:"machine" doc:"benchmark machine fingerprint"`
	Year     int           `json:"year" doc:"event year"`
	Day      int           `json:"day" doc:"puzzle day"`
	Member   string        `json:"member" doc:"member handle (team.toml)"`
	Commit   string        `json:"commit" doc:"commit SHA of the member's code that was run"`
	Solution string        `json:"solution,omitempty" doc:"the member's solution that was run: the day's bench pin (absent: main)"`
	Executor string        `json:"executor,omitempty" doc:"VM executor"`
	At       time.Time     `json:"at" doc:"when the results were recorded"`
	Bench    string        `json:"bench,omitempty" doc:"canonical (benchmark gate passed) or non-canonical: <failed checks>"`
	Results  []BenchResult `json:"results" doc:"one entry per part and input"`
}

// BenchResult is one part on one input.
type BenchResult struct {
	Part    int     `json:"part" doc:"1 or 2"`
	Input   string  `json:"input" doc:"sha256 of the input (never the input itself)"`
	Verdict string  `json:"verdict" doc:"correct | wrong | unverified | timed_out | failed"`
	Reason  string  `json:"reason,omitempty" doc:"why it is not correct, from a fixed vocabulary (never solution output or answers)"`
	WallNS  []int64 `json:"wall_ns,omitempty" doc:"raw wall-time samples of the measured runs, nanoseconds (process start to exit, measured in the VM)"`
	PeakRSS int64   `json:"peak_rss,omitempty" doc:"peak memory over the measured runs, bytes"`
	// SolveNS and Timing: the member's code is timed by aoc's harness too
	// (their aoc.toml timing = "harness"). The team view ranks by WallNS
	// all the same, so members are compared on one measure.
	SolveNS []int64 `json:"solve_ns,omitempty" doc:"the timing harness's solve times of the measured runs (absent: process timing); the team's comparisons use wall_ns"`
	Timing  string  `json:"timing,omitempty" doc:"harness when solve_ns is present"`

	Key             string `json:"key,omitempty" doc:"cache key: commit, executor version, input, part, VM profile, measurement version, benchmark protocol (and the solution, unless main); a job skips entries whose key has a result"`
	ExecutorVersion string `json:"executor_version,omitempty" doc:"VM kernel and image identity"`
	Recipe          string `json:"recipe,omitempty" doc:"hash of the executor recipe the image was built from: the same on every machine, unlike the image"`
	VMProfile       string `json:"vm_profile,omitempty" doc:"VM size, e.g. cpus=2,mem=2048"`
	Measurement     int    `json:"measurement,omitempty" doc:"measurement version: 1 process timing, 2 the timing harness (solve_ns)"`
	Warmups         int    `json:"warmups,omitempty" doc:"discarded warmup calls before each measured one"`
	Protocol        int    `json:"protocol,omitempty" doc:"benchmark protocol: 2, each measured run's warmups run in its own fresh VM just before it; absent (1): every warmup round booted its own VM, so warmups warmed nothing in the measuring VM"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "bench-result",
		Path:     "<stats repo>/bench/<machine>/<year>/<member>/d<DD>.json",
		Encoding: "JSON",
		Schema:   BenchSchema,
		Doc:      "Benchmark results for one member and day on one machine, written by benchmark jobs (milestone 7). Inputs are referenced by hash only.",
		Example:  BenchDay{Results: []BenchResult{{}}},
	})
}

// Median of the wall-time samples (0 when there are none).
func (r BenchResult) Median() int64 { return Median(r.WallNS) }

// Median of wall-time samples (0 when there are none).
func Median(ws []int64) int64 {
	if len(ws) == 0 {
		return 0
	}
	s := append([]int64(nil), ws...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// Machines lists the fingerprints with results for any year. The list is
// never nil, so BenchInfo.Machines serialises as [] rather than null.
func Machines(dir string) ([]string, error) {
	out := []string{}
	es, err := os.ReadDir(filepath.Join(dir, "bench"))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for _, e := range es {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// ReadBench reads every result for machine and year, keyed by member handle
// then day. Files it cannot use (torn, newer, misplaced) are reported as
// issues and skipped.
func ReadBench(dir, machine string, year int) (map[string]map[int]BenchDay, []string, error) {
	root := filepath.Join(dir, "bench", machine, strconv.Itoa(year))
	members, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	out := map[string]map[int]BenchDay{}
	var issues []string
	for _, m := range members {
		if !m.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, m.Name()))
		if err != nil {
			return nil, nil, err
		}
		for _, f := range files {
			var day int
			if _, err := fmt.Sscanf(f.Name(), "d%02d.json", &day); err != nil || fmt.Sprintf("d%02d.json", day) != f.Name() {
				continue
			}
			rel := filepath.ToSlash(filepath.Join("bench", machine, strconv.Itoa(year), m.Name(), f.Name()))
			b, err := os.ReadFile(filepath.Join(root, m.Name(), f.Name()))
			if err != nil {
				return nil, nil, err
			}
			var bd BenchDay
			if err := json.Unmarshal(b, &bd); err != nil {
				issues = append(issues, rel+": "+err.Error())
				continue
			}
			if err := store.CheckSchema(rel, bd.Schema, BenchSchema); err != nil {
				issues = append(issues, err.Error())
				continue
			}
			if bd.Member != m.Name() || bd.Day != day || bd.Year != year {
				issues = append(issues, rel+": member, year or day does not match its path")
				continue
			}
			if out[m.Name()] == nil {
				out[m.Name()] = map[int]BenchDay{}
			}
			out[m.Name()][day] = bd
		}
	}
	return out, issues, nil
}
