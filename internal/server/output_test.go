package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// A run's output is recorded and served for the dashboard; only ids of the
// day's runs are served.
func TestRunOutputIsServed(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"printf '\\\\033[31mred\\\\033[0m\\\\n' >&2; echo 41\"\n"), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -repo " + repo}, &res)
	if res.Code != 0 || !strings.Contains(res.Stderr, "\x1b[31mred") {
		t.Fatalf("run: %+v (stderr is passed through)", res)
	}
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	if len(dv.Runs) == 0 || !dv.Runs[0].Output {
		t.Fatalf("runs: %+v", dv.Runs)
	}
	var out struct {
		Run    string       `json:"run"`
		Chunks []runs.Chunk `json:"chunks"`
	}
	r.api("GET", "/api/day/1/runs/"+dv.Runs[0].ID+"/output", nil, &out)
	streams := map[string]string{}
	for _, c := range out.Chunks {
		streams[c.Stream] += c.Data
	}
	if out.Run != dv.Runs[0].ID || streams["err"] != "\x1b[31mred\x1b[0m\n" || streams["out"] != "41\n" {
		t.Fatalf("output: %+v", out)
	}
	for _, id := range []string{"nope", "..%2F..%2Fprofile", dv.Runs[0].ID + "x"} {
		if w := r.do("GET", "/api/day/1/runs/"+id+"/output", "127.0.0.1:8026", "", r.s.Token, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
}
