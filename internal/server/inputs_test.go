package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// invented inputs: a personal one (a grid), a hand-placed one, a sample.
func placeInputs(t *testing.T, r *rig) (personal, other, sample inputs.Entry) {
	t.Helper()
	st := r.s.App.Inputs
	var grid strings.Builder
	for y := 0; y < 120; y++ {
		row := strings.Repeat(".", 260)
		if y == 7 {
			row = row[:3] + "S" + row[4:]
		}
		grid.WriteString(row + "\n")
	}
	var err error
	if personal, err = st.Add(2026, 1, []byte(grid.String()), inputs.Answers{Kind: inputs.KindInput, Personal: true}); err != nil {
		t.Fatal(err)
	}
	if other, err = st.Add(2026, 1, []byte("1,-2\n3,4\n"), inputs.Answers{Kind: inputs.KindInput, Owner: "alice"}); err != nil {
		t.Fatal(err)
	}
	if sample, err = st.Add(2026, 1, []byte("ab\ncd\n"), inputs.Answers{Kind: inputs.KindSample}); err != nil {
		t.Fatal(err)
	}
	if err := st.Confirm(sample, 1, "4", r.clk.Now()); err != nil {
		t.Fatal(err)
	}
	return
}

func TestDayViewListsInputsInOrder(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	personal, other, sample := placeInputs(t, r)
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	if len(dv.Inputs) != 3 {
		t.Fatalf("%+v", dv.Inputs)
	}
	p, o, s := dv.Inputs[0], dv.Inputs[1], dv.Inputs[2]
	if p.ID != personal.ID || !p.Personal || o.ID != other.ID || o.Owner != "alice" || s.ID != sample.ID || s.Index != 1 || s.P1 == nil || s.P1.Value != "4" {
		t.Fatalf("%+v", dv.Inputs)
	}
}

func TestInputDrawerStatsAndSlices(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	personal, other, _ := placeInputs(t, r)
	var d inputDetail
	r.api("GET", "/api/day/1/inputs/"+personal.ID, nil, &d)
	if d.Total != 120 || len(d.Lines) != 50 || d.From != 0 || d.Lines[0].N != 1 || !d.Lines[0].Cut || d.Lines[0].Len != 260 || len(d.Lines[0].Text) != inputs.MaxLineView {
		t.Fatalf("slice: total %d, %d lines, first %+v", d.Total, len(d.Lines), d.Lines[0].Len)
	}
	if d.Stats == nil || d.Stats.Grid == nil || d.Stats.Grid.W != 260 || d.Stats.Grid.H != 120 || len(d.Stats.Grid.Rare) != 1 || d.Stats.Grid.Rare[0].At[0] != [2]int{3, 7} {
		t.Fatalf("stats %+v", d.Stats)
	}
	if !filepath.IsAbs(d.Path) || d.Path != personal.InputPath() || !d.Personal {
		t.Fatalf("path %q", d.Path)
	}
	// [more]: the next stretch, without stats; a short prefix finds it too.
	r.api("GET", "/api/day/1/inputs/"+personal.ID[:8]+"?from=100&n=50&stats=0", nil, &d)
	if d.Stats != nil || d.From != 100 || len(d.Lines) != 20 || d.Lines[0].N != 101 {
		t.Fatalf("more: %+v from %d, %d lines", d.Stats, d.From, len(d.Lines))
	}
	r.api("GET", "/api/day/1/inputs/"+other.ID, nil, &d)
	if d.Stats.Numbers == nil || !d.Stats.Numbers.Negatives || d.Stats.Numbers.Min != "-2" || d.Owner != "alice" {
		t.Fatalf("numbers %+v", d.Stats.Numbers)
	}

	// [copy]: the whole input, as text.
	w := r.do("GET", "/api/day/1/inputs/"+other.ID+"/raw", "127.0.0.1:8026", "", r.s.Token, nil)
	if w.Code != http.StatusOK || w.Body.String() != "1,-2\n3,4\n" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("raw: %d %q %v", w.Code, w.Body.String(), w.Header())
	}

	for _, bad := range []string{"/api/day/1/inputs/ffffffff", "/api/day/1/inputs/ab", "/api/day/40/inputs/" + other.ID, "/api/day/1/inputs/ffffffff/raw"} {
		if w := r.do("GET", bad, "127.0.0.1:8026", "", r.s.Token, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

func TestInputNamesAreWrittenToAnswersToml(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	_, other, sample := placeInputs(t, r)
	events := r.s.events.subscribe()
	var v inputView
	r.api("POST", "/api/day/1/inputs/"+sample.ID+"/names", map[string]string{"label": "edge case", "owner": ""}, &v)
	if v.Label != "edge case" || v.Kind != inputs.KindSample || v.Index != 1 {
		t.Fatalf("%+v", v)
	}
	select {
	case msg := <-events:
		if !strings.Contains(msg, `"day":1`) {
			t.Fatalf("event %s", msg)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no change event")
	}
	b, _ := os.ReadFile(filepath.Join(sample.Dir, "answers.toml"))
	if !strings.Contains(string(b), `label = "edge case"`) || !strings.Contains(string(b), `value = "4"`) {
		t.Fatalf("answers.toml:\n%s", b)
	}
	r.api("POST", "/api/day/1/inputs/"+other.ID+"/names", map[string]string{"label": "alice's", "owner": "Alice B"}, &v)
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	if dv.Inputs[1].Label != "alice's" || dv.Inputs[1].Owner != "Alice B" || dv.Inputs[2].Label != "edge case" {
		t.Fatalf("%+v", dv.Inputs)
	}
	if w := r.do("POST", "/api/day/1/inputs/"+other.ID+"/names", "127.0.0.1:8026", "", r.s.Token, map[string]string{"label": "a\nb"}); w.Code != http.StatusBadRequest {
		t.Fatalf("multi-line label: %d", w.Code)
	}
}

// Security invariant 6 for the drawer's endpoints, as for every other API
// call: the session token, a loopback Host, and no foreign Origin.
func TestInputEndpointsNeedTheUsersTab(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	_, other, _ := placeInputs(t, r)
	base := "/api/day/1/inputs/" + other.ID
	reqs := []struct{ method, path string }{{"GET", base}, {"GET", base + "/raw"}, {"POST", base + "/names"}}
	body := map[string]string{"label": "x"}
	for _, q := range reqs {
		name := fmt.Sprintf("%s %s", q.method, q.path)
		if w := r.do(q.method, q.path, "127.0.0.1:8026", "", "", body); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "3,4") {
			t.Errorf("%s without token: %d", name, w.Code)
		}
		if w := r.do(q.method, q.path, "127.0.0.1:8026", "", "nope", body); w.Code != http.StatusUnauthorized {
			t.Errorf("%s wrong token: %d", name, w.Code)
		}
		if w := r.do(q.method, q.path, "127.0.0.1:8026", "https://evil.example", r.s.Token, body); w.Code != http.StatusForbidden {
			t.Errorf("%s foreign origin: %d", name, w.Code)
		}
		if w := r.do(q.method, q.path, "evil.example:8026", "", r.s.Token, body); w.Code != http.StatusForbidden {
			t.Errorf("%s foreign host: %d", name, w.Code)
		}
	}
	if e, _ := r.s.App.Inputs.Find(2026, 1, other.ID); e.Answers.Label != "" {
		t.Fatalf("a refused request wrote the label: %+v", e.Answers)
	}
}
