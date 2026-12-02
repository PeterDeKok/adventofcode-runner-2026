package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// The day view's inputs card and drawer: every stored entry of a day (the
// personal input, hand-placed inputs, samples), facts about its text, slices
// of its lines, and its label and owner. Inputs only ever go to this
// dashboard (token, loopback); their content is never logged.

// inputView is one stored entry in the day view.
type inputView struct {
	ID       string         `json:"id"`
	Short    string         `json:"short"`
	Kind     string         `json:"kind"` // input | sample
	Personal bool           `json:"personal,omitempty"`
	Index    int            `json:"index,omitempty"` // samples: "sample N", as in the runs list
	Label    string         `json:"label,omitempty"`
	Owner    string         `json:"owner,omitempty"`
	P1       *inputs.Answer `json:"p1,omitempty"`
	P2       *inputs.Answer `json:"p2,omitempty"`
}

// sampleIndexes numbers a day's samples in play 1.. by ID (the runs list's
// "sample N"); samples that are out get none.
func sampleIndexes(all []inputs.Entry) map[string]int {
	var ids []string
	for _, e := range all {
		if e.Answers.Kind == inputs.KindSample && !e.Answers.Out() {
			ids = append(ids, e.ID)
		}
	}
	sort.Strings(ids)
	idx := map[string]int{}
	for i, id := range ids {
		idx[id] = i + 1
	}
	return idx
}

func toInputView(e inputs.Entry, idx map[string]int) inputView {
	a := e.Answers
	return inputView{ID: e.ID, Short: e.Short(), Kind: a.Kind, Personal: a.Personal, Index: idx[e.ID],
		Label: a.Label, Owner: a.Owner, P1: a.P1, P2: a.P2}
}

// dayInputs lists a day's entries: personal input first, other inputs, then
// samples (inputs.Store.List's order). Samples that are out are left out
// (the day view's declined list has them).
func dayInputs(st inputs.Store, year, day int) []inputView {
	all, _ := st.List(year, day)
	idx := sampleIndexes(all)
	out := []inputView{}
	for _, e := range all {
		if e.Answers.Out() {
			continue
		}
		out = append(out, toInputView(e, idx))
	}
	return out
}

// inputDetail is GET /api/day/{day}/inputs/{id}.
type inputDetail struct {
	inputView
	Path  string        `json:"path"`            // absolute path of input.txt
	Stats *inputs.Stats `json:"stats,omitempty"` // absent with stats=0
	From  int           `json:"from"`            // first line of Lines, from 0
	Lines []inputs.Line `json:"lines"`
	Total int           `json:"total"` // lines in the input
}

// Bounds of the drawer's requests.
const (
	maxInputRead  = 32 << 20 // larger files are not shown
	maxSliceLines = 500
	defSliceLines = 50
)

// dayEntry resolves {day} and {id} (a full ID or a prefix of 4+) to a stored
// entry and reads its content; it answers the error itself.
func (s *Server) dayEntry(w http.ResponseWriter, r *http.Request, content bool) (int, inputs.Entry, []inputs.Entry, []byte, bool) {
	a := s.App
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err == nil {
		err = a.Calendar.Check(year, day)
	}
	if err != nil {
		apiError(w, http.StatusNotFound, err)
		return 0, inputs.Entry{}, nil, nil, false
	}
	e, err := a.Inputs.Find(year, day, r.PathValue("id"))
	if err != nil {
		apiError(w, http.StatusNotFound, err)
		return 0, e, nil, nil, false
	}
	all, _ := a.Inputs.List(year, day)
	if !content {
		return day, e, all, nil, true
	}
	b, err := readInput(e.InputPath())
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return 0, e, nil, nil, false
	}
	return day, e, all, b, true
}

func readInput(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxInputRead+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxInputRead {
		return nil, fmt.Errorf("input.txt is larger than %d MiB; open it from %s", maxInputRead>>20, filepath.Dir(path))
	}
	return b, nil
}

func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
	_, e, all, b, ok := s.dayEntry(w, r, true)
	if !ok {
		return
	}
	q := r.URL.Query()
	from, _ := strconv.Atoi(q.Get("from"))
	n, err := strconv.Atoi(q.Get("n"))
	if err != nil || n <= 0 {
		n = defSliceLines
	}
	from, n = max(from, 0), min(n, maxSliceLines)
	text := string(b)
	v := inputDetail{inputView: toInputView(e, sampleIndexes(all)), From: from}
	v.Path, _ = filepath.Abs(e.InputPath())
	v.Lines, v.Total = inputs.Slice(text, from, n)
	if q.Get("stats") != "0" {
		st := inputs.Analyze(text)
		v.Stats = &st
	}
	writeJSON(w, v)
}

// handleInputRaw is the whole input.txt, for the drawer's [copy].
func (s *Server) handleInputRaw(w http.ResponseWriter, r *http.Request) {
	_, _, _, b, ok := s.dayEntry(w, r, true)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(b)
}

type inputNamesRequest struct {
	Label string `json:"label"`
	Owner string `json:"owner"`
}

// handleInputNames sets an entry's label and owner in its answers.toml.
func (s *Server) handleInputNames(w http.ResponseWriter, r *http.Request) {
	day, e, _, _, ok := s.dayEntry(w, r, false)
	if !ok {
		return
	}
	var req inputNamesRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.App.Inputs.SetNames(e, req.Label, req.Owner); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	s.Notify(day)
	e, err := s.App.Inputs.Find(e.Year, e.Day, e.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	all, _ := s.App.Inputs.List(e.Year, e.Day)
	writeJSON(w, toInputView(e, sampleIndexes(all)))
}
