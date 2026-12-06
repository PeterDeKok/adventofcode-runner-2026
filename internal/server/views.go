package server

import (
	"errors"
	"fmt"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/readiness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// The API types are hand-written on both sides (web/src/api.ts mirrors them).

type stateView struct {
	Year       int         `json:"year"`
	Now        time.Time   `json:"now"`
	Mode       string      `json:"mode"` // live | test
	AutoFetch  bool        `json:"auto_fetch"`
	Gateway    string      `json:"gateway"` // idle | busy | not configured: …
	NextUnlock *unlockRef  `json:"next_unlock,omitempty"`
	Stars      int         `json:"stars"`
	Days       []dayTile   `json:"days"`
	Ready      readyView   `json:"ready"`
	Running    *runningCmd `json:"running,omitempty"` // command in progress
	// EarlyCode is an announced creation of a day's code (code before
	// unlock), for the banner that offers to skip it.
	EarlyCode *earlyPending `json:"early_code,omitempty"`
	// Years are every event so far, oldest first (left to right, like ] moving on); Default is the one the
	// dashboard opens with (profile year, else the current/upcoming event).
	Years   []yearRef `json:"years"`
	Default int       `json:"default_year"`
	// Upcoming is the pre-unlock check of the current event's next day,
	// whatever year is shown (nil: no window open; internal/readiness).
	Upcoming *readiness.Upcoming `json:"upcoming,omitempty"`
}

type yearRef struct {
	Year  int  `json:"year"`
	Days  int  `json:"days"`
	Stars int  `json:"stars"`
	Data  bool `json:"data"` // anything stored locally: inputs, runs, submissions
}

type unlockRef struct {
	Day int       `json:"day"`
	At  time.Time `json:"at"`
}

type dayTile struct {
	Day        int       `json:"day"`
	Unlock     time.Time `json:"unlock"`
	Locked     bool      `json:"locked"`
	Stars      int       `json:"stars"`
	StoryParts int       `json:"story_parts"`
	Input      bool      `json:"input"`
	// Times are the solved parts' times (solvedTime), timed ones only, so
	// the blocks add up to the header's total.
	Times []partTime `json:"times,omitempty"`
	// Fetch is an on-demand fetch of this day: queued, fetching or failed.
	Fetch *fetchState `json:"fetch,omitempty"`
}

type readyView struct {
	Cookie    string          `json:"cookie"` // stored | rejected | missing | off | test | error
	Store     string          `json:"store"`  // agent | file | none
	CookieWhy string          `json:"cookie_why,omitempty"`
	Contact   bool            `json:"contact"`
	Contract  string          `json:"contract"` // aoc.toml | Makefile | missing
	Repo      string          `json:"repo"`
	Executors map[string]bool `json:"executors"` // host toolchains (native runs)
	Runs      string          `json:"runs"`      // native | dev VM: warm | dev VM: boots on first run | dev VM unavailable: why
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	a := s.App
	year := s.year(r)
	now := a.Clock.Now()
	v := stateView{Year: year, Now: now.UTC(), Mode: "live", AutoFetch: s.AutoFetch, Gateway: "idle"}
	if a.BaseURL != "" {
		v.Mode = "test"
	}
	if gw, err := a.Gateway(); err != nil {
		v.Gateway = "not configured: " + err.Error()
	} else if gw.Busy() {
		v.Gateway = "busy"
	}
	if d, at, ok := a.Calendar.NextUnlock(year, now); ok {
		v.NextUnlock = &unlockRef{Day: d, At: at}
	}
	subs, _, _ := a.Submissions.Read(year)
	cache := a.Cache()
	for d := 1; d <= a.Calendar.DaysIn(year); d++ {
		t := dayTile{Day: d, Unlock: calendar.Unlock(year, d), Locked: !calendar.Unlocked(year, d, now)}
		recs, _, _ := a.Runs.Read(year, d)
		var local []bench.Version
		for p := 1; p <= 2; p++ {
			_, solved := a.Inputs.Solved(year, d, p)
			if _, ok := submissions.AcceptedAt(subs, d, p); !ok && !solved {
				continue
			}
			t.Stars++
			if local == nil {
				local = localBench(a.DataDir(), year, d)
			}
			if pt := solvedTime(local, recs, a.Inputs, year, d, p); pt.NS > 0 {
				t.Times = append(t.Times, pt)
			}
		}
		v.Stars += t.Stars
		if page, ok, _ := cache.Cached("puzzle", year, d); ok {
			t.StoryParts = puzzle.Parse(page.BodyBytes).Parts()
		}
		_, t.Input, _ = a.Inputs.Personal(year, d)
		t.Fetch = s.fetchStatus(year, d)
		v.Days = append(v.Days, t)
	}
	v.Ready = s.ready()
	v.Upcoming = s.upcoming(v.Ready)
	v.Running = s.Running()
	v.EarlyCode = s.earlyPending()
	v.Default = s.Year
	v.Years = s.years(year, v.Stars)
	writeJSON(w, v)
}

func (s *Server) ready() readyView {
	a := s.App
	rv := readyView{Contact: a.Config.Profile.Contact != "", Executors: map[string]bool{}}
	// Has never asks the SSH agent: this runs on every dashboard refresh.
	rv.Store = a.Config.SecretStore()
	kstate, kwhy, _, _ := s.keeper.snapshot()
	switch has, err := secrets.Has(a.Secrets, secrets.SessionCookie); {
	case a.BaseURL != "":
		rv.Cookie = "test"
	case kstate == CookieLocked:
		rv.Cookie, rv.CookieWhy = "locked", kwhy
	case rv.Store == secrets.KindNone:
		rv.Cookie = "off"
	case err != nil:
		rv.Cookie = "error"
	case !has:
		rv.Cookie = "missing"
	default:
		rv.Cookie = "stored"
	}
	if _, ok, _ := a.Cache().AuthRejection(); ok {
		rv.Cookie = "rejected" // auto-fetch is paused until `aoc cookie set`
	}
	home, _ := os.UserHomeDir()
	rv.Repo = a.Config.RepoDir("", home)
	if c, err := contract.Find(rv.Repo); err == nil {
		rv.Contract, rv.Repo = string(c.Form), c.Dir
	} else {
		rv.Contract = "missing"
	}
	for _, e := range executor.Known {
		_, err := exec.LookPath(e)
		rv.Executors[e] = err == nil
	}
	switch {
	case a.RunMode() == app.RunNative:
		rv.Runs = "native"
	case vm.Platform() != nil:
		rv.Runs = "dev VM unavailable: needs Linux x86-64 (set run_mode = native)"
	case s.imagesNote() != "":
		rv.Runs = "dev VM: " + s.imagesNote()
	case len(a.Dev().Running()) > 0:
		rv.Runs = "dev VM: warm"
	default:
		if _, err := vm.LoadAssets(a.VMAssets()); err != nil {
			rv.Runs = "dev VM unavailable: no VM assets (aoc vm build)"
		} else {
			rv.Runs = "dev VM: boots on first run"
		}
	}
	return rv
}

// bestTime is the fastest correct personal run of a part in
// speed: a debug or draw run's time includes its logging and drawing, so it
// says nothing about the solution. Runs from before modes count as speed.
// A run's time is its headline (runs.Metrics.Headline): the solve time
// where the timing harness measured one, which beats any process time;
// timing says which it is.
func bestTime(recs []runs.Record, st inputs.Store, year, day, part int) (best *int64, timing string) {
	answers := map[string]inputs.Answers{}
	for _, r := range recs {
		ns, how, ok := r.Metrics.Headline()
		if !r.Personal || r.Part != part || !ok || contract.RunMode(r.Variant) != contract.ModeSpeed {
			continue
		}
		a, ok := answers[r.Input]
		if !ok {
			if e, err := st.Find(year, day, r.Input); err == nil {
				a = e.Answers
			}
			answers[r.Input] = a
		}
		if runs.Rejudge(r, a).Verdict != runs.Correct {
			continue
		}
		var bestNS int64
		if best != nil {
			bestNS = *best
		}
		if runs.Faster(ns, how, bestNS, timing) {
			best, timing = runs.I64(ns), how
		}
	}
	return best, timing
}

// bestView is a part's best time and where it comes from.
type bestView struct {
	NS     int64  `json:"ns"`
	Timing string `json:"timing"` // harness: the solve call alone; process: the process start to exit
	Source string `json:"source"` // run: the fastest correct speed run; bench: a benchmark median
}

// timedTier is the rule every "best" and every solved part's time follows
// (the day's parts, its solutions, the year overview and its totals):
// solve times (the timing harness) and process times measure different
// things, so they are never compared. Harness times are taken first,
// wherever there is one, runs or benchmarks; process times only when the
// part has no harness time at all, and they say so.
var timedTier = []string{runs.TimingHarness, runs.TimingProcess}

// benchTiming is how a benchmark version was timed (its headline).
func benchTiming(b bench.Version) string {
	if b.Timing == runs.TimingHarness {
		return runs.TimingHarness
	}
	return runs.TimingProcess
}

// usableBench: a correct benchmark of your input with a time, of the
// solution and part.
// sol "" is any solution.
func usableBench(b bench.Version, sol string, part int) bool {
	return (sol == "" || b.Solution == sol) && b.Part == part && b.Personal && b.Verdict == runs.Correct && b.Runs > 0 && b.MedianNS > 0
}

// partBest is a part's best time for a solution (timedTier): the fastest
// correct speed run of the best timing there is, else the fastest
// benchmark median of that timing (the runs of a part benchmarked since
// the repo moved to the harness may all be process-timed), then the same
// for process times. Nondeterministic benchmarks do not count: their
// times are unreliable. Nil: nothing timed.
func partBest(recs []runs.Record, benches []bench.Version, st inputs.Store, year, day, part int, sol string) *bestView {
	run, runTiming := bestTime(recs, st, year, day, part)
	for _, timing := range timedTier {
		if run != nil && runTiming == timing {
			return &bestView{NS: *run, Timing: timing, Source: "run"}
		}
		var best *bestView
		for _, b := range benches {
			if usableBench(b, sol, part) && !b.Nondeterministic && benchTiming(b) == timing && (best == nil || b.MedianNS < best.NS) {
				best = &bestView{NS: b.MedianNS, Timing: timing, Source: "bench"}
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

// solutionRuns are the records of one solution (main: also those from
// before solutions had names).
func solutionRuns(recs []runs.Record, sol string) []runs.Record {
	var only []runs.Record
	for _, r := range recs {
		if r.Solution == sol || (sol == contract.Main && r.Solution == "") {
			only = append(only, r)
		}
	}
	return only
}

type dayView struct {
	Year     int          `json:"year"`
	Day      int          `json:"day"`
	Unlock   time.Time    `json:"unlock"`
	Locked   bool         `json:"locked"`
	Title    string       `json:"title"`
	Articles []string     `json:"articles"` // sanitized HTML, part 1 first
	Input    bool         `json:"input"`
	Samples  []sampleView `json:"samples"`
	// Inputs are every stored entry of the day (inputs.go): the personal
	// input first, other inputs, then samples.
	Inputs []inputView `json:"inputs"`
	// Declined are the samples (or parts) that are out: declined, deleted,
	// replaced by an edit (inputs.Store.Retired), for [show] and [restore].
	Declined    []declinedView       `json:"declined"`
	Runs        []runView            `json:"runs"` // newest first
	Submissions []submissions.Record `json:"submissions"`
	Parts       []partView           `json:"parts"`
	Fetch       *fetchState          `json:"fetch,omitempty"` // an on-demand fetch: queued, fetching or failed
	Solutions   []string             `json:"solutions"`       // main first, then the declared ones
	Bench       string               `json:"bench,omitempty"` // the team board's solution (pin, else main)
	// Benchmarks is the history of benchmarks of your own code (newest
	// version first per solution and part); BenchJob is "queued" or
	// "running" while one for this day is (BenchStatus has the details).
	Benchmarks []bench.Version `json:"benchmarks"`
	// Repo is the year's solutions repo; Code says the day has code there
	// (else the dashboard offers to start it: aoc new).
	Repo     string `json:"repo"`
	Code     bool   `json:"code"`
	BenchJob string `json:"bench_job,omitempty"`
	// BenchStatus is that benchmark in detail: its place in the queue, its
	// progress, why it failed, or that it reused an earlier result (cached;
	// either stays a day, or until the next).
	BenchStatus *benchStatus `json:"bench_status,omitempty"`
	// CodeHash is the day's code as it is now (repofiles.DayHash): runs
	// with the same code field ran this code.
	CodeHash string `json:"code_hash,omitempty"`
	// Watch is the day's watcher (re-run on save), while one runs.
	Watch *watch.Status `json:"watch,omitempty"`
	// AutoFetch is the unlock watcher's progress for the day, while it has
	// something to do: waiting (until At), story, then input.
	AutoFetch *autoFetchView `json:"auto_fetch,omitempty"`
	// EarlyCode is the day's code before unlock: planned, announced, or
	// what happened (nil: nothing to say).
	EarlyCode *earlyCodeView `json:"early_code,omitempty"`
	// Fetched is when the story and input came in.
	Fetched fetchedView `json:"fetched"`
	// CodeDir is the day's directory in a managed repo ("" otherwise).
	CodeDir string `json:"code_dir,omitempty"`
	// Start is when you started the day (solve times; nil: not yet, or
	// from before starts were recorded).
	Start *solvetime.Record `json:"start,omitempty"`
	// Commit is the day's commits in the repo, from git (nil: the day has
	// no code, or the repo is not a git repository).
	Commit *commit.DayStatus `json:"commit,omitempty"`
}

type autoFetchView struct {
	State string    `json:"state"` // waiting | story | input
	At    time.Time `json:"at"`    // when the watcher fetches (unlock + the measured delay)
}

// autoFetch is the watcher's progress for a day (nil: nothing to do, or
// no watcher for that year).
func (s *Server) autoFetch(year, day int, now time.Time, story, input bool) *autoFetchView {
	w := s.watcher
	if w == nil || !s.AutoFetch || w.Year != year || (story && input) {
		return nil
	}
	v := &autoFetchView{At: w.FetchAt(day)}
	switch {
	case now.Before(v.At):
		v.State = "waiting"
	case !story:
		v.State = "story"
	default:
		v.State = "input"
	}
	return v
}

type sampleView struct {
	ID         string `json:"id"`
	Short      string `json:"short"`
	Index      int    `json:"index"` // 1-based, stable by ID
	Part       int    `json:"part"`
	Expected   string `json:"expected"`
	Provenance string `json:"provenance"`
	Input      string `json:"input"`
	// Original is the text of the sample an edited one was first made
	// from (inputs.Store.Origin): the story finds its block by it.
	Original string   `json:"original,omitempty"`
	Last     *runView `json:"last,omitempty"`
	// Params are the part's params (inputs.Answer.Params); a Last with
	// other params is stale (runs.ParamsStale).
	Params map[string]string `json:"params,omitempty"`
}

// declinedView is one sample (Part 0) or one part that is out.
type declinedView struct {
	ID         string         `json:"id"`
	Short      string         `json:"short"`
	Part       int            `json:"part,omitempty"` // 0: the whole sample
	How        string         `json:"how"`            // declined | deleted | edited | withdrawn | dropped
	At         string         `json:"at,omitempty"`
	ReplacedBy string         `json:"replaced_by,omitempty"` // edited: the new sample's short ID
	P1         *inputs.Answer `json:"p1,omitempty"`          // the answers it had (a part: that one)
	P2         *inputs.Answer `json:"p2,omitempty"`
	Input      string         `json:"input"` // its text, the first 4 KiB
}

func toDeclinedView(r inputs.Retired) declinedView {
	v := declinedView{ID: r.Entry.ID, Short: r.Entry.Short(), Part: r.Part, How: r.How, At: r.At}
	if len(r.ReplacedBy) >= 10 {
		v.ReplacedBy = r.ReplacedBy[:10]
	}
	a := r.Entry.Answers
	if r.Part == 0 {
		v.P1, v.P2 = a.P1, a.P2
	} else if d := a.DeclinedPart(r.Part); d != nil {
		if r.Part == 1 {
			v.P1 = d.Answer
		} else {
			v.P2 = d.Answer
		}
	}
	v.Input, _ = readCapped(r.Entry.InputPath(), 4096)
	return v
}

type runView struct {
	runs.Record
	Seq   int    `json:"seq"`   // #N within the day, oldest = 1
	Label string `json:"label"` // personal | sample N | input <short>
	// Refused is why submitting this answer would be refused as wrong
	// (submit.KnownWrong, submit.OutOfBounds): your input's runs of an
	// unsolved part only.
	Refused string `json:"refused,omitempty"`
	// Differs is set when runs (or benchmarks) of this run's code on its
	// input gave different answers: who printed what, "#4 7291 · #6 7290"
	// (runs.Disagreement). Agreement is never shown: it proves nothing.
	Differs string `json:"differs,omitempty"`
	// OutputNote and FilesNote say what printing and AOC_OUT cost when
	// something was cut or dropped (runs.Record.OutputNote, FilesNote).
	OutputNote string `json:"output_note,omitempty"`
	FilesNote  string `json:"files_note,omitempty"`
}

type partView struct {
	Part     int    `json:"part"`
	Accepted string `json:"accepted,omitempty"`
	// BestNS is the part's best time (partBest, any solution): a solve
	// time when BestTiming is harness, else a process time; BestSource
	// says whether a run or a benchmark median.
	BestNS        *int64   `json:"best_ns,omitempty"`
	BestTiming    string   `json:"best_timing,omitempty"`
	BestSource    string   `json:"best_source,omitempty"`
	Latest        *runView `json:"latest,omitempty"`
	DefaultAnswer string   `json:"default_answer,omitempty"`
	FromRun       int      `json:"from_run,omitempty"`
	// FromRunID is that run's id: the submit box passes it to the preview
	// and to `aoc submit -run`, so the warnings know the answer's source.
	FromRunID string `json:"from_run_id,omitempty"`
	// FromWatch: the default answer comes from a watch run. Stale: from
	// code that changed since (no run of the current code has an answer:
	// it fails, or has not run yet).
	FromWatch  bool            `json:"from_watch,omitempty"`
	Stale      bool            `json:"stale,omitempty"`
	Preview    *submit.Preview `json:"preview,omitempty"`
	WrongCount int             `json:"wrong_count"`
	// BestBySolution is each solution's best time (partBest).
	BestBySolution map[string]bestView `json:"best_by_solution,omitempty"`
	// Star is the part's solve times (nil: no accepted submission here;
	// an answer imported or attested has no time).
	Star *starView `json:"star,omitempty"`
}

func (s *Server) handleDay(w http.ResponseWriter, r *http.Request) {
	a := s.App
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err == nil {
		err = a.Calendar.Check(year, day)
	}
	if err != nil {
		apiError(w, http.StatusNotFound, err)
		return
	}
	s.watchEdits(year) // a year the dashboard shows is one the daemon serves
	now := a.Clock.Now()
	v := dayView{Year: year, Day: day, Unlock: calendar.Unlock(year, day), Locked: !calendar.Unlocked(year, day, now),
		Articles: []string{}, Samples: []sampleView{}, Inputs: []inputView{}, Declined: []declinedView{}, Runs: []runView{}, Submissions: []submissions.Record{}}
	base := gateway.RealBaseURL
	if a.BaseURL != "" {
		base = a.BaseURL
	}
	if page, ok, _ := a.Cache().Cached("puzzle", year, day); ok {
		p := puzzle.Parse(page.BodyBytes)
		v.Title = p.Title
		for _, art := range p.Articles {
			v.Articles = append(v.Articles, puzzle.SanitizeHTML(art, base))
		}
	}
	personal, hasInput, _ := a.Inputs.Personal(year, day)
	v.Input = hasInput
	v.AutoFetch = s.autoFetch(year, day, a.Clock.Now(), len(v.Articles) > 0, hasInput)
	v.Fetch = s.fetchStatus(year, day)
	if v.Fetch == nil && !v.Locked && s.part2Missing(year, day) { // queueSync checks the cookie
		s.queueSync(year, day)
		v.Fetch = s.fetchStatus(year, day)
	}
	v.EarlyCode = s.earlyCode(year, day, now, v.Locked)
	if managed(a.Config.Profile) {
		v.CodeDir = a.Config.Profile.DayDir(day)
	}
	v.Fetched = fetched(a.Cache(), year, day)
	v.Solutions = []string{contract.Main}
	home, _ := os.UserHomeDir()
	v.Repo = a.Config.RepoFor(year, "", home)
	if c, code := s.dayCode(year, day); c != nil {
		if all, err := c.Solutions(day); err == nil {
			v.Solutions = all
		}
		v.Bench, _ = c.BenchSolution(day)
		v.Code = code
		if v.Code {
			v.CodeHash = repofiles.ContractDayHash(c, day)
			if days, _, err := a.CommitStatus(r.Context(), year); err == nil && day <= len(days) {
				v.Commit = &days[day-1]
			}
		}
	}
	v.Watch = s.watchView(year, day, v.Repo)

	v.Benchmarks = []bench.Version{}
	var benched []runs.Sighting
	var benches []bench.Version // for the parts' best times: more versions than shown
	if rs, err := bench.ReadLocal(a.DataDir(), year, day); err == nil {
		v.Benchmarks = bench.History(rs, 5)
		benches = bench.History(rs, 50)
		benched = bench.Sightings(rs)
	}
	if v.BenchStatus = s.mineJobStatus(year, day); v.BenchStatus != nil && (v.BenchStatus.State == bench.Queued || v.BenchStatus.State == bench.Running) {
		v.BenchJob = v.BenchStatus.State
	}

	samples, _ := a.Inputs.Samples(year, day)
	sort.Slice(samples, func(i, j int) bool { return samples[i].ID < samples[j].ID })
	sampleIdx := map[string]int{}
	byID := map[string]inputs.Answers{}
	for i, e := range samples {
		sampleIdx[e.ID] = i + 1
		byID[e.ID] = e.Answers
	}
	if hasInput {
		byID[personal.ID] = personal.Answers
	}

	subs, _, _ := a.Submissions.Read(year)
	known := map[int]submit.Known{1: submit.KnownFor(subs, day, 1), 2: submit.KnownFor(subs, day, 2)}
	recs, _, _ := a.Runs.Read(year, day)
	views := make([]runView, len(recs))
	for i, rec := range recs {
		ans, ok := byID[rec.Input]
		if !ok {
			if e, err := a.Inputs.Find(year, day, rec.Input); err == nil {
				ans = e.Answers
				byID[rec.Input] = ans
			}
		}
		rv := runView{Record: runs.Rejudge(rec, ans), Seq: i + 1, OutputNote: rec.OutputNote(), FilesNote: rec.FilesNote()}
		switch {
		case rec.Personal:
			rv.Label = "personal"
		case rec.InputKind == inputs.KindSample && sampleIdx[rec.Input] > 0:
			rv.Label = runs.Label("sample "+strconv.Itoa(sampleIdx[rec.Input]), rec.Params)
		case rec.InputKind == inputs.KindSample && ans.Out():
			// A sample since declined, deleted or edited: its runs stay.
			how := inputs.HowDropped
			if ans.Declined != nil {
				how = ans.Declined.How
			}
			rv.Label = runs.Label("sample "+rec.Input[:6]+" ("+how+")", rec.Params)
		default:
			rv.Label = "input " + rec.Input[:6]
		}
		if rec.Personal && rec.Answer != "" && !solvedPart(personal, hasInput, rec.Part) {
			rv.Refused = known[rec.Part].Refuses(rec.Answer)
		}
		views[i] = rv
	}
	differs := runs.Disagreements(append(runs.Sightings(recs), benched...))
	for i := range views {
		r := recs[i]
		if r.Answer == "" || r.Verdict == runs.Failed || r.Verdict == runs.TimedOut {
			continue // no answer to compare: not part of it
		}
		if d, ok := differs[runs.Group{Code: r.Code, Input: r.Input, Solution: r.Solution, Part: r.Part, Params: inputs.ParamsText(r.Params)}]; ok && r.Code != "" {
			views[i].Differs = d.Text(" · ")
		}
	}
	for i := len(views) - 1; i >= 0; i-- {
		v.Runs = append(v.Runs, views[i])
	}

	for _, e := range samples {
		b, _ := readCapped(e.InputPath(), 4096)
		for p := 1; p <= 2; p++ {
			x := e.Answers.Part(p)
			if x == nil {
				continue
			}
			sv := sampleView{ID: e.ID, Short: e.Short(), Index: sampleIdx[e.ID], Part: p, Expected: x.Value, Provenance: x.Provenance, Input: b, Params: x.Params}
			if o, ok := a.Inputs.Origin(e); ok {
				sv.Original, _ = readCapped(o.InputPath(), 4096)
			}
			for i := len(views) - 1; i >= 0; i-- {
				if views[i].Input == e.ID && views[i].Part == p {
					last := views[i]
					sv.Last = &last
					break
				}
			}
			v.Samples = append(v.Samples, sv)
		}
	}
	v.Inputs = dayInputs(a.Inputs, year, day)
	if out, err := a.Inputs.Retired(year, day); err == nil {
		for _, r := range out {
			v.Declined = append(v.Declined, toDeclinedView(r))
		}
	}

	for _, sub := range subs {
		if sub.Day == day {
			v.Submissions = append(v.Submissions, sub)
		}
	}
	v.Start = s.dayStart(year, day)
	stars := map[int]solvetime.Star{}
	for _, st := range solvetime.Stars(subs, year, day, v.Start) {
		stars[st.Part] = st
	}
	var sub *submit.Submitter
	if !v.Locked {
		sub, _ = a.Submitter()
	}
	for p := 1; p <= 2; p++ {
		pv := partView{Part: p}
		if b := partBest(recs, benches, a.Inputs, year, day, p, ""); b != nil {
			pv.BestNS, pv.BestTiming, pv.BestSource = runs.I64(b.NS), b.Timing, b.Source
		}
		if st, ok := stars[p]; ok {
			pv.Star = newStarView(st)
		}
		if len(v.Solutions) > 1 {
			pv.BestBySolution = map[string]bestView{}
			for _, sol := range v.Solutions {
				if b := partBest(solutionRuns(recs, sol), benches, a.Inputs, year, day, p, sol); b != nil {
					pv.BestBySolution[sol] = *b
				}
			}
		}
		if hasInput {
			if x := personal.Answers.Part(p); x.Proven() {
				pv.Accepted = x.Value
			}
		}
		for i := len(views) - 1; i >= 0; i-- {
			if views[i].Personal && views[i].Part == p && pv.Latest == nil {
				latest := views[i]
				pv.Latest = &latest
			}
		}
		if from := defaultAnswer(views, p, v.CodeHash); from != nil {
			pv.DefaultAnswer, pv.FromRun, pv.FromRunID, pv.FromWatch = from.Answer, from.Seq, from.ID, from.Trigger == runs.TriggerWatch
			pv.Stale = v.CodeHash != "" && from.Code != "" && from.Code != v.CodeHash
		}
		for _, sr := range v.Submissions {
			if sr.Part == p && sr.Outcome == submissions.Wrong {
				pv.WrongCount++
			}
		}
		if sub != nil {
			if prev, err := sub.Preview(year, day, p, pv.DefaultAnswer, pv.FromRunID); err == nil {
				pv.Preview = &prev
			}
		}
		v.Parts = append(v.Parts, pv)
	}
	writeJSON(w, v)
}

// handlePreview is the submit box's preview of an answer it was not given
// with the day view (typed, or another run's): refusal, warnings, hints.
// GET ?part=P&answer=A[&run=ID]; run is the id of the run the answer was
// taken from, absent when typed.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	a := s.App
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err == nil {
		err = a.Calendar.Check(year, day)
	}
	if err != nil {
		apiError(w, http.StatusNotFound, err)
		return
	}
	if !calendar.Unlocked(year, day, a.Clock.Now()) {
		apiError(w, http.StatusConflict, fmt.Errorf("day %d is not unlocked", day))
		return
	}
	q := r.URL.Query()
	part, _ := strconv.Atoi(q.Get("part"))
	sub, err := a.Submitter()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	pv, err := sub.Preview(year, day, part, q.Get("answer"), q.Get("run"))
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, pv)
}

// defaultAnswer is the run the submit box takes its answer from: the
// latest answer (not judged wrong) on your input from the current code; if
// the current code has none (it fails, or has not run), the latest one
// from any code, which the card then marks as from code that changed since.
// Runs from before code hashes count as current: nothing says otherwise.
func defaultAnswer(views []runView, part int, code string) *runView {
	var newest *runView
	for i := len(views) - 1; i >= 0; i-- {
		r := &views[i]
		if !r.Personal || r.Part != part || r.Answer == "" || r.Verdict == runs.Wrong {
			continue
		}
		if code == "" || r.Code == "" || r.Code == code {
			return r
		}
		if newest == nil {
			newest = r
		}
	}
	return newest
}

// solvedPart reports whether your input has an accepted answer for a part.
func solvedPart(personal inputs.Entry, ok bool, part int) bool {
	if !ok {
		return false
	}
	x := personal.Answers.Part(part)
	return x != nil && x.Proven()
}

func readCapped(path string, max int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b := make([]byte, max+1)
	n, _ := io.ReadFull(f, b)
	if n > max {
		return string(b[:max]) + "\n…", nil
	}
	return string(b[:n]), nil
}

// years lists every event from 2015 to the dashboard's year (or the one
// shown, if later), with stars for those that have local data.
func (s *Server) years(shown, shownStars int) []yearRef {
	a := s.App
	last := max(s.Year, shown)
	var out []yearRef
	for y := 2015; y <= last; y++ {
		r := yearRef{Year: y, Days: a.Calendar.DaysIn(y)}
		if r.Days == 0 {
			continue
		}
		for _, dir := range []string{
			filepath.Join(a.Inputs.Root, "inputs", strconv.Itoa(y)),
			filepath.Join(a.Runs.Root, "runs", strconv.Itoa(y)),
		} {
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				r.Data = true
			}
		}
		subs, _, _ := a.Submissions.Read(y)
		if len(subs) > 0 {
			r.Data = true
		}
		switch {
		case y == shown:
			r.Stars, r.Data = shownStars, r.Data || shownStars > 0
		case r.Data:
			for d := 1; d <= r.Days; d++ {
				for p := 1; p <= 2; p++ {
					_, solved := a.Inputs.Solved(y, d, p)
					if _, ok := submissions.AcceptedAt(subs, d, p); ok || solved {
						r.Stars++
					}
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// handleRunOutput serves what a run printed (runs.ReadOutput). The id must
// be one of the day's runs, so nothing from the request reaches a path.
func (s *Server) handleRunOutput(w http.ResponseWriter, r *http.Request) {
	a := s.App
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err != nil || a.Calendar.Check(year, day) != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad day"))
		return
	}
	recs, _, err := a.Runs.Read(year, day)
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	id := r.PathValue("id")
	for _, rec := range recs {
		if rec.ID != id {
			continue
		}
		cs, err := runs.ReadOutput(a.Runs.Root, year, day, rec.ID)
		if err != nil {
			apiError(w, http.StatusInternalServerError, err)
			return
		}
		if cs == nil {
			cs = []runs.Chunk{}
		}
		writeJSON(w, map[string]any{"run": rec.ID, "chunks": cs})
		return
	}
	apiError(w, http.StatusNotFound, errors.New("no such run"))
}
