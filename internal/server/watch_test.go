package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// watchRig is a rig with day 1 fetched and a repo whose day 1 prints the
// content of d01/answer; while a file "slow" exists in the repo's root
// (which the watcher does not look at), it first says so (waitStarted)
// and sleeps.
func watchRig(t *testing.T) (*rig, string) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	if res.Code != 0 {
		t.Fatalf("fetch: %+v", res)
	}
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "if [ -f slow ]; then touch '`+filepath.Join(repo, "started")+`'; sleep 30; fi; cat d01/answer"
`), 0o644)
	os.MkdirAll(filepath.Join(repo, "d01"), 0o755)
	os.WriteFile(filepath.Join(repo, "d01", "answer"), []byte("41\n"), 0o644)
	r.s.App.Config.Profile.Repo = repo
	r.s.watches.opts = watch.Options{Debounce: 30 * time.Millisecond, Poll: 20 * time.Millisecond}
	return r, repo
}

// dayUntil polls the day view until ok says so.
func (r *rig) dayUntil(what string, ok func(dayView) bool) dayView {
	r.t.Helper()
	var dv dayView
	for deadline := time.Now().Add(15 * time.Second); ; {
		r.api("GET", "/api/day/1", nil, &dv)
		if ok(dv) {
			return dv
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%s: never happened (watch %+v)", what, dv.Watch)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func watchRuns(t *testing.T, r *rig) []runs.Record {
	t.Helper()
	recs, _, err := r.s.App.Runs.Read(2026, 1)
	if err != nil {
		t.Fatal(err)
	}
	var out []runs.Record
	for _, rec := range recs {
		if rec.Trigger == runs.TriggerWatch {
			out = append(out, rec)
		}
	}
	return out
}

// The dashboard's toggle: watch runs are recorded as such, the submit box
// follows the current code and says when the code changed since, and runs
// whose answer would be refused are marked.
func TestWatchFromTheDashboard(t *testing.T) {
	r, repo := watchRig(t)
	var resp struct {
		Watch *watch.Status `json:"watch"`
	}
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "on": true}, &resp)
	if resp.Watch == nil || !resp.Watch.Dashboard || resp.Watch.Part != 1 {
		t.Fatalf("toggle on: %+v", resp.Watch)
	}
	dv := r.dayUntil("the first watch run", func(dv dayView) bool { return dv.Watch != nil && dv.Watch.Runs == 1 })
	last := dv.Watch.Last
	if last.Input == nil || last.Input.Answer != "41" || last.Samples == 0 || last.Code != dv.CodeHash || dv.CodeHash == "" {
		t.Fatalf("result %+v (code now %q)", last, dv.CodeHash)
	}
	p1 := dv.Parts[0]
	if p1.DefaultAnswer != "41" || !p1.FromWatch || p1.Stale {
		t.Fatalf("submit card: %+v", p1)
	}
	if ws := watchRuns(t, r); len(ws) < 2 || !ws[len(ws)-1].Personal || ws[len(ws)-1].Code != dv.CodeHash {
		t.Fatalf("watch runs: %+v", ws)
	}

	// The code now fails: the box keeps 41, from code that changed since.
	os.WriteFile(filepath.Join(repo, "d01", "answer"), nil, 0o644)
	dv = r.dayUntil("the run after the edit", func(dv dayView) bool { return dv.Watch.Runs == 2 })
	if in := dv.Watch.Last.Input; in == nil || in.Verdict != runs.Failed {
		t.Fatalf("after the edit: %+v", dv.Watch.Last)
	}
	if p1 := dv.Parts[0]; p1.DefaultAnswer != "41" || !p1.Stale {
		t.Fatalf("submit card after the edit: %+v", p1)
	}

	// 41 turns out wrong: every run that answered it is marked.
	r.s.App.Submissions.Append(submissions.Record{Year: 2026, Day: 1, Part: 1, Answer: "41", Outcome: submissions.Wrong, Hint: "too_high", At: time.Now()})
	r.api("GET", "/api/day/1", nil, &dv)
	marked := 0
	for _, rv := range dv.Runs {
		if rv.Personal && rv.Answer == "41" {
			if rv.Refused != "known wrong" {
				t.Fatalf("run #%d not marked: %+v", rv.Seq, rv)
			}
			marked++
		}
	}
	if marked == 0 {
		t.Fatal("no run of 41 to mark")
	}

	// A save during a slow watch run starts it; a command that runs code
	// cancels it (recorded as cancelled by the watcher, no result) and runs
	// at once.
	os.WriteFile(filepath.Join(repo, "slow"), nil, 0o644)
	os.WriteFile(filepath.Join(repo, "d01", "answer"), []byte("43\n"), 0o644)
	r.dayUntil("the slow watch run", func(dv dayView) bool { return dv.Watch.State == watch.StateSamples })
	// The state says samples before the sample's process is up; cancelled
	// before that, the watch run records nothing. The process is another
	// one: polling for its marker is all there is.
	waitStarted(t, repo)
	before := len(watchRuns(t, r))
	os.Remove(filepath.Join(repo, "slow"))
	start := time.Now()
	res := r.s.RunCommand(context.Background(), []string{"run", "1", "-p", "1"})
	if res.Code != 0 || time.Since(start) > 10*time.Second {
		t.Fatalf("command: %+v after %s", res, time.Since(start))
	}
	dv = r.dayUntil("the watcher idle again", func(dv dayView) bool { return dv.Watch.State == watch.StateIdle })
	ws := watchRuns(t, r)
	if n := len(ws); n != before+1 || dv.Watch.Runs != 2 {
		t.Fatalf("the cancelled watch run: %d watch runs (was %d), %d results", n, before, dv.Watch.Runs)
	}
	if last := ws[len(ws)-1]; last.Verdict != runs.Cancelled || last.Reason != runs.ReasonWatcher || last.Answer != "" {
		t.Fatalf("the cancelled watch run: %+v", last)
	}

	// From the command bar, the toggle does it.
	if w := r.do("POST", "/api/command", "127.0.0.1:8026", "", r.s.Token, map[string]string{"line": "run 1 -watch"}); w.Code != http.StatusBadRequest {
		t.Fatalf("run -watch from the dashboard: %d %s", w.Code, w.Body.String())
	}

	// The dashboard's mode switch: the watcher takes the mode and runs the
	// code once in it (its baseline is per mode); an unknown mode is refused.
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "mode": "draw", "on": true}, &resp)
	if resp.Watch == nil || resp.Watch.Mode != "draw" {
		t.Fatalf("mode switch: %+v", resp.Watch)
	}
	r.dayUntil("the draw run", func(dv dayView) bool { return dv.Watch.Runs == 3 })
	if ws := watchRuns(t, r); ws[len(ws)-1].Variant != "draw" || ws[len(ws)-2].Variant != "draw" {
		t.Fatalf("watch runs after the switch: %+v", ws[len(ws)-2:])
	}
	if w := r.do("POST", "/api/watch", "127.0.0.1:8026", "", r.s.Token, map[string]any{"day": 1, "part": 1, "mode": "fast", "on": true}); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown mode: %d %s", w.Code, w.Body.String())
	}

	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "on": false}, &resp)
	r.api("GET", "/api/day/1", nil, &dv)
	if dv.Watch != nil || resp.Watch != nil {
		t.Fatalf("still watching after the toggle went off: %+v", dv.Watch)
	}
}

// follow opens a follow stream as `aoc run -watch` does.
func follow(t *testing.T, r *rig, body any) (*bufio.Scanner, func()) {
	t.Helper()
	ts := httptest.NewServer(r.h)
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+"/api/watch/follow", bytes.NewReader(b))
	req.Header.Set("X-AOC-Token", r.s.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("follow: %v %v", resp, err)
	}
	return bufio.NewScanner(resp.Body), func() { cancel(); resp.Body.Close(); ts.Close() }
}

// The CLI's follow stream: it starts a watcher, sees its runs, and the
// watcher stops when the CLI lets go, unless the dashboard holds it.
func TestWatchFollow(t *testing.T) {
	r, _ := watchRig(t)
	detached := make(chan *watch.Session, 4)
	r.s.watches.detached = func(w *watch.Session) { detached <- w }
	letGo := func() *watch.Session {
		t.Helper()
		select {
		case w := <-detached:
			return w
		case <-time.After(10 * time.Second):
			t.Fatal("the follower never let go")
		}
		return nil
	}
	sc, done := follow(t, r, map[string]any{"year": 2026, "day": 1, "part": 1})
	if !sc.Scan() {
		t.Fatal("no first line")
	}
	var first struct {
		Created bool          `json:"created"`
		Status  *watch.Status `json:"status"`
	}
	json.Unmarshal(sc.Bytes(), &first)
	if !first.Created || first.Status == nil || first.Status.Clients != 1 {
		t.Fatalf("first line %s", sc.Bytes())
	}
	for sc.Scan() {
		var ev watch.Event
		json.Unmarshal(sc.Bytes(), &ev)
		if ev.Result != nil {
			if ev.Result.Input == nil || ev.Result.Input.Answer != "41" {
				t.Fatalf("result %+v", ev.Result)
			}
			break
		}
	}
	done()
	w := letGo()
	select {
	case <-w.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the watcher outlived its only client")
	}
	if why := w.Stopped(); why != "the last client detached" {
		t.Fatalf("stopped: %q", why)
	}

	// Held by the dashboard, it survives the client; a second follower
	// joins the same watcher.
	var resp struct {
		Watch *watch.Status `json:"watch"`
	}
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "on": true}, &resp)
	sc, done = follow(t, r, map[string]any{"year": 2026, "day": 1, "part": 1})
	sc.Scan()
	json.Unmarshal(sc.Bytes(), &first)
	if first.Created || !first.Status.Dashboard {
		t.Fatalf("joined: %s", sc.Bytes())
	}
	done()
	// Let go: had that stopped the watcher, it would say so after the
	// dashboard turns it off (the first reason given is kept).
	w = letGo()
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "on": false}, &resp)
	if why := w.Stopped(); why != "turned off in the dashboard" {
		t.Fatalf("the dashboard's watcher stopped with a client: %q", why)
	}
}

// A watch run's runs reach the dashboard as they are recorded, not when the
// cycle ends: with a slow second sample, the first one's event comes while
// the second still runs (else the run list stays old until a refresh).
func TestWatchEventPerRecordedRun(t *testing.T) {
	r, repo := watchRig(t)
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "if [ -f slow ] && grep -q SLOW {input}; then sleep 30; fi; cat d01/answer"
`), 0o644)
	// The slow sample must run second (samples run in the store's order).
	for i := 0; ; i++ {
		content := []byte(fmt.Sprintf("SLOW %d\n", i))
		if i > 50 {
			t.Fatal("no slow sample that sorts last")
		}
		if inputs.ID(content) < firstSampleID(t, r) {
			continue
		}
		if _, err := r.s.App.Inputs.Add(2026, 1, content, inputs.Answers{Schema: 1, Kind: inputs.KindSample,
			P1: &inputs.Answer{Value: "41", Provenance: inputs.Suggested}}); err != nil {
			t.Fatal(err)
		}
		break
	}
	os.WriteFile(filepath.Join(repo, "slow"), nil, 0o644)
	t.Cleanup(func() {
		os.Remove(filepath.Join(repo, "slow"))
		r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "on": false}, nil)
	})

	ch := r.s.events.subscribe()
	defer r.s.events.unsubscribe(ch)
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 1, "samples_only": true, "on": true}, nil)
	for deadline := time.After(10 * time.Second); ; {
		select {
		case m := <-ch:
			if !strings.Contains(m, `"kind":"watch"`) {
				continue
			}
			// What a dashboard reloading now would see.
			if len(watchRuns(t, r)) == 1 {
				return
			}
		case <-deadline:
			t.Fatalf("no event once the first sample was recorded (%d watch runs)", len(watchRuns(t, r)))
		}
	}
}

func firstSampleID(t *testing.T, r *rig) string {
	t.Helper()
	ss, err := r.s.App.Inputs.Samples(2026, 1)
	if err != nil || len(ss) != 1 {
		t.Fatalf("samples: %d %v", len(ss), err)
	}
	return ss[0].ID
}
