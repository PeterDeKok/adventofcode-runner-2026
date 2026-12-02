package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// A dashboard crash lands in the daemon's log at ERROR, from the user's tab
// only, bounded in size and in rate.
func TestDashboardErrorsReachTheLog(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1))
	var log bytes.Buffer
	r.s.App.Log = slog.New(slog.NewTextHandler(&log, nil))
	const host, origin = "127.0.0.1:8026", "http://127.0.0.1:8026"
	report := "aoc dashboard error (render)\nmessage: TypeError: invented is undefined\njs stack:\nInvented@http://127.0.0.1:8026/assets/app.js:1:2"
	post := func(origin, token string, body any) int {
		t.Helper()
		return r.do("POST", "/api/client-error", host, origin, token, body).Code
	}

	// Only the user's tab: no token, a wrong one, or a foreign origin is refused.
	if c := post(origin, "", map[string]string{"kind": "render", "text": report}); c != http.StatusUnauthorized {
		t.Errorf("no token: %d", c)
	}
	if c := post(origin, "nope", map[string]string{"kind": "render", "text": report}); c != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", c)
	}
	if c := post("https://evil.example", r.s.Token, map[string]string{"kind": "render", "text": report}); c != http.StatusForbidden {
		t.Errorf("foreign origin: %d", c)
	}
	if log.Len() != 0 {
		t.Fatalf("a refused report was logged: %s", log.String())
	}

	// Accepted: one ERROR record with the report.
	if c := post(origin, r.s.Token, map[string]string{"kind": "render", "text": report}); c != http.StatusOK {
		t.Fatalf("report: %d", c)
	}
	got := log.String()
	for _, want := range []string{"level=ERROR", `msg="dashboard error"`, "kind=render", "TypeError: invented is undefined"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q: %s", want, got)
		}
	}

	// Size: the text is capped at 16 KiB, and so is the body around it.
	log.Reset()
	if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": strings.Repeat("x", maxClientError+1)}); c != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized text: %d", c)
	}
	if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": strings.Repeat("\x01", maxClientError)}); c != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: %d", c)
	}
	if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": ""}); c != http.StatusBadRequest {
		t.Errorf("empty report: %d", c)
	}
	if log.Len() != 0 {
		t.Fatalf("a refused report was logged: %s", log.String())
	}
	// An unknown kind is logged as "other", not as the sender's string.
	if c := post(origin, r.s.Token, map[string]string{"kind": "level=INFO", "text": "invented"}); c != http.StatusOK {
		t.Fatalf("odd kind: %d", c)
	}
	if !strings.Contains(log.String(), "kind=other") {
		t.Errorf("kind not normalised: %s", log.String())
	}

	// Rate: five a minute (two are in this window already); the rest are
	// refused, and the next logged one says how many were.
	log.Reset()
	for i := 0; i < 3; i++ {
		if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": "invented"}); c != http.StatusOK {
			t.Fatalf("report %d: %d", i, c)
		}
	}
	for i := 0; i < 2; i++ {
		if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": "invented"}); c != http.StatusTooManyRequests {
			t.Errorf("over the limit: %d", c)
		}
	}
	if n := strings.Count(log.String(), "dashboard error"); n != 3 {
		t.Errorf("%d logged, want 3: %s", n, log.String())
	}
	r.clk.Advance(time.Minute)
	log.Reset()
	if c := post(origin, r.s.Token, map[string]string{"kind": "error", "text": "invented"}); c != http.StatusOK {
		t.Fatalf("after the window: %d", c)
	}
	if !strings.Contains(log.String(), "dropped=2") {
		t.Errorf("dropped count missing: %s", log.String())
	}
}

// The crash screen knows the version without the API.
func TestPageCarriesTheVersion(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1))
	w := r.do("GET", "/", "127.0.0.1:8026", "", "", nil)
	if !strings.Contains(w.Body.String(), `<meta name="aoc-version" content="aoc `) {
		t.Errorf("version not in the page: %s", w.Body.String())
	}
}
