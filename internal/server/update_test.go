package server

import (
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update/updatetest"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// The dashboard can check, install (major versions only when confirmed) and
// restart into the new binary with the same session token.
func TestDashboardUpdate(t *testing.T) {
	oldV, oldC := version.Version, version.Channel
	version.Version, version.Channel = "v1.0.0", "release"
	t.Cleanup(func() { version.Version, version.Channel = oldV, oldC })
	rs := updatetest.New(t)
	r := newRig(t, calendar.Unlock(2026, 1))
	r.s.App.UpdateURL = rs.URL
	r.s.UpdateExe = updatetest.Exe(t, "v1.0.0")
	restarted := make(chan string, 1)
	r.s.ReExec = func(tok string) error { restarted <- tok; return nil }

	var u updateView
	r.api("GET", "/api/update", nil, &u)
	if !u.Release || u.Available || u.Latest != "" || u.Mode != "auto" || len(u.Windows) != 1 {
		t.Fatalf("initial: %+v", u)
	}
	rs.Publish("v2.0.0")
	r.api("POST", "/api/update/check", nil, &u)
	if !u.Available || !u.Major || !strings.Contains(u.Waiting, "major") {
		t.Fatalf("after check: %+v", u)
	}
	if w := r.do("POST", "/api/update/apply", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]bool{}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "confirm") {
		t.Fatalf("major without confirmation: %d %s", w.Code, w.Body)
	}
	// Not while a command runs.
	r.s.cmdMu.Lock()
	r.s.running = &runningCmd{Args: []string{"run", "1"}, Started: time.Now(), cancel: func(error) {}}
	r.s.cmdMu.Unlock()
	if w := r.do("POST", "/api/update/apply", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]bool{"major": true}); w.Code != http.StatusConflict {
		t.Fatalf("installed while busy: %d", w.Code)
	}
	if w := r.do("POST", "/api/restart", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil); w.Code != http.StatusConflict {
		t.Fatalf("restarted while busy: %d", w.Code)
	}
	r.s.cmdMu.Lock()
	r.s.running = nil
	r.s.cmdMu.Unlock()

	r.api("POST", "/api/update/apply", map[string]bool{"major": true}, &u)
	if u.Restart != "v2.0.0" || !u.CanReExec {
		t.Fatalf("after install: %+v", u)
	}
	if out, _ := exec.Command(r.s.UpdateExe).Output(); !strings.Contains(string(out), "aoc v2.0.0 ") {
		t.Fatalf("binary not replaced: %s", out)
	}
	r.api("POST", "/api/restart", nil, nil)
	select {
	case tok := <-restarted:
		if tok != r.s.Token {
			t.Fatalf("restart passed token %q", tok)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no restart")
	}
	// Foreign origins cannot trigger any of it.
	for _, p := range []string{"/api/update/check", "/api/update/apply", "/api/restart"} {
		if w := r.do("POST", p, "127.0.0.1:8026", "https://evil.example", r.s.Token, nil); w.Code != http.StatusForbidden {
			t.Errorf("%s from a foreign origin: %d", p, w.Code)
		}
	}
}
