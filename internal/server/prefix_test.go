package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// The command bar resolves prefixes like the CLI: the command runs under
// its full name, a prefix of a refused command is refused, and an
// ambiguous or full-name-only prefix gets the CLI's error.
func TestCommandBarPrefixes(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Minute))
	var resp commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fet 2"}, &resp)
	if resp.Code != 0 || strings.Join(resp.Args, " ") != "fetch 2" {
		t.Fatalf("fet 2: %+v", resp)
	}
	if w := r.do("POST", "/api/command", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]string{"line": "dae stat"}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "`daemon` is not available here") {
		t.Fatalf("dae stat: %d %s", w.Code, w.Body.String())
	}
	r.api("POST", "/api/command", map[string]string{"line": "sub 2"}, &resp)
	if resp.Code != 2 || !strings.Contains(resp.Stderr, "type the full name") {
		t.Fatalf("sub 2: %+v", resp)
	}
	r.api("POST", "/api/command", map[string]string{"line": "ru 2"}, &resp)
	if resp.Code != 2 || !strings.Contains(resp.Stderr, "ambiguous: run, runs") {
		t.Fatalf("ru 2: %+v", resp)
	}
}
