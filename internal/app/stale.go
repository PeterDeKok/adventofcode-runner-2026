package app

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
)

// Stale is a stale re-bench as the CLI, the dashboard's confirm and the
// commit dialog show it: the report, the word for the shared-code change
// ("lib" when only files under lib/ changed, else "shared code"), and
// what it would cost; the same for -all ([a]: the left-out parts that are
// solved, benchmarked anyway).
type Stale struct {
	stale.Report
	Year     int    `json:"year"`
	Parts    int    `json:"parts"`
	Word     string `json:"word"`
	Summary  string `json:"summary"`  // "4 parts over 3 days, 9 measurements"
	Estimate int64  `json:"estimate"` // seconds, roughly
	// AllParts, AllSummary and AllEstimate are the -all job's.
	AllParts    int    `json:"all_parts"`
	AllSummary  string `json:"all_summary"`
	AllEstimate int64  `json:"all_estimate"`
	Older       bool   `json:"older,omitempty"`
	Commit      bool   `json:"commit,omitempty"`
	// All: the job is the -all one (StaleJob).
	All bool `json:"all,omitempty"`
}

// Confirm is the question a stale re-bench asks once: "Re-bench 4 parts
// over 3 days, 9 measurements, ~3 min?"; with All, "Benchmark 6 parts over
// 4 days (2 stale, 4 benched anyway), 14 measurements, ~4 min?".
func (s Stale) Confirm() string {
	if s.All {
		return fmt.Sprintf("Benchmark %s, %s?", s.AllSummary, EstimateText(s.AllEstimate))
	}
	return fmt.Sprintf("Re-bench %s, %s?", s.Summary, EstimateText(s.Estimate))
}

// Count is the number of parts the job measures (All or not).
func (s Stale) Count() int {
	if s.All {
		return s.AllParts
	}
	return s.Parts
}

// What is the job in one line (All or not).
func (s Stale) What() string {
	if s.All {
		return s.AllSummary
	}
	return s.Summary
}

// EstimateText is an estimate in words: "~40 s", "~3 min".
func EstimateText(secs int64) string {
	if secs < 90 {
		return fmt.Sprintf("~%d s", max(secs, 1))
	}
	return fmt.Sprintf("~%d min", int64(math.Round(float64(secs)/60)))
}

// StaleBench is the year's stale re-bench (package stale): every day with
// a benchmark of your own code or code of its own in the repo, against the
// code in the year's repo now.
func (a *App) StaleBench(year int, o stale.Options) (Stale, error) {
	out := Stale{Year: year, Word: "shared code", Older: o.Older, Commit: o.Commit, All: o.All}
	c, err := contract.Find(a.Config.RepoFor(year, "", a.home))
	if err != nil {
		return out, fmt.Errorf("no solutions repo for %d: %w", year, err)
	}
	files, err := repofiles.List(c.Dir)
	if err != nil {
		return out, err
	}
	var days []stale.Day
	for d := 1; d <= a.Calendar.DaysIn(year); d++ {
		benches, _ := bench.ReadLocal(a.DataDir(), year, d)
		own := repofiles.OwnScope(c, d, files)
		if len(benches) == 0 && len(own) == 0 {
			continue // no code and no benchmark: nothing to tell
		}
		ins, _ := a.Inputs.List(year, d)
		known := map[string]bool{}
		errs := map[string]error{}
		day := stale.Day{Day: d, Benches: benches, Inputs: ins,
			Code: repofiles.Hash(c.Dir, repofiles.DayScope(c, d, files)),
			Own:  repofiles.Hash(c.Dir, own),
			OwnChangedSince: func(commit string) (bool, error) {
				if _, ok := known[commit]; !ok {
					known[commit], errs[commit] = repofiles.OwnChangedSince(c, d, commit)
				}
				return known[commit], errs[commit]
			}}
		if o.Commit {
			changed, err := repofiles.OwnChangedSince(c, d, "HEAD")
			day.Uncommitted = changed || err != nil
		}
		days = append(days, day)
	}
	out.Report = stale.Plan(days, o)
	out.Word = sharedWord(c, out.Report)
	out.Report.Words(out.Word)
	out.Parts, out.Summary = out.Report.Parts(), out.Report.Summary()
	out.Estimate = int64(a.BenchEstimate(out.Measurements) / time.Second)
	out.AllParts, out.AllSummary = out.Report.AllParts(), out.Report.SummaryAll()
	out.AllEstimate = int64(a.BenchEstimate(out.Measurements+out.AnywayMeasurements) / time.Second)
	return out, nil
}

// sharedWord names the shared-code change of the report's A units: "lib"
// when every file changed since their benchmarks (and since HEAD) outside
// the days' directories is under lib/, else "shared code" (config files
// such as aoc.toml and go.mod count as shared code).
func sharedWord(c *contract.Contract, r stale.Report) string {
	revs := map[string]bool{"HEAD": true}
	for _, u := range r.Units {
		for _, why := range u.Reasons {
			if why != stale.Shared {
				continue
			}
			if u.Since == "" {
				return "shared code" // measured from uncommitted code: what changed since is not known
			}
			revs[u.Since] = true
		}
	}
	var dirs []string
	for d := 1; d <= repofiles.MaxDays; d++ {
		dirs = append(dirs, repofiles.DayDirs(c, d)...)
	}
	lib := false
	for rev := range revs {
		fs, err := repofiles.ChangedSince(c.Dir, rev)
		if err != nil {
			return "shared code"
		}
		for _, f := range fs {
			if repofiles.Doc(f) || underAny(f, dirs) {
				continue
			}
			if !strings.HasPrefix(f, "lib/") {
				return "shared code"
			}
			lib = true
		}
	}
	if lib {
		return "lib"
	}
	return "shared code"
}

func underAny(f string, dirs []string) bool {
	for _, d := range dirs {
		if d != "" && d != "." && strings.HasPrefix(f, d+"/") {
			return true
		}
	}
	return false
}

// benchEntryCost is the time one benchmark entry takes when no finished
// job says better: a single-entry job is about 15 s, boot-bound (protocol
// 2), most of it the measured runs' fresh VMs.
const benchEntryCost = 13 * time.Second

// BenchEstimate is roughly how long n entries of your own code take to
// benchmark: per entry, the average of the latest finished jobs that
// measured something (their whole time over their entries), else
// benchEntryCost.
func (a *App) BenchEstimate(n int) time.Duration {
	done, _ := a.BenchQueue().List(bench.Done)
	var took time.Duration
	ran := 0
	for i := len(done) - 1; i >= 0 && ran < 50; i-- {
		j := done[i]
		if j.Mine == nil || j.Error != "" || j.Summary == nil || j.Summary.Ran == 0 || j.Started.IsZero() || !j.Finished.After(j.Started) {
			continue
		}
		took += j.Finished.Sub(j.Started)
		ran += j.Summary.Ran
	}
	per := benchEntryCost
	if ran > 0 {
		per = took / time.Duration(ran)
	}
	return per * time.Duration(n)
}

// StaleJob is the benchmark job that re-measures s (its days, Only and
// Redo) in the year's repo; with s.All, the left-out parts benchmarked
// anyway too.
func (a *App) StaleJob(s Stale) (bench.Job, error) {
	dir, err := filepath.Abs(a.Config.RepoFor(s.Year, "", a.home))
	if err != nil {
		return bench.Job{}, err
	}
	days, only, redo := s.Report.Job(s.All)
	return bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerManual, Year: s.Year, Days: days,
		Mine: &bench.Mine{Repo: dir, Only: only, Redo: redo}}, nil
}
