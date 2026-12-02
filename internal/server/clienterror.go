package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// A dashboard error report (POST /api/client-error): the text block the
// dashboard's crash screen shows (version, time, path, user agent, message,
// stacks), logged at ERROR so `journalctl --user -u aoc-daemon` explains a
// crash nobody saw. Local only: the browser tab sends it to this daemon's log.
const (
	maxClientError    = 16 << 10    // the report text, in bytes
	clientErrorBurst  = 5           // reports logged per window
	clientErrorWindow = time.Minute // the rate limit's window
)

// clientErrLimiter caps the reports one server session (its token) logs:
// a page stuck in an error loop must not flood the journal.
type clientErrLimiter struct {
	mu      sync.Mutex
	logged  []time.Time // the window's logged reports, oldest first
	dropped int         // refused since the last logged one
}

// allow reports whether a report at now may be logged, and how many were
// refused since the last one that was.
func (l *clientErrLimiter) allow(now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.logged[:0]
	for _, t := range l.logged {
		if now.Sub(t) < clientErrorWindow {
			keep = append(keep, t)
		}
	}
	l.logged = keep
	if len(l.logged) >= clientErrorBurst {
		l.dropped++
		return false, 0
	}
	l.logged = append(l.logged, now)
	d := l.dropped
	l.dropped = 0
	return true, d
}

func (s *Server) handleClientError(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"` // render, error, rejection
		Text string `json:"text"`
	}
	// The JSON escaping of a full-size report fits in twice its size.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxClientError+1024)).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			apiError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("report over %d bytes", maxClientError))
			return
		}
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Text) > maxClientError {
		apiError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("report over %d bytes", maxClientError))
		return
	}
	if req.Text == "" {
		apiError(w, http.StatusBadRequest, errors.New("empty report"))
		return
	}
	switch req.Kind {
	case "render", "error", "rejection":
	default:
		req.Kind = "other"
	}
	ok, dropped := s.clientErrs.allow(s.App.Clock.Now())
	if !ok {
		apiError(w, http.StatusTooManyRequests, fmt.Errorf("more than %d reports a minute: not logged", clientErrorBurst))
		return
	}
	args := []any{"kind", req.Kind, "report", req.Text}
	if dropped > 0 {
		args = append(args, "dropped", dropped)
	}
	s.App.Log.Error("dashboard error", args...)
	writeJSON(w, map[string]bool{"logged": true})
}
