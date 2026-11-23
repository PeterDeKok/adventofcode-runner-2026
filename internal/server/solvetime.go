package server

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// Solve times (package solvetime): the official time from unlock to each
// star, yours from the day's recorded start, and the private-leaderboard
// rank where the team's snapshot has one. Seconds go out, the dashboard
// formats them (h:mm:ss, >24h), as the CLI does with solvetime.Format.

// starView is an accepted part's solve times.
type starView struct {
	At        time.Time `json:"at"`                // when the accepted answer's response arrived
	OfficialS int64     `json:"official_s"`        // seconds from the day's unlock
	YoursS    *int64    `json:"yours_s,omitempty"` // seconds from your start (absent: no start recorded)
	// Rank is your place on the private leaderboard for this star (year
	// overview; absent without team data).
	Rank int `json:"rank,omitempty"`
}

func newStarView(st solvetime.Star) *starView {
	v := &starView{At: st.At.UTC(), OfficialS: int64(st.Official / time.Second)}
	if st.Yours != nil {
		y := int64(*st.Yours / time.Second)
		v.YoursS = &y
	}
	return v
}

// handleStart is the dashboard telling that you pressed a key, clicked or
// scrolled while it showed an unlocked day: working on it, not just
// looking (the dashboard decides, solvetime.ts). The first start wins;
// nothing before unlock counts. It answers with the day's start, if any.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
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
	rec, wrote, err := solvetime.Start(a.DataDir(), year, day, solvetime.Dashboard, "", a.Clock.Now())
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	resp := struct {
		Recorded bool              `json:"recorded"` // this call started the day
		Start    *solvetime.Record `json:"start,omitempty"`
	}{Recorded: wrote}
	if !rec.At.IsZero() {
		resp.Start = &rec
	}
	writeJSON(w, resp)
}

// editWatchers are the years whose solutions repo the daemon watches for
// a day's first edit (solvetime.Edits): the daemon's year from the start,
// and each other year once the dashboard shows it, for the daemon's
// lifetime. One repo is watched for one year only: a repo that serves
// several years cannot tell from a path which year's day was edited.
type editWatchers struct {
	mu    sync.Mutex
	years map[int]bool
	repos map[string]bool
}

// watchEdits starts watching the year's repo for first edits, once (daemon
// only: tests and the CLI have no serve context).
func (s *Server) watchEdits(year int) {
	a := s.App
	if s.ctx == nil || a.Calendar.DaysIn(year) == 0 {
		return
	}
	home, _ := os.UserHomeDir()
	repo := a.Config.RepoFor(year, "", home)
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	if s.edits.years[year] || s.edits.repos[repo] {
		return
	}
	if s.edits.years == nil {
		s.edits.years, s.edits.repos = map[int]bool{}, map[string]bool{}
	}
	s.edits.years[year], s.edits.repos[repo] = true, true
	e := &solvetime.Edits{
		DataDir: a.DataDir(), Year: year, Calendar: a.Calendar, Clock: a.Clock, Log: a.Log,
		Repo:     func() string { return a.Config.RepoFor(year, "", home) },
		Template: func(day int) string { return a.TemplateDayHash(year, day, "", home) },
		Started:  s.Notify,
	}
	go e.Run(s.ctx)
}

// dayStart is a day's start (nil: none, or unreadable).
func (s *Server) dayStart(year, day int) *solvetime.Record {
	r, ok, err := solvetime.Read(s.App.DataDir(), year, day)
	if !ok || err != nil {
		return nil
	}
	return &r
}

// originCache remembers each repo's origin remote for a minute: the year
// overview is reloaded with every state refresh, and one git process each
// time for a value that hardly ever changes is waste.
type originCache struct {
	mu sync.Mutex
	m  map[string]originEntry
}

type originEntry struct {
	url string
	at  time.Time
}

func (c *originCache) get(dir string, env []string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[dir]; ok && time.Since(e.at) < time.Minute {
		return e.url
	}
	url := ""
	if _, err := os.Stat(dir); err == nil {
		cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
		cmd.Env = env
		if out, err := cmd.Output(); err == nil {
			url = strings.TrimSpace(string(out))
		}
	}
	if c.m == nil {
		c.m = map[string]originEntry{}
	}
	c.m[dir] = originEntry{url: url, at: time.Now()}
	return url
}

// boardRanks is your place per star (day, part) on the private
// leaderboard, from the team's local snapshot only: nothing is fetched for
// it. You are the team.toml member whose repo is the year's repo's origin,
// the same match that shares your benchmarks. why says what is missing
// when there are no ranks.
func (s *Server) boardRanks(year int) (ranks map[[2]int]int, why string) {
	a := s.App
	if a.Config.Profile.Team.Repo == "" {
		return nil, "no team configured"
	}
	tr := a.Team()
	if !tr.HasClone() {
		return nil, "the team's stats repo is not synced yet"
	}
	f, err := team.ReadFile(tr.Dir())
	if err != nil {
		return nil, "the stats repo has no usable team.toml"
	}
	snap, ok, err := team.ReadSnapshot(tr.Dir(), year)
	if !ok || err != nil {
		return nil, fmt.Sprintf("no leaderboard snapshot for %d", year)
	}
	home, _ := os.UserHomeDir()
	repo := a.Config.RepoFor(year, "", home)
	origin := s.origins.get(repo, a.GitEnv)
	if origin == "" {
		return nil, "the year's repo has no origin remote to match a team member"
	}
	var me *team.Member
	for i, m := range f.Members {
		if m.Repo != "" && bench.SameRepo(m.Repo, origin) {
			me = &f.Members[i]
		}
	}
	switch {
	case me == nil:
		return nil, "no member in team.toml has this repo (" + origin + ")"
	case me.AocID == 0:
		return nil, "your team.toml entry has no aoc_id"
	}
	ranks, ok = snap.Ranks(me.AocID)
	if !ok {
		return nil, "you are not on the leaderboard snapshot"
	}
	return ranks, ""
}

// solveView is one star of the year overview.
type solveView struct {
	Day  int `json:"day"`
	Part int `json:"part"`
	starView
}

// yearSolves lists every star of the year with an accepted submission, by
// day and part, and why there are no ranks.
func (s *Server) yearSolves(year, days int, subs []submissions.Record) ([]solveView, string) {
	ranks, why := s.boardRanks(year)
	out := []solveView{}
	for d := 1; d <= days; d++ {
		for _, st := range solvetime.Stars(subs, year, d, s.dayStart(year, d)) {
			v := solveView{Day: d, Part: st.Part, starView: *newStarView(st)}
			v.Rank = ranks[[2]int{d, st.Part}]
			out = append(out, v)
		}
	}
	return out, why
}
