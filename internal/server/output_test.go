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

	// In pages: replace the recording with a long one (as a run printing
	// for a while would leave), then read it as the viewer does.
	id := dv.Runs[0].ID
	path := runs.OutputPath(r.s.App.Runs.Root, 2026, 1, id)
	rec := runs.NewRecorder(r.s.App.Runs.Root, 2026, 1, id, runs.OutputCapMaxMiB<<20)
	for i := range 40000 {
		rec.Write(runs.StreamErr, time.Duration(i), []byte(fmt.Sprintf("line %05d %s\n", i, map[bool]string{true: "found", false: "-"}[i == 31234])))
	}
	rec.Write(runs.StreamOut, time.Hour, []byte("41\n"))
	rec.Close()
	base := "/api/day/1/runs/" + id + "/output"
	var idx struct {
		V      string `json:"v"`
		Pages  []int  `json:"pages"`
		Lines  int    `json:"lines"`
		Writes int    `json:"writes"`
	}
	r.api("GET", base+"?view=all", nil, &idx)
	if idx.Lines != 40001 || len(idx.Pages) < 2 || idx.Writes != 40001 || idx.V == "" {
		t.Fatalf("index: %+v", idx)
	}
	var pg struct {
		Page  int    `json:"page"`
		First int    `json:"first"`
		Text  string `json:"text"`
	}
	last := len(idx.Pages) - 1
	r.api("GET", fmt.Sprintf("%s?view=all&page=%d&v=%s", base, last, idx.V), nil, &pg)
	if lines := strings.Split(strings.TrimSuffix(pg.Text, "\n"), "\n"); pg.First+len(lines) != 40001 || lines[len(lines)-1] != "41" {
		t.Fatalf("last page: first %d, %d lines, ends %q", pg.First, len(lines), pg.Text[max(0, len(pg.Text)-20):])
	}
	var found struct {
		Line int `json:"line"`
	}
	r.api("GET", base+"?view=all&search=FOUND&from=0&v="+idx.V, nil, &found)
	if found.Line != -1 {
		t.Fatalf("capitals match case: %d", found.Line)
	}
	for q, code := range map[string]int{
		"?view=nope": http.StatusBadRequest, "?view=all&page=0&v=old": http.StatusConflict,
		"?view=all&page=99999&v=" + idx.V: http.StatusBadRequest,
	} {
		if w := r.do("GET", base+q, "127.0.0.1:8026", "", r.s.Token, nil); w.Code != code {
			t.Errorf("%s: %d, want %d", q, w.Code, code)
		}
	}
	var errIdx struct {
		V string `json:"v"`
	}
	r.api("GET", base+"?view=err", nil, &errIdx)
	r.api("GET", base+"?view=err&search=found&from=-1&v="+errIdx.V, nil, &found)
	if found.Line != 31234 {
		t.Fatalf("search: %d", found.Line)
	}
	if !r.s.OutputBusy(path) || r.s.OutputBusy(path+"x") {
		t.Fatal("a recording just read must not be pruned")
	}
	// The whole recording, as the replay reads it, written as it is read.
	r.api("GET", base, nil, &out)
	if len(out.Chunks) != 40001 || out.Chunks[40000].Data != "41\n" {
		t.Fatalf("whole: %d chunks", len(out.Chunks))
	}
}
