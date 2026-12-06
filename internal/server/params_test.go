package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// The dashboard's sample form with params: add with params, the view
// shows them on the sample and its runs ("sample 1 · steps=6"), an edit
// replaces them (or keeps them when it sends none), and bad ones are
// refused before anything is written.
func TestSampleParamsFromTheDashboard(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	var added struct {
		ID    string `json:"id"`
		Short string `json:"short"`
	}
	r.api("POST", "/api/day/1/samples", map[string]any{"part": 1, "input": "grid\n", "answer": "sample-6", "params": map[string]string{"steps": "6"}}, &added)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = 'echo \"$AOC_INPUT_KIND-$AOC_PARAM_STEPS\"'\n"), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -samples -repo " + repo}, &res)

	mine := func() (*sampleView, dayView) {
		var dv dayView
		r.api("GET", "/api/day/1", nil, &dv)
		for i, s := range dv.Samples {
			if s.ID == added.ID && s.Part == 1 {
				return &dv.Samples[i], dv
			}
		}
		return nil, dv
	}
	s, dv := mine()
	if s == nil || s.Params["steps"] != "6" || s.Last == nil || s.Last.Answer != "sample-6" || s.Last.Params["steps"] != "6" {
		t.Fatalf("after the run: %+v %+v (%+v)", s, s.Last, res)
	}
	labelled := false
	for _, run := range dv.Runs {
		if run.Input == added.ID {
			labelled = strings.HasSuffix(run.Label, " · steps=6")
		}
	}
	if !labelled {
		t.Fatalf("run label: %+v", dv.Runs)
	}
	samples := len(dv.Samples)

	// An edit with params replaces them; part 2 gets its own.
	edit := func(body map[string]any) int {
		return r.do("POST", "/api/day/1/inputs/"+added.ID+"/edit", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, body).Code
	}
	if c := edit(map[string]any{"input": "grid\n", "p1": "sample-6", "p2": "50", "params": map[string]any{"p1": map[string]string{"steps": "7"}, "p2": map[string]string{"steps": "10"}}}); c != http.StatusOK {
		t.Fatal(c)
	}
	if s, _ = mine(); s.Params["steps"] != "7" || s.Last.Params["steps"] != "6" {
		t.Fatalf("after the edit: %+v (last %+v)", s.Params, s.Last.Params)
	}
	// Without params the edit keeps them.
	if c := edit(map[string]any{"input": "grid\n", "p1": "sample-6", "p2": "51"}); c != http.StatusOK {
		t.Fatal(c)
	}
	if s, _ = mine(); s.Params["steps"] != "7" {
		t.Fatalf("an edit without params dropped them: %+v", s.Params)
	}
	// Bad params: refused, nothing changes.
	for _, bad := range []map[string]any{
		{"input": "grid\n", "p1": "sample-6", "p2": "51", "params": map[string]any{"p1": map[string]string{"Steps": "1"}}},
		{"input": "grid\n", "p1": "sample-6", "p2": "", "params": map[string]any{"p2": map[string]string{"steps": "1"}}},
	} {
		if c := edit(bad); c != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, c)
		}
	}
	if w := r.do("POST", "/api/day/1/samples", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token,
		map[string]any{"part": 1, "input": "other\n", "answer": "1", "params": map[string]string{"x": "a\nb"}}); w.Code != http.StatusBadRequest {
		t.Errorf("add with a bad value: %d", w.Code)
	}
	if s, dv = mine(); s.Params["steps"] != "7" || len(dv.Samples) != samples+1 {
		t.Fatalf("a refused change changed something: %+v, %d samples", s.Params, len(dv.Samples))
	}
}
