package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// streamRig serves the rig's handler on a real listener, so responses
// arrive while the handler still writes.
func (r *rig) stream(ctx context.Context, line string) (*bufio.Scanner, func()) {
	r.t.Helper()
	ts := httptest.NewServer(r.h)
	b, _ := json.Marshal(map[string]any{"line": line, "stream": true})
	req, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+"/api/command", bytes.NewReader(b))
	req.Header.Set("X-AOC-Token", r.s.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		r.t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	return sc, func() { resp.Body.Close(); ts.Close() }
}

func nextEvent(t *testing.T, sc *bufio.Scanner) streamEvent {
	t.Helper()
	got := make(chan streamEvent, 1)
	go func() {
		var ev streamEvent
		if sc.Scan() {
			json.Unmarshal(sc.Bytes(), &ev)
		}
		got <- ev
	}()
	select {
	case ev := <-got:
		return ev
	case <-time.After(20 * time.Second):
		t.Fatal("no stream event within 20s")
		return streamEvent{}
	}
}

// gatedRepo's solution answers at once the first time (the sample) and then
// waits until the returned gate file exists (the personal input).
func gatedRepo(t *testing.T) (repo, gate string) {
	repo = t.TempDir()
	gate, seen := filepath.Join(repo, "gate"), filepath.Join(repo, "seen")
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "if [ -f `+seen+` ]; then while [ ! -f `+gate+` ]; do sleep 0.02; done; fi; touch `+seen+`; echo 41"
`), 0o644)
	return repo, gate
}

// Output of a command handed to the daemon arrives as it is written: the
// sample's result is there while the personal input still runs.
func TestStreamedCommandOutputArrivesLive(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	repo, gate := gatedRepo(t)

	sc, done := r.stream(context.Background(), "run 1 -p 1 -repo "+repo)
	defer done()
	var out strings.Builder
	for !strings.Contains(out.String(), "sample") {
		ev := nextEvent(t, sc)
		if ev.Done != nil {
			t.Fatalf("finished before the input run was let through: %q %+v", out.String(), ev.Done)
		}
		out.WriteString(ev.Stdout + ev.Stderr)
	}
	if strings.Contains(out.String(), "day 1 part 1") {
		t.Fatalf("input result printed before its gate opened: %q", out.String())
	}
	os.WriteFile(gate, nil, 0o644)
	for {
		ev := nextEvent(t, sc)
		out.WriteString(ev.Stdout + ev.Stderr)
		if ev.Done != nil {
			if ev.Done.Code != 0 || ev.Done.Stdout != "" {
				t.Fatalf("done: %+v (stdout must not repeat what was streamed)", ev.Done)
			}
			break
		}
	}
	if !strings.Contains(out.String(), "day 1 part 1: 41") {
		t.Fatalf("input result missing: %q", out.String())
	}
}

// streamed runs line as a streamed command to the end, answering each
// confirmation with answer, and returns everything it printed.
func (r *rig) streamed(line string, answer func(prompt string) bool) (string, commandResponse) {
	r.t.Helper()
	sc, done := r.stream(context.Background(), line)
	defer done()
	var out strings.Builder
	for {
		ev := nextEvent(r.t, sc)
		out.WriteString(ev.Stdout + ev.Stderr)
		if c := ev.Confirm; c != nil {
			r.api("POST", "/api/command/answer", map[string]any{"nonce": c.Nonce, "yes": answer(c.Prompt)}, nil)
			if w := r.do("POST", "/api/command/answer", "127.0.0.1:8026", "", r.s.Token, map[string]any{"nonce": c.Nonce, "yes": true}); w.Code != http.StatusNotFound {
				r.t.Fatalf("a second answer to the same confirmation: %d", w.Code)
			}
		}
		if ev.Done != nil {
			return out.String(), *ev.Done
		}
	}
}

// A streamed submit asks its confirmation while it waits, and "no" submits
// nothing. (Yes is in TestFollowADayFromLockedToTwoStars.)
func TestStreamedConfirmationIsAskedMidCommand(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	prompt := ""
	out, done := r.streamed("submit 1 -p 1 12345", func(q string) bool { prompt = q; return false })
	if done.Code != 0 || !strings.Contains(prompt, `Submit "12345"`) || !strings.Contains(out, "not submitted") {
		t.Fatalf("asked %q: %q %+v", prompt, out, done)
	}
	for _, q := range r.fake.Requests() {
		if q.Method == "POST" {
			t.Fatal("a declined submit reached the server")
		}
	}
}

// A client that goes away (ctrl-c on the CLI) stops the command and frees
// the slot.
func TestStreamClientGoneCancelsTheCommand(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	repo, _ := gatedRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	sc, done := r.stream(ctx, "run 1 -p 1 -repo "+repo)
	defer done()
	for out := ""; !strings.Contains(out, "sample"); {
		ev := nextEvent(t, sc)
		out += ev.Stdout + ev.Stderr
	}
	cancel()
	for deadline := time.Now().Add(10 * time.Second); r.s.Running() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("command still running after its client went away")
		}
	}
}

func TestIncompleteUTF8IsHeldBack(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int
	}{{"abc", 0}, {"é", 0}, {"\xc3", 1}, {"a\xe2\x82", 2}, {"\xe2\x82\xac", 0}, {"\xf0\x9f\x98", 3}, {"😀", 0}} {
		if got := incompleteTail([]byte(c.in)); got != c.want {
			t.Errorf("incompleteTail(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// A streamed command's output is passed on, never kept: a run printing
// hundreds of MiB costs the daemon nothing, and the final response holds
// only what was not streamed. Without a live follower it is kept whole.
func TestCmdOutLiveKeepsOnlyItsEnd(t *testing.T) {
	var live bytes.Buffer
	o := &cmdOut{live: &live}
	p := bytes.Repeat([]byte("x"), 1000)
	for range 20000 { // 20 MB
		o.Write(p)
	}
	o.Write([]byte("cancelled\n"))
	if o.String() != "" || o.whole.Cap() != 0 || cap(o.end) > 3*cmdOutEnd || live.Len() != 20000010 || !o.endsWith("cancelled") {
		t.Fatalf("kept %d (cap %d), end cap %d, live %d", len(o.String()), o.whole.Cap(), cap(o.end), live.Len())
	}
	k := &cmdOut{}
	k.Write([]byte("cancelled\nall of it"))
	if k.String() != "cancelled\nall of it" || !k.endsWith("cancelled") || k.endsWith("nope") {
		t.Fatalf("kept: %q", k.String())
	}
	s := &streamWriter{e: &emitter{w: httptest.NewRecorder(), rc: http.NewResponseController(httptest.NewRecorder()), enc: json.NewEncoder(&bytes.Buffer{})}}
	s.Write([]byte("é")[:1])
	if got := s.rest("cancelled\n"); got != "\xc3cancelled\n" {
		t.Fatalf("rest %q", got)
	}
}
