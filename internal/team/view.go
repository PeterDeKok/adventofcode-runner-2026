package team

import (
	"errors"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// View is the Team view's data: whatever is known, with every gap explicit.
type View struct {
	Configured bool      `json:"configured"`            // [team] repo is set
	URL        string    `json:"url,omitempty"`         // the stats repo
	Sync       SyncState `json:"sync"`                  // last sync outcome
	HasData    bool      `json:"has_data"`              // a clone exists (possibly stale)
	Stale      bool      `json:"stale"`                 // the last attempt failed; data is from SyncedAt
	Name       string    `json:"name,omitempty"`        // team name
	Year       int       `json:"year"`                  //
	Days       int       `json:"days"`                  // puzzle days this year
	Unlocked   int       `json:"unlocked"`              // days unlocked by now
	Problems   []string  `json:"problems,omitempty"`    // files that could not be used
	NeedUpdate string    `json:"need_update,omitempty"` // team.toml's min_version, when newer than this tool
	TimeLimit  int64     `json:"time_limit_ns,omitempty"`
	Attested   bool      `json:"attested"`

	Board   *BoardInfo   `json:"board,omitempty"`  // nil: no snapshot for the year
	Members []MemberView `json:"members"`          // team.toml order
	Others  []OtherView  `json:"others,omitempty"` // on the leaderboard, not in team.toml
	Bench   *BenchInfo   `json:"bench,omitempty"`  // nil: no benchmark results for the year
}

// BoardInfo describes the leaderboard snapshot.
type BoardInfo struct {
	ID        string    `json:"id"`
	FetchedAt time.Time `json:"fetched_at"`
}

// BenchInfo describes the benchmark results shown.
type BenchInfo struct {
	Machine  string   `json:"machine"`
	Machines []string `json:"machines"` // all machines with results; never null (Machines returns [])
}

// MemberView is one member's row.
type MemberView struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	AocID  int    `json:"aoc_id,omitempty"`
	Repo   string `json:"repo,omitempty"`
	// Board: "on" (found on the leaderboard), "no_id" (team.toml has no
	// aoc_id), "absent" (id not on the leaderboard), "no_snapshot".
	Board      string      `json:"board"`
	Stars      int         `json:"stars"`
	LocalScore int         `json:"local_score"`
	DayStars   []int       `json:"day_stars,omitempty"` // index day-1: 0..2; absent when Board != "on"
	Bench      []BenchCell `json:"bench,omitempty"`     // days with results
}

// OtherView is a leaderboard member not in team.toml.
type OtherView struct {
	AocID    int    `json:"aoc_id"`
	Name     string `json:"name"`
	Stars    int    `json:"stars"`
	DayStars []int  `json:"day_stars"`
}

// BenchCell is one member's benchmark results for one day.
type BenchCell struct {
	Day       int         `json:"day"`
	Commit    string      `json:"commit"`
	Solution  string      `json:"solution,omitempty"` // the member's pinned solution (absent: main)
	At        time.Time   `json:"at"`
	Canonical bool        `json:"canonical"`       // the benchmark gate passed
	Bench     string      `json:"bench,omitempty"` // canonical, or why not
	Parts     []BenchPart `json:"parts"`
}

// BenchPart summarises a part across inputs.
type BenchPart struct {
	Part     int    `json:"part"`
	Inputs   int    `json:"inputs"`
	Correct  int    `json:"correct"`
	Verdict  string `json:"verdict"`             // correct only when every input was; else the worst
	MedianNS int64  `json:"median_ns,omitempty"` // median of the per-input medians of correct runs
	// Spread, derived from the raw samples (never stored), robust to a
	// single outlier: the measured runs without the single fastest and
	// slowest (with 10 runs: p10 and p90; with fewer than 5, all of them).
	MinNS int64 `json:"min_ns,omitempty"`
	MaxNS int64 `json:"max_ns,omitempty"`
	Runs  int   `json:"runs,omitempty"`
}

// Build assembles the view from the local clone, without contacting
// anything. days is the calendar's day count (team.toml may override it);
// current is this tool's version (for min_version).
func Build(r *Repo, year, days int, now time.Time, current string) View {
	v := View{Configured: r.URL != "", URL: r.URL, Year: year, Days: days, Members: []MemberView{}, Attested: true}
	if !v.Configured {
		return v
	}
	v.Sync = r.State()
	v.HasData = r.HasClone()
	v.Stale = v.HasData && v.Sync.State != StateOK
	if !v.HasData {
		return v
	}
	dir := r.Dir()
	f, err := ReadFile(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		v.Problems = append(v.Problems, "the stats repo has no team.toml yet")
	case err != nil:
		v.Problems = append(v.Problems, err.Error())
		if errors.Is(err, store.ErrNewerSchema) {
			v.NeedUpdate = "a newer aoc"
		}
		return v
	}
	v.Name, v.Attested, v.TimeLimit = f.Name, f.AttestedCount(), int64(f.Limit(year))
	if d := f.Days(year); d > 0 {
		v.Days = d
	}
	if f.MinVersion != "" {
		if need(f.MinVersion, current) {
			v.NeedUpdate = f.MinVersion
		}
	}
	for d := 1; d <= v.Days; d++ {
		if calendar.Unlocked(year, d, now) {
			v.Unlocked = d
		}
	}

	snap, haveSnap, err := ReadSnapshot(dir, year)
	if err != nil {
		v.Problems = append(v.Problems, err.Error())
		if errors.Is(err, store.ErrNewerSchema) && v.NeedUpdate == "" {
			v.NeedUpdate = "a newer aoc"
		}
	}
	byID := map[int]BoardMember{}
	if haveSnap {
		v.Board = &BoardInfo{ID: snap.Leaderboard, FetchedAt: snap.FetchedAt}
		for _, m := range snap.Members {
			byID[m.AocID] = m
		}
	}
	known := map[int]bool{}
	for _, m := range f.Members {
		mv := MemberView{Handle: m.Handle, Name: m.Display(), AocID: m.AocID, Repo: m.Repo}
		switch {
		case !haveSnap:
			mv.Board = "no_snapshot"
		case m.AocID == 0:
			mv.Board = "no_id"
		default:
			bm, ok := byID[m.AocID]
			if !ok {
				mv.Board = "absent"
				break
			}
			known[m.AocID] = true
			mv.Board, mv.Stars, mv.LocalScore = "on", bm.Stars, bm.LocalScore
			mv.DayStars = dayStars(bm, v.Days)
		}
		v.Members = append(v.Members, mv)
	}
	for _, m := range snap.Members {
		if !known[m.AocID] {
			name := m.Name
			if name == "" {
				name = "(anonymous user #" + strconv.Itoa(m.AocID) + ")"
			}
			v.Others = append(v.Others, OtherView{AocID: m.AocID, Name: name, Stars: m.Stars, DayStars: dayStars(m, v.Days)})
		}
	}
	sort.SliceStable(v.Others, func(i, j int) bool { return v.Others[i].Stars > v.Others[j].Stars })

	machines, err := Machines(dir)
	if err != nil {
		v.Problems = append(v.Problems, err.Error())
	}
	machine := f.BenchHost
	if machine == "" && len(machines) == 1 {
		machine = machines[0]
	}
	if machine == "" && len(machines) > 1 {
		v.Problems = append(v.Problems, "benchmark results from several machines; set bench_machine in team.toml to pick the one that counts")
	}
	if machine != "" {
		results, issues, err := ReadBench(dir, machine, year)
		if err != nil {
			v.Problems = append(v.Problems, err.Error())
		}
		v.Problems = append(v.Problems, issues...)
		if len(results) > 0 {
			v.Bench = &BenchInfo{Machine: machine, Machines: machines}
			for i := range v.Members {
				v.Members[i].Bench = benchCells(results[v.Members[i].Handle])
			}
		}
	}
	return v
}

func dayStars(m BoardMember, days int) []int {
	out := make([]int, days)
	for d := range out {
		out[d] = len(m.Days[strconv.Itoa(d+1)])
	}
	return out
}

// verdictRank orders verdicts from best to worst.
var verdictRank = map[string]int{"correct": 0, "unverified": 1, "wrong": 2, "timed_out": 3, "failed": 4}

func benchCells(days map[int]BenchDay) []BenchCell {
	var out []BenchCell
	for d, bd := range days {
		cell := BenchCell{Day: d, Commit: bd.Commit, Solution: bd.Solution, At: bd.At, Bench: bd.Bench, Canonical: bd.Bench == "" || bd.Bench == "canonical",
			Parts: []BenchPart{}} // never null: the dashboard maps over it (a file with no results)
		parts := map[int]*BenchPart{}
		medians := map[int][]int64{}
		walls := map[int][]int64{}
		for _, r := range bd.Results {
			p := parts[r.Part]
			if p == nil {
				p = &BenchPart{Part: r.Part, Verdict: "correct"}
				parts[r.Part] = p
			}
			p.Inputs++
			if r.Verdict == "correct" {
				p.Correct++
				if m := r.Median(); m > 0 {
					medians[r.Part] = append(medians[r.Part], m)
				}
				walls[r.Part] = append(walls[r.Part], r.WallNS...)
			}
			rank, ok := verdictRank[r.Verdict]
			if !ok {
				rank = verdictRank["failed"]
			}
			if rank > verdictRank[p.Verdict] {
				p.Verdict = r.Verdict
				if !ok {
					p.Verdict = "failed"
				}
			}
		}
		for _, p := range parts {
			p.MedianNS = BenchResult{WallNS: medians[p.Part]}.Median()
			p.MinNS, p.MaxNS, p.Runs = TrimmedRange(walls[p.Part])
			cell.Parts = append(cell.Parts, *p)
		}
		sort.Slice(cell.Parts, func(i, j int) bool { return cell.Parts[i].Part < cell.Parts[j].Part })
		out = append(out, cell)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// need reports whether min is a newer version than current (dev builds and
// unparsable versions never need an update).
func need(min, current string) bool {
	want, err := update.ParseSemver(min)
	if err != nil {
		return false
	}
	have, err := update.ParseSemver(current)
	if err != nil {
		return false
	}
	return have.Less(want)
}

// TrimmedRange returns the range of samples without the single fastest and
// slowest one (all of them when there are fewer than 5), and the count.
func TrimmedRange(ws []int64) (lo, hi int64, n int) {
	if len(ws) == 0 {
		return 0, 0, 0
	}
	s := append([]int64(nil), ws...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s) >= 5 {
		return s[1], s[len(s)-2], len(s)
	}
	return s[0], s[len(s)-1], len(s)
}
