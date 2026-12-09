package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// handleRunOutput serves what a run printed. The id must be one of the
// day's runs, so nothing from the request reaches a path.
//
// Without view: the whole recording as {run, chunks} (the replay), written
// as it is read. With view (all, out, err, build: runs.OutputViews), a
// viewer reads it in pages:
//
//	?view=all                        the index: lines per page, counts, v
//	?view=all&page=K&v=V             page K's text and its first line
//	?view=all&search=Q&from=N[&dir=prev]&v=V
//	                                 the next (previous) line matching Q
//	                                 after (before) line N; -1: none
//
// v is the index's version: a page or search of a recording that changed
// since (pruned) is refused with 409, and the viewer reads the index
// again. Every read keeps the recording from being pruned for a while.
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
		path := runs.OutputPath(a.Runs.Root, year, day, rec.ID)
		s.outputs.touch(path, time.Now())
		q := r.URL.Query()
		view := q.Get("view")
		if view == "" {
			writeWholeOutput(w, rec.ID, path)
			return
		}
		if _, ok := runs.OutputViews[view]; !ok {
			apiError(w, http.StatusBadRequest, errors.New("view: all, out, err or build"))
			return
		}
		s.serveOutputView(w, q, path, view)
		return
	}
	apiError(w, http.StatusNotFound, errors.New("no such run"))
}

// writeWholeOutput writes {run, chunks} chunk by chunk as the file is read.
func writeWholeOutput(w http.ResponseWriter, id, path string) {
	w.Header().Set("Content-Type", "application/json")
	head, _ := json.Marshal(id)
	w.Write([]byte(`{"run":` + string(head) + `,"chunks":[`))
	first := true
	err := runs.EachChunk(path, func(c runs.Chunk) error {
		b, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if !first {
			w.Write([]byte{','})
		}
		first = false
		_, err = w.Write(b)
		return err
	})
	w.Write([]byte("]"))
	if err != nil {
		// Mid-answer: the status is sent already; the error is a field.
		msg, _ := json.Marshal(err.Error())
		w.Write([]byte(`,"error":` + string(msg)))
	}
	w.Write([]byte("}\n"))
}

// outputIndexJSON is a view's index as the viewer gets it.
type outputIndexJSON struct {
	V        string `json:"v"`
	Pages    []int  `json:"pages"` // lines per page
	Lines    int    `json:"lines"`
	Bytes    int64  `json:"bytes"`
	Recorded int64  `json:"recorded"`
	Cut      bool   `json:"cut,omitempty"`
	Trimmed  int64  `json:"trimmed,omitempty"`
	Writes   int    `json:"writes"`
}

func (s *Server) serveOutputView(w http.ResponseWriter, q map[string][]string, path, view string) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	_, hasPage := q["page"]
	_, hasSearch := q["search"]
	idx, err := s.outputs.idx.Get(path, view)
	if errors.Is(err, fs.ErrNotExist) {
		if hasPage || hasSearch {
			apiError(w, http.StatusConflict, errors.New("the recording changed; read the index again"))
			return
		}
		writeJSON(w, outputIndexJSON{Pages: []int{}})
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	if (hasPage || hasSearch) && get("v") != idx.Version() {
		apiError(w, http.StatusConflict, errors.New("the recording changed; read the index again"))
		return
	}
	switch {
	case hasPage:
		k, err := strconv.Atoi(get("page"))
		if err != nil || k < 0 || k >= len(idx.Pages) {
			apiError(w, http.StatusBadRequest, errors.New("page: 0 to the index's last"))
			return
		}
		text, err := runs.ReadOutputPage(path, view, idx, k)
		if err != nil {
			apiError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, map[string]any{"page": k, "first": idx.FirstLine(k), "text": text})
	case hasSearch:
		from, err := strconv.Atoi(get("from"))
		if err != nil {
			from = -1
		}
		line, err := runs.SearchOutput(path, view, idx, get("search"), from, get("dir") == "prev")
		if err != nil {
			apiError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, map[string]int{"line": line})
	default:
		out := outputIndexJSON{V: idx.Version(), Pages: make([]int, len(idx.Pages)), Lines: idx.Lines, Bytes: idx.Bytes,
			Recorded: idx.Recorded, Cut: idx.Cut, Trimmed: idx.Trimmed, Writes: idx.Writes}
		for i, p := range idx.Pages {
			out.Pages[i] = p.Lines
		}
		writeJSON(w, out)
	}
}

// outputViews remembers which recordings a dashboard read lately: pruning
// leaves them alone, so a viewer's page offsets stay valid while it is
// open (a viewer asks for pages as it scrolls, which renews it).
type outputViews struct {
	mu   sync.Mutex
	seen map[string]time.Time
	idx  runs.OutputIndexes // indexes of recordings read in pages
}

// viewHold is how long a read keeps a recording from being pruned.
const viewHold = 30 * time.Minute

func (v *outputViews) touch(path string, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen == nil {
		v.seen = map[string]time.Time{}
	}
	v.seen[path] = now
	for p, at := range v.seen {
		if now.Sub(at) > viewHold {
			delete(v.seen, p)
		}
	}
}

func (v *outputViews) busy(path string, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	at, ok := v.seen[path]
	return ok && now.Sub(at) <= viewHold
}

// pruneEvery is how often the daemon trims old recordings.
const pruneEvery = time.Hour

// OutputBusy reports recordings a dashboard is viewing (runs.PruneOutputs'
// busy), on the wall clock.
func (s *Server) OutputBusy(path string) bool { return s.outputs.busy(path, time.Now()) }

// pruneOutputs trims old recordings in the background (runs.PruneYears):
// soon after the start, then hourly. Wall time throughout: it is about
// files' ages, not the puzzle calendar.
func (s *Server) pruneOutputs(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		res, err := runs.PruneYears(s.App.Runs.Root, runs.PruneKeep, s.OutputBusy, time.Now())
		if err != nil {
			s.App.Log.Info("pruning run output", "err", err)
		}
		if res.Trimmed > 0 {
			s.App.Log.Info("run output pruned", "recordings", res.Trimmed, "freed", runs.HumanBytes(res.Saved), "in_use", res.Busy, "latest_kept", res.Latest, "correct_kept", res.Correct)
		}
		t.Reset(pruneEvery)
	}
}
