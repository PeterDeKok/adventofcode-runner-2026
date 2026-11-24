package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/daycode"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
)

// newCreator is the daemon's code before unlock for the event year: what
// `aoc new DAY` does, on the game day only (internal/daycode).
func (s *Server) newCreator(year int) *daycode.Creator {
	a := s.App
	return &daycode.Creator{
		Year: year, Calendar: a.Calendar, Clock: a.Clock, DataDir: a.DataDir(), Log: a.Log,
		Create: func(day int) (daycode.Result, error) {
			home, _ := os.UserHomeDir()
			r, err := a.NewDay(year, day, "", home)
			if r.Start.GitErr != nil {
				a.Log.Warn("code before unlock: new repo", "repo", r.Repo, "err", r.Start.GitErr)
			}
			return daycode.Result{Repo: r.Repo, Dir: r.Dir, Files: r.Files, RepoFiles: r.Start.Files, GitInit: r.Start.GitInit}, err
		},
		OnChange: s.Notify,
	}
}

// earlyCodeOn: the profile asks for code before unlock, and aoc manages
// the repo (other levels have no templates to create from).
func earlyCodeOn(p config.Profile) bool {
	return p.EarlyCode && managed(p)
}

func managed(p config.Profile) bool { return p.Level == "" || p.Level == config.LevelManaged }

// earlyCodeView is a day's code before unlock: what the daemon did, or
// will do (the at-unlock checklist, the day summary).
type earlyCodeView struct {
	// State: off (the setting) | waiting (until At) | pending (announced:
	// happens at At unless skipped) | created | exists | skipped | failed.
	State     string    `json:"state"`
	At        time.Time `json:"at,omitzero"`
	By        string    `json:"by,omitempty"` // created by: daemon | new (aoc new, n)
	Dir       string    `json:"dir"`          // relative to the repo
	Repo      string    `json:"repo,omitempty"`
	Files     []string  `json:"files,omitempty"`
	RepoFiles []string  `json:"repo_files,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// earlyCode is a day's code before unlock (nil: nothing to say: not a
// managed repo, or an unlocked day the daemon never planned for).
func (s *Server) earlyCode(year, day int, now time.Time, locked bool) *earlyCodeView {
	a := s.App
	p := a.Config.Profile
	if !managed(p) {
		return nil
	}
	v := &earlyCodeView{Dir: p.DayDir(day)}
	r, ok, err := daycode.Read(a.DataDir(), year, day)
	switch {
	case err != nil:
		v.State, v.Error = daycode.Failed, err.Error()
		return v
	case ok:
		v.State, v.At, v.By, v.Repo, v.Files, v.RepoFiles, v.Error = r.State, r.At, r.By, r.Repo, r.Files, r.RepoFiles, r.Error
		if r.Dir != "" {
			v.Dir = r.Dir
		}
		return v
	}
	if c := s.daycode; c != nil && c.Year == year {
		if at, ok := c.Planned(day, now); ok {
			v.State, v.At = "waiting", at
			if p, ok := c.Pending(); ok && p.Day == day {
				v.State = "pending"
			}
			return v
		}
	}
	if locked && !earlyCodeOn(p) {
		v.State = "off"
		return v
	}
	return nil
}

// earlyPending is an announced creation, for the dashboard's banner.
type earlyPending struct {
	Year int       `json:"year"`
	Day  int       `json:"day"`
	At   time.Time `json:"at"`
	Dir  string    `json:"dir"`
}

func (s *Server) earlyPending() *earlyPending {
	c := s.daycode
	if c == nil {
		return nil
	}
	p, ok := c.Pending()
	if !ok {
		return nil
	}
	return &earlyPending{Year: c.Year, Day: p.Day, At: p.At, Dir: s.App.Config.Profile.DayDir(p.Day)}
}

// handleSkipCode cancels a day's code before unlock (that day only).
func (s *Server) handleSkipCode(w http.ResponseWriter, r *http.Request) {
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad day"))
		return
	}
	c := s.daycode
	if c == nil || c.Year != year {
		apiError(w, http.StatusConflict, fmt.Errorf("code before unlock is off for %d", year))
		return
	}
	if err := c.Skip(day); err != nil {
		apiError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, map[string]bool{"skipped": true})
}

// fetchedView is when the story and input came in: the first successful
// response of each (their gateway metadata), else why the latest failed.
type fetchedView struct {
	Story      time.Time `json:"story,omitzero"`
	StoryError string    `json:"story_error,omitempty"`
	Input      time.Time `json:"input,omitzero"`
	InputError string    `json:"input_error,omitempty"`
}

func fetched(cache gateway.Cache, year, day int) fetchedView {
	var v fetchedView
	v.Story, v.StoryError = firstFetch(cache, "puzzle", year, day)
	v.Input, v.InputError = firstFetch(cache, "input", year, day)
	return v
}

func firstFetch(cache gateway.Cache, kind string, year, day int) (time.Time, string) {
	hist, err := cache.History(kind, year, day)
	if err != nil {
		return time.Time{}, err.Error()
	}
	for _, m := range hist {
		if m.Status == http.StatusOK {
			return m.FetchedAt, ""
		}
	}
	if n := len(hist); n > 0 {
		if last := hist[n-1]; last.Error != "" {
			return time.Time{}, last.Error
		}
		return time.Time{}, fmt.Sprintf("HTTP %d", hist[n-1].Status)
	}
	return time.Time{}, ""
}
