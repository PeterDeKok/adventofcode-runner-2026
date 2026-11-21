// Package fakeaoc is a fake adventofcode.com for tests and local development.
// It serves invented puzzles with unlock times, per-session inputs, answer
// submission with wrong-answer cooldowns, and private leaderboard JSON. All of
// its content is invented; nothing here comes from real puzzles.
package fakeaoc

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
)

// Puzzle is one invented day.
type Puzzle struct {
	Title     string
	Part1HTML string // inner HTML of the part 1 article, after the <h2>
	Part2HTML string
	// Input generates the personal input for a session.
	Input func(session string) string
	// Answer computes the answer for an input and part.
	Answer func(input string, part int) string
}

// Request is one request the server received.
type Request struct {
	At        time.Time
	Method    string
	Path      string
	Cookie    string // raw Cookie header
	UserAgent string
	Form      string // encoded form body, for submissions
}

// Server is the fake. Create it with New.
type Server struct {
	Year          int
	Clock         clock.Clock
	Puzzles       map[int]Puzzle
	LeaderboardID string
	// Sessions maps valid session cookie values to a member id and name.
	Sessions map[string]Member

	mu       sync.Mutex
	requests []Request
	solved   map[string]map[int]map[int]time.Time // session -> day -> part -> time
	wrong    map[string]int                       // session -> wrong answers so far
	waitTill map[string]time.Time                 // session -> cooldown end
}

// Member is a leaderboard member.
type Member struct {
	ID   int
	Name string
}

// New returns a server for year with invented puzzles for days 1..days.
func New(year, days int, clk clock.Clock) *Server {
	s := &Server{
		Year:          year,
		Clock:         clk,
		Puzzles:       map[int]Puzzle{},
		LeaderboardID: "4242",
		Sessions:      map[string]Member{"test-session": {ID: 1, Name: "tester"}},
		solved:        map[string]map[int]map[int]time.Time{},
		wrong:         map[string]int{},
		waitTill:      map[string]time.Time{},
	}
	for d := 1; d <= days; d++ {
		s.Puzzles[d] = Invented(d)
	}
	return s
}

// Requests returns a copy of every request received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Solve marks a part solved for a session, as if submitted correctly.
func (s *Server) Solve(session string, day, part int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markSolved(session, day, part)
}

func (s *Server) markSolved(session string, day, part int) {
	if s.solved[session] == nil {
		s.solved[session] = map[int]map[int]time.Time{}
	}
	if s.solved[session][day] == nil {
		s.solved[session][day] = map[int]time.Time{}
	}
	s.solved[session][day][part] = s.Clock.Now()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	s.requests = append(s.requests, Request{
		At: s.Clock.Now(), Method: r.Method, Path: r.URL.Path,
		Cookie: r.Header.Get("Cookie"), UserAgent: r.UserAgent(), Form: r.PostForm.Encode(),
	})
	s.mu.Unlock()

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	year, err := strconv.Atoi(parts[0])
	if err != nil || year != s.Year {
		http.NotFound(w, r)
		return
	}
	switch {
	case len(parts) == 3 && parts[1] == "day" && r.Method == http.MethodGet:
		s.puzzlePage(w, r, parts[2])
	case len(parts) == 4 && parts[1] == "day" && parts[3] == "input" && r.Method == http.MethodGet:
		s.input(w, r, parts[2])
	case len(parts) == 4 && parts[1] == "day" && parts[3] == "answer" && r.Method == http.MethodPost:
		s.answer(w, r, parts[2])
	case len(parts) == 5 && parts[1] == "leaderboard" && parts[2] == "private" && parts[3] == "view":
		s.leaderboard(w, r, parts[4])
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) session(r *http.Request) (string, bool) {
	c, err := r.Cookie("session")
	if err != nil {
		return "", false
	}
	_, ok := s.Sessions[c.Value]
	return c.Value, ok
}

func (s *Server) day(w http.ResponseWriter, raw string) (int, Puzzle, bool) {
	d, err := strconv.Atoi(raw)
	p, ok := s.Puzzles[d]
	if err != nil || !ok || !calendar.Unlocked(s.Year, d, s.Clock.Now()) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, "Please don't repeatedly request this endpoint before it unlocks! The calendar countdown is synchronized with the server time; the link will be enabled on the calendar the instant this puzzle becomes available.\n")
		return 0, Puzzle{}, false
	}
	return d, p, true
}

func (s *Server) puzzlePage(w http.ResponseWriter, r *http.Request, raw string) {
	d, p, ok := s.day(w, raw)
	if !ok {
		return
	}
	sess, _ := s.session(r)
	s.mu.Lock()
	solved := s.solved[sess][d]
	s.mu.Unlock()
	var main strings.Builder
	fmt.Fprintf(&main, "<article class=\"day-desc\"><h2>--- Day %d: %s ---</h2>%s</article>\n", d, html.EscapeString(p.Title), p.Part1HTML)
	if _, ok := solved[1]; ok {
		fmt.Fprintf(&main, "<p>Your puzzle answer was <code>%s</code>.</p>", html.EscapeString(p.Answer(p.Input(sess), 1)))
		fmt.Fprintf(&main, "<article class=\"day-desc\"><h2 id=\"part2\">--- Part Two ---</h2>%s</article>\n", p.Part2HTML)
		if _, ok := solved[2]; ok {
			fmt.Fprintf(&main, "<p>Your puzzle answer was <code>%s</code>.</p>", html.EscapeString(p.Answer(p.Input(sess), 2)))
			fmt.Fprint(&main, "<p class=\"day-success\">Both parts of this puzzle are complete! They provide two gold stars: **</p>")
		}
	}
	w.Header().Set("Content-Type", "text/html")
	fmt.Fprintf(w, "<!DOCTYPE html>\n<html lang=\"en-us\"><head><meta charset=\"utf-8\"/><title>Day %d - Fake Advent of Code %d</title></head><body>\n<header><h1 class=\"title-global\"><a href=\"/\">Fake Advent of Code</a></h1></header>\n<main>\n%s</main>\n</body></html>\n", d, s.Year, main.String())
}

func (s *Server) input(w http.ResponseWriter, r *http.Request, raw string) {
	_, p, ok := s.day(w, raw)
	if !ok {
		return
	}
	sess, ok := s.session(r)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "Puzzle inputs differ by user.  Please log in to get your puzzle input.\n")
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, p.Input(sess))
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request, raw string) {
	d, p, ok := s.day(w, raw)
	if !ok {
		return
	}
	sess, ok := s.session(r)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "To play, please identify yourself via one of these services.\n")
		return
	}
	level, _ := strconv.Atoi(r.PostForm.Get("level"))
	answer := strings.TrimSpace(r.PostForm.Get("answer"))
	now := s.Clock.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	article := func(msg string) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<!DOCTYPE html>\n<html><body><main>\n<article><p>%s</p></article>\n</main></body></html>\n", msg)
	}
	if till := s.waitTill[sess]; now.Before(till) {
		left := till.Sub(now).Round(time.Second)
		article(fmt.Sprintf("You gave an answer too recently; you have to wait after submitting an answer before trying again.  You have %s left to wait. [<a href=\"/%d/day/%d\">Return to Day %d</a>]", fmtWait(left), s.Year, d, d))
		return
	}
	solved := s.solved[sess][d]
	_, has1 := solved[1]
	_, hasLevel := solved[level]
	if (level != 1 && level != 2) || hasLevel || (level == 2 && !has1) {
		article(fmt.Sprintf("You don't seem to be solving the right level.  Did you already complete it? [<a href=\"/%d/day/%d\">Return to Day %d</a>]", s.Year, d, d))
		return
	}
	if answer == p.Answer(p.Input(sess), level) {
		s.markSolved(sess, d, level)
		article(fmt.Sprintf("That's the right answer!  You are one gold star closer to finishing the fake calendar. [<a href=\"/%d/day/%d\">Continue to Part Two</a>]", s.Year, d))
		return
	}
	s.wrong[sess]++
	wait := time.Minute
	if s.wrong[sess] > 4 {
		wait = 5 * time.Minute
	}
	s.waitTill[sess] = now.Add(wait)
	hint := ""
	if want, err1 := strconv.Atoi(p.Answer(p.Input(sess), level)); err1 == nil {
		if got, err2 := strconv.Atoi(answer); err2 == nil {
			if got > want {
				hint = "  your answer is too high."
			} else {
				hint = "  your answer is too low."
			}
		}
	}
	article(fmt.Sprintf("That's not the right answer;%s  If you're stuck, make sure you're using the full input data. Please wait %s before trying again. [<a href=\"/%d/day/%d\">Return to Day %d</a>]", hint, fmtWait(wait), s.Year, d, d))
}

func fmtWait(d time.Duration) string {
	if d == time.Minute {
		return "one minute"
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	m, sec := int(d/time.Minute), int((d%time.Minute)/time.Second)
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, sec)
	}
	return fmt.Sprintf("%ds", sec)
}

func (s *Server) leaderboard(w http.ResponseWriter, r *http.Request, file string) {
	id, ok := strings.CutSuffix(file, ".json")
	if _, valid := s.session(r); !ok || !valid || id != s.LeaderboardID {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	type star struct {
		GetStarTS int64 `json:"get_star_ts"`
		StarIndex int64 `json:"star_index"`
	}
	type member struct {
		ID                 int                        `json:"id"`
		Name               string                     `json:"name"`
		Stars              int                        `json:"stars"`
		LocalScore         int                        `json:"local_score"`
		LastStarTS         int64                      `json:"last_star_ts"`
		CompletionDayLevel map[string]map[string]star `json:"completion_day_level"`
	}
	s.mu.Lock()
	members := map[string]member{}
	var sessions []string
	for k := range s.Sessions {
		sessions = append(sessions, k)
	}
	sort.Strings(sessions)
	for _, sess := range sessions {
		m := s.Sessions[sess]
		mm := member{ID: m.ID, Name: m.Name, CompletionDayLevel: map[string]map[string]star{}}
		for d, parts := range s.solved[sess] {
			for p, at := range parts {
				ds := strconv.Itoa(d)
				if mm.CompletionDayLevel[ds] == nil {
					mm.CompletionDayLevel[ds] = map[string]star{}
				}
				mm.CompletionDayLevel[ds][strconv.Itoa(p)] = star{GetStarTS: at.Unix(), StarIndex: at.UnixNano() % 1e6}
				mm.Stars++
				mm.LastStarTS = max(mm.LastStarTS, at.Unix())
			}
		}
		members[strconv.Itoa(m.ID)] = mm
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"event": strconv.Itoa(s.Year), "owner_id": 1, "members": members,
	})
}
