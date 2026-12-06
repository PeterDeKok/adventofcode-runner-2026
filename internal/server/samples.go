package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
)

type addSampleRequest struct {
	Part   int               `json:"part"`
	Input  string            `json:"input"`
	Answer string            `json:"answer"`
	Params map[string]string `json:"params,omitempty"` // the part's params (absent: none)
}

type editSampleRequest struct {
	Input string `json:"input"`
	P1    string `json:"p1"` // "": no answer for part 1
	P2    string `json:"p2"`
	// Params, when present, are each part's params, replacing what they
	// were (absent: they stay as they are).
	Params *struct {
		P1 map[string]string `json:"p1"`
		P2 map[string]string `json:"p2"`
	} `json:"params,omitempty"`
}

// handleEditSample edits a sample's text and expected answers, as `aoc
// samples edit` does (inputs.Store.Edit): new text makes a new sample and
// retires the old one. It answers with the sample as it is now.
func (s *Server) handleEditSample(w http.ResponseWriter, r *http.Request) {
	day, e, _, _, ok := s.dayEntry(w, r, false)
	if !ok {
		return
	}
	var req editSampleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSample+4096)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Input) > maxSample {
		apiError(w, http.StatusBadRequest, errors.New("the sample is larger than 1 MiB"))
		return
	}
	var params *[3]map[string]string
	if req.Params != nil {
		params = &[3]map[string]string{1: req.Params.P1, 2: req.Params.P2}
	}
	ne, err := s.App.Inputs.EditParams(e, []byte(req.Input), [3]string{"", req.P1, req.P2}, params, s.App.Clock.Now())
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	s.Notify(day)
	writeJSON(w, map[string]any{"id": ne.ID, "short": ne.Short(), "replaced": ne.ID != e.ID})
}

// maxSample bounds a pasted sample.
const maxSample = 1 << 20

// handleAddSample adds the user's own sample (confirmed), as `aoc samples
// add` does from a file.
func (s *Server) handleAddSample(w http.ResponseWriter, r *http.Request) {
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
	var req addSampleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSample+4096)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	body := []byte(strings.ReplaceAll(req.Input, "\r\n", "\n"))
	switch {
	case !calendar.Unlocked(year, day, a.Clock.Now()):
		err = fmt.Errorf("day %d has not unlocked yet", day)
	case req.Part != 1 && req.Part != 2:
		err = errors.New("part must be 1 or 2")
	case len(bytes.TrimSpace(body)) == 0:
		err = errors.New("the sample input is empty")
	case strings.TrimSpace(req.Answer) == "" || strings.ContainsAny(req.Answer, "\r\n"):
		err = errors.New("give the expected answer (one line)")
	default:
		err = inputs.ValidateParams(req.Params)
	}
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if !bytes.HasSuffix(body, []byte("\n")) {
		body = append(body, '\n')
	}
	e, err := a.Inputs.Add(year, day, body, inputs.Answers{Kind: inputs.KindSample})
	if err == nil && e.Answers.Kind != inputs.KindSample {
		err = errors.New("this content is stored as an input, not a sample")
	}
	if err == nil {
		err = a.Inputs.Confirm(e, req.Part, req.Answer, a.Clock.Now())
	}
	if err == nil && len(req.Params) > 0 {
		err = a.Inputs.SetParams(e, req.Part, req.Params)
	}
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	// Adding a sample is working on the day (solve times), as aoc samples
	// add is through its command.
	if _, _, err := solvetime.Start(a.DataDir(), year, day, solvetime.Sample, "", a.Clock.Now()); err != nil {
		a.Log.Debug("recording the day's start", "day", day, "err", err)
	}
	s.Notify(day)
	writeJSON(w, map[string]string{"id": e.ID, "short": e.Short()})
}
