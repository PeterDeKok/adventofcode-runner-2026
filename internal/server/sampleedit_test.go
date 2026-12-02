package server

import (
	"os"
	"path/filepath"
	"strings"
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

// The drawer's [edit] with new text: a new sample whose original text is
// the old one's (the story finds the badge's block by it), the old one in
// the declined list with what replaced it, its past run labelled as such;
// text of another sample is refused; [restore] brings the old one back.
func TestSampleTextEditFromTheDashboard(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	var first, second struct {
		ID    string `json:"id"`
		Short string `json:"short"`
	}
	r.api("POST", "/api/day/1/samples", map[string]any{"part": 1, "input": "1 2\n", "answer": "3"}, &first)
	r.api("POST", "/api/day/1/samples", map[string]any{"part": 1, "input": "5 5\n", "answer": "10"}, &second)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 3\"\n"), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -samples -repo " + repo}, &res)

	var edited struct {
		ID       string `json:"id"`
		Replaced bool   `json:"replaced"`
	}
	r.api("POST", "/api/day/1/inputs/"+first.Short+"/edit", map[string]any{"input": "1 2\r\n3\n\n", "p1": "6"}, &edited)
	if !edited.Replaced || edited.ID == first.ID {
		t.Fatalf("%+v", edited)
	}
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	var mine *sampleView
	for i, s := range dv.Samples {
		if s.ID == first.ID {
			t.Fatalf("the old text is still a sample: %+v", s)
		}
		if s.ID == edited.ID {
			mine = &dv.Samples[i]
		}
	}
	if mine == nil || mine.Input != "1 2\n3\n" || mine.Original != "1 2\n" || mine.Expected != "6" || mine.Provenance != "confirmed" {
		t.Fatalf("%+v", mine)
	}
	if len(dv.Declined) != 1 || dv.Declined[0].ID != first.ID || dv.Declined[0].How != "edited" || dv.Declined[0].ReplacedBy != edited.ID[:10] || dv.Declined[0].P1 == nil {
		t.Fatalf("%+v", dv.Declined)
	}
	for _, in := range dv.Inputs {
		if in.ID == first.ID {
			t.Fatal("the old text is still in the inputs list")
		}
	}
	found := false
	for _, run := range dv.Runs {
		if run.Input == first.ID {
			found = true
			if run.Label != "sample "+first.ID[:6]+" (edited)" {
				t.Fatalf("label %q", run.Label)
			}
		}
	}
	if !found {
		t.Fatal("the old sample's run is gone")
	}

	if w := r.do("POST", "/api/day/1/inputs/"+edited.ID+"/edit", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token,
		map[string]any{"input": "5 5", "p1": "1"}); w.Code != 400 || !strings.Contains(w.Body.String(), "already sample") {
		t.Fatalf("duplicate: %d %s", w.Code, w.Body.String())
	}

	r.api("POST", "/api/command", map[string]string{"line": "samples restore -day 1 " + first.Short}, &res)
	if res.Code != 0 {
		t.Fatalf("restore: %+v", res)
	}
	r.api("GET", "/api/day/1", nil, &dv)
	if len(dv.Declined) != 0 || len(dv.Samples) != 4 { // the fetched suggestion, the two added, the edited copy
		t.Fatalf("after restore: %+v %+v", dv.Declined, dv.Samples)
	}
}
