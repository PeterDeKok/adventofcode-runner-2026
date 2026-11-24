package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// The dashboard's [edit] and [drop] on a sample: the command lines it sends
// (a quoted answer with a space), and the sample's last run following the
// corrected answer.
func TestSampleEditAndDropFromTheDashboard(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	var added struct {
		ID    string `json:"id"`
		Short string `json:"short"`
	}
	r.api("POST", "/api/day/1/samples", map[string]any{"part": 1, "input": "x y\n", "answer": "a c"}, &added)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 'a b'\"\n"), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -samples -repo " + repo}, &res)

	mine := func() *sampleView {
		var dv dayView
		r.api("GET", "/api/day/1", nil, &dv)
		for i, s := range dv.Samples {
			if s.ID == added.ID && s.Part == 1 {
				return &dv.Samples[i]
			}
		}
		return nil
	}
	s := mine()
	if s == nil || s.Last == nil || s.Last.Verdict != runs.Wrong {
		t.Fatalf("before: %+v (%+v)", s, res)
	}

	r.api("POST", "/api/command", map[string]string{"line": "samples confirm -day 1 -part 1 -answer='a b' " + added.Short}, &res)
	if res.Code != 0 {
		t.Fatalf("confirm: %+v", res)
	}
	if s = mine(); s == nil || s.Expected != "a b" || s.Last == nil || s.Last.Verdict != runs.Correct || s.Last.Expected != "a b" {
		t.Fatalf("after edit: %+v %+v", s, s.Last)
	}

	r.api("POST", "/api/command", map[string]string{"line": "samples reject -day 1 -part 1 " + added.Short}, &res)
	if res.Code != 0 {
		t.Fatalf("reject: %+v", res)
	}
	if s = mine(); s != nil {
		t.Fatalf("dropped sample still listed: %+v", s)
	}
}
