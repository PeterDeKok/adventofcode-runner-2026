package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
)

// commitView is the commit dialog's plan: what `aoc commit` would do with
// the dialog's choices, and the types it offers.
type commitView struct {
	commit.Plan
	Repo  string            `json:"repo"`
	Types []commit.TypeInfo `json:"types"`
}

// handleCommitPlan plans a commit of a day (GET: it only reads git and the
// data dir). The dialog commits by running `aoc commit … -plan FP -yes`
// through the command API with the fingerprint it showed, so a plan that
// changed in between is not made.
func (s *Server) handleCommitPlan(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	part, _ := strconv.Atoi(q.Get("part"))
	typ := q.Get("type")
	if typ != "" && !commit.KnownType(typ) {
		apiError(w, http.StatusBadRequest, fmt.Errorf("unknown type %q", typ))
		return
	}
	req := commit.Request{Day: day, Part: part, Type: typ, Solution: q.Get("solution"), Note: q.Get("note"), Lib: q.Get("lib")}
	for _, p := range strings.Split(q.Get("exclude"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			req.Exclude = append(req.Exclude, p)
		}
	}
	d, err := a.PlanCommit(r.Context(), year, req)
	if err != nil {
		apiError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, commitView{Plan: d.Plan, Repo: d.Repo, Types: commit.Types})
}

// handleCatchUpPlan plans the catch-up, `aoc commit -all` (GET: it only
// reads): every solved part without a solution commit, one commit per
// day, the initial skeleton first in a repo without commits. The dialog
// commits it with `aoc commit -all … -plan FP -yes`, as the day's dialog.
func (s *Server) handleCatchUpPlan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := commit.Request{Lib: q.Get("lib")}
	for _, p := range strings.Split(q.Get("exclude"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			req.Exclude = append(req.Exclude, p)
		}
	}
	d, err := s.App.PlanCatchUp(r.Context(), s.year(r), req)
	if err != nil {
		apiError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, commitView{Plan: d.Plan, Repo: d.Repo, Types: commit.Types})
}
