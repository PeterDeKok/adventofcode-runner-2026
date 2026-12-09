package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submit"
)

type rig struct {
	t    *testing.T
	s    *Server
	h    http.Handler
	clk  *clock.Fake
	fake *fakeaoc.Server
}

var static = fstest.MapFS{
	"index.html":    {Data: []byte("<html><head>" + tokenPlaceholder + "</head><body>dashboard</body></html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

func newRig(t *testing.T, start time.Time) *rig {
	t.Helper()
	clk := clock.NewFake(start)
	fake := fakeaoc.New(2026, 12, clk)
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "cfg")
	os.MkdirAll(cfg, 0o700)
	repo, _ := filepath.Abs(filepath.Join("..", "..", "examples", "go-toml"))
	os.WriteFile(filepath.Join(cfg, "profile.toml"), []byte(`schema = 1
year = 2026
repo = "`+repo+`"
[gateway]
min_interval = "0s"
fetch_delay = "5s"
`), 0o600)
	env := map[string]string{"AOC_RUN_MODE": "native", "AOC_BASE_URL": ts.URL, "AOC_DATA_DIR": filepath.Join(dir, "data"), "AOC_CONFIG_DIR": cfg, "HOME": dir}
	a, err := app.Open(app.Options{Getenv: func(k string) string { return env[k] }})
	if err != nil {
		t.Fatal(err)
	}
	a.Clock = clk
	s := New(a, 2026, static)
	return &rig{t: t, s: s, h: s.Handler(), clk: clk, fake: fake}
}

func (r *rig) do(method, path, host, origin, token string, body any) *httptest.ResponseRecorder {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if token != "" {
		req.Header.Set("X-AOC-Token", token)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	return w
}

func (r *rig) api(method, path string, body any, out any) {
	r.t.Helper()
	w := r.do(method, path, "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, body)
	if w.Code != http.StatusOK {
		r.t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero() // no stale fields from an earlier response
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			r.t.Fatal(err)
		}
	}
}

// Security invariant 6: only the user's own browser tab can drive the service.
func TestOnlyTheUsersTabCanDriveTheService(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1))
	tok := r.s.Token
	// DNS rebinding: a foreign Host header is refused everywhere.
	for _, host := range []string{"evil.example:8026", "aoc.attacker.test", "127.0.0.1.nip.io:8026"} {
		if w := r.do("GET", "/", host, "", "", nil); w.Code != http.StatusForbidden {
			t.Errorf("index via %s: %d", host, w.Code)
		}
		if w := r.do("POST", "/api/command", host, "", tok, map[string]string{"line": "status"}); w.Code != http.StatusForbidden {
			t.Errorf("api via %s: %d", host, w.Code)
		}
	}
	for _, host := range []string{"localhost:8026", "127.0.0.1:8026", "[::1]:8026", "localhost"} {
		if w := r.do("GET", "/", host, "", "", nil); w.Code != http.StatusOK {
			t.Errorf("loopback host %s refused: %d", host, w.Code)
		}
	}
	// No token, a wrong token, or a foreign origin: refused.
	if w := r.do("GET", "/api/state", "127.0.0.1:8026", "", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", w.Code)
	}
	if w := r.do("GET", "/api/state", "127.0.0.1:8026", "", "nope", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", w.Code)
	}
	if w := r.do("POST", "/api/command", "127.0.0.1:8026", "https://evil.example", tok, map[string]string{"line": "status"}); w.Code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", w.Code)
	}
	// The token is only in the served page.
	w := r.do("GET", "/day/3", "127.0.0.1:8026", "", "", nil)
	if !strings.Contains(w.Body.String(), `<meta name="aoc-session" content="`+tok+`">`) {
		t.Errorf("token not injected into the page: %s", w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("CSP missing")
	}
	if w := r.do("GET", "/assets/app.js", "127.0.0.1:8026", "", "", nil); strings.Contains(w.Body.String(), tok) {
		t.Error("token leaked into a static asset")
	}
}

func TestCommandBarIsTheCLIGrammarOnly(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1))
	var resp commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "status; touch /tmp/x"}, &resp)
	if resp.Code == 0 || !strings.Contains(resp.Stderr, `unknown command "status;"`) {
		t.Fatalf("%+v", resp)
	}
	r.api("POST", "/api/command", map[string]string{"line": "$(id)"}, &resp)
	if resp.Code == 0 {
		t.Fatalf("%+v", resp)
	}
	for _, line := range []string{"daemon stop", "serve", "dev fake-server", "setup", "import 1 -input x"} {
		if w := r.do("POST", "/api/command", "127.0.0.1:8026", "", r.s.Token, map[string]string{"line": line}); w.Code != http.StatusBadRequest {
			t.Errorf("%s allowed from the dashboard: %d", line, w.Code)
		}
	}
	var comp struct{ Items []struct{ Text string } }
	r.api("GET", "/api/complete?line=s", nil, &comp)
	var texts []string
	for _, c := range comp.Items {
		texts = append(texts, c.Text)
	}
	if got := strings.Join(texts, ","); got != "samples ,serve ,status ,story ,submit " && got != "samples ,status ,story ,submit " {
		t.Fatalf("completion %q", got)
	}
	if strings.Contains(strings.Join(texts, ","), "serve") {
		t.Fatal("serve offered from the dashboard")
	}
}

// Milestone 3 "done when" (API part): a day can be followed from locked to two
// stars entirely through the dashboard's API.
func TestFollowADayFromLockedToTwoStars(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(-time.Minute))
	w, err := r.s.App.Watcher(2026)
	if err != nil {
		t.Fatal(err)
	}
	w.OnChange = r.s.Notify
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	events := r.s.events.subscribe()

	var st stateView
	r.api("GET", "/api/state", nil, &st)
	if !st.Days[1].Locked || st.NextUnlock == nil || st.NextUnlock.Day != 2 || st.Mode != "test" {
		t.Fatalf("locked state: %+v", st)
	}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	if !dv.Locked || len(dv.Articles) != 0 {
		t.Fatalf("locked day: %+v", dv)
	}

	// Unlock: the watcher fetches story, input and samples and notifies
	// (after the story, and again after the input).
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(time.Minute + 5*time.Second)
	for got := false; !got; {
		select {
		case ev := <-events:
			if strings.Contains(ev, `"day":2`) { // day 1 was already unlocked
				r.api("GET", "/api/day/2", nil, &dv)
				got = dv.Input
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no change event for day 2's input after unlock")
		}
	}
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.Locked || len(dv.Articles) != 1 || !dv.Input || len(dv.Samples) != 1 || dv.Samples[0].Provenance != "suggested" {
		t.Fatalf("unlocked day: %+v", dv)
	}
	// When they came in, for the checklist and the day summary.
	if f := dv.Fetched; f.Story.Before(calendar.Unlock(2026, 2)) || f.Input.Before(f.Story) || f.StoryError != "" {
		t.Fatalf("fetched: %+v", f)
	}
	// Lists the dashboard maps over are never null (a day without benchmarks
	// once rendered a blank page).
	{
		w := r.do("GET", "/api/day/2", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil)
		var raw map[string]any
		json.Unmarshal(w.Body.Bytes(), &raw)
		for k, v := range raw {
			if v == nil {
				t.Errorf("day view field %q is null", k)
			}
		}
	}

	cmd := func(line string) commandResponse {
		var resp commandResponse
		r.api("POST", "/api/command", map[string]string{"line": line}, &resp)
		return resp
	}
	if resp := cmd("samples confirm -day 2 " + dv.Samples[0].Short); resp.Code != 0 {
		t.Fatalf("confirm: %+v", resp)
	}
	for part := 1; part <= 2; part++ {
		p := map[int]string{1: "1", 2: "2"}[part]
		if resp := cmd("run 2 -p " + p); resp.Code != 0 || !strings.Contains(resp.Stdout, "[unverified]") {
			t.Fatalf("run part %d: %+v", part, resp)
		}
		r.api("GET", "/api/day/2", nil, &dv)
		pv := dv.Parts[part-1]
		if pv.DefaultAnswer == "" || pv.Preview == nil || pv.Preview.Refusal != "" {
			t.Fatalf("submit card part %d: %+v %+v", part, pv, pv.Preview)
		}
		// Submitting needs a confirmation, which only a streamed command can
		// ask; nothing is sent until it is given.
		before := len(r.fake.Requests())
		if resp := cmd("submit 2 -p " + p); resp.Code == 0 || len(r.fake.Requests()) != before {
			t.Fatalf("submit without a way to confirm: %+v", resp)
		}
		if w := r.do("POST", "/api/command/answer", "127.0.0.1:8026", "", r.s.Token, map[string]any{"nonce": "forged", "yes": true}); w.Code != http.StatusNotFound {
			t.Fatalf("forged answer: %d", w.Code)
		}
		prompt := ""
		out, resp := r.streamed("submit 2 -p "+p, func(q string) bool { prompt = q; return true })
		if resp.Code != 0 || !strings.Contains(prompt, pv.DefaultAnswer) || !strings.Contains(out, "accepted") {
			t.Fatalf("submit part %d: asked %q: %q %+v", part, prompt, out, resp)
		}
		// The part 2 story follows from the daemon's fetch queue.
		dv = r.waitFor(2, func(dv dayView) bool { return dv.Parts[part-1].Accepted != "" && len(dv.Articles) == 2 })
	}
	r.api("GET", "/api/state", nil, &st)
	if st.Days[1].Stars != 2 || st.Stars != 2 || len(st.Days[1].Times) != 2 {
		t.Fatalf("two stars: %+v", st.Days[1])
	}
	if dv.Runs[0].Verdict != "correct" || dv.Samples[0].Last == nil {
		t.Fatalf("runs: %+v", dv.Runs[0])
	}
}

// Review item 4: a slow command does not silently queue everything behind it.
// Others are refused at once with what is running, and it can be cancelled,
// which kills the solution and records the run as cancelled (cancel button):
// listed, never the part's latest.
func TestBusyCommandsAreRefusedAndCancellable(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	if res.Code != 0 {
		t.Fatalf("fetch: %+v", res)
	}
	slow := t.TempDir()
	slowRepo(t, slow)

	// RunCommand directly for the slow one, so its response can be read.
	start := time.Now()
	slowDone := make(chan commandResponse, 1)
	go func() {
		slowDone <- r.s.RunCommand(context.Background(), []string{"run", "1", "-p", "1", "-repo", slow})
	}()
	var st stateView
	for deadline := time.Now().Add(10 * time.Second); ; {
		r.api("GET", "/api/state", nil, &st)
		if st.Running != nil && strings.Join(st.Running.Args, " ") == "run 1 -p 1 -repo "+slow {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("slow command never showed as running: %+v", st.Running)
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitStarted(t, slow)
	r.api("POST", "/api/command", map[string]string{"line": "status"}, &res)
	if !res.Busy || !strings.Contains(res.Stderr, "busy: `run 1 -p 1") {
		t.Fatalf("second command not refused as busy: %+v", res)
	}
	var c struct {
		Cancelled bool     `json:"cancelled"`
		Args      []string `json:"args"`
	}
	r.api("POST", "/api/cancel", nil, &c)
	if !c.Cancelled || c.Args[0] != "run" {
		t.Fatalf("cancel: %+v", c)
	}
	select {
	case res = <-slowDone:
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled command did not stop")
	}
	if !res.Cancel || res.Code != 130 || time.Since(start) > 15*time.Second {
		t.Fatalf("not reported as cancelled: %+v", res)
	}
	r.api("GET", "/api/state", nil, &st)
	if st.Running != nil {
		t.Fatalf("still running after cancel: %+v", st.Running)
	}
	recs, _, err := r.s.App.Runs.Read(2026, 1)
	if err != nil || len(recs) != 1 || recs[0].Verdict != runs.Cancelled || recs[0].Reason != runs.ReasonCancelButton || recs[0].Answer != "" {
		t.Fatalf("the cancelled run: %+v %v", recs, err)
	}
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	if len(dv.Runs) != 1 || dv.Runs[0].Verdict != runs.Cancelled || dv.Parts[0].Latest != nil {
		t.Fatalf("day view: runs %+v, latest %+v", dv.Runs, dv.Parts[0].Latest)
	}
	for _, s := range dv.Samples {
		if s.Last != nil {
			t.Fatalf("a cancelled run is a sample's last: %+v", s.Last)
		}
	}
	r.api("POST", "/api/cancel", nil, &c)
	if c.Cancelled {
		t.Fatal("cancel with nothing running reported success")
	}
}

// slowRepo is a repo whose run says it started (a file in dir) and then
// takes a minute.
func slowRepo(t *testing.T, dir string) {
	t.Helper()
	run := "touch " + filepath.Join(dir, "started") + "; sleep 60"
	if err := os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \""+run+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waitStarted waits until slowRepo's run in dir is running.
func waitStarted(t *testing.T, dir string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the run never started")
		}
	}
}

// A command whose client goes away (the request's context ends) records
// its interrupted run as cancelled because the client is gone; the daemon
// stopping (stopRuns) says shutdown, and wins over the client going.
func TestCancelReasonsOfCommands(t *testing.T) {
	for _, c := range []struct {
		name   string
		stop   func(r *rig, cancel context.CancelFunc)
		reason string
	}{
		{"client gone", func(_ *rig, cancel context.CancelFunc) { cancel() }, runs.ReasonClientGone},
		{"shutdown", func(r *rig, cancel context.CancelFunc) {
			r.s.stopRuns(runs.CancelledBy(runs.ReasonShutdown))
			cancel()
		}, runs.ReasonShutdown},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
			var res commandResponse
			r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
			slow := t.TempDir()
			slowRepo(t, slow)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan commandResponse, 1)
			go func() { done <- r.s.RunCommand(ctx, []string{"run", "1", "-p", "1", "-repo", slow}) }()
			waitStarted(t, slow)
			c.stop(r, cancel)
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("did not stop")
			}
			recs, _, _ := r.s.App.Runs.Read(2026, 1)
			if len(recs) != 1 || recs[0].Verdict != runs.Cancelled || recs[0].Reason != c.reason {
				t.Fatalf("recorded %+v", recs)
			}
		})
	}
}

// Every event year is listed for the year picker; years with local data
// carry their stars, and any year can be shown.
func TestStateListsEveryYear(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1))
	if _, err := r.s.App.Inputs.Add(2024, 5, []byte("1\n2\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true,
		P1: &inputs.Answer{Value: "3", Provenance: inputs.Accepted}}); err != nil {
		t.Fatal(err)
	}
	var st struct {
		Year    int                     `json:"year"`
		Default int                     `json:"default_year"`
		Stars   int                     `json:"stars"`
		Days    []struct{ Locked bool } `json:"days"`
		Years   []struct {
			Year, Days, Stars int
			Data              bool
		} `json:"years"`
	}
	r.api("GET", "/api/state", nil, &st)
	if st.Default != 2026 || len(st.Years) != 12 || st.Years[0].Year != 2015 || st.Years[11].Year != 2026 {
		t.Fatalf("years: %+v", st.Years)
	}
	for _, y := range st.Years {
		switch y.Year {
		case 2024:
			if !y.Data || y.Stars != 1 || y.Days != 25 {
				t.Errorf("2024: %+v", y)
			}
		case 2019:
			if y.Data || y.Stars != 0 {
				t.Errorf("2019 is a placeholder: %+v", y)
			}
		}
	}
	r.api("GET", "/api/state?year=2024", nil, &st)
	if st.Year != 2024 || len(st.Days) != 25 || st.Days[24].Locked || st.Stars != 1 || st.Default != 2026 {
		t.Fatalf("2024 state: year %d days %d stars %d", st.Year, len(st.Days), st.Stars)
	}
}

// Opening an unlocked day that is not stored queues an on-demand fetch; its
// state is on the day and tile until the story is there. Locked days are
// refused, and the gateway endpoint reports the rate limiting state.
func TestOnDemandFetchAndGatewayStatus(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 3).Add(time.Hour))
	var st map[string]any
	r.api("POST", "/api/day/2/fetch", nil, &st)
	if st["state"] != "queued" && st["state"] != "fetching" {
		t.Fatalf("enqueue: %v", st)
	}
	var dv dayView
	deadline := time.Now().Add(10 * time.Second)
	for {
		r.api("GET", "/api/day/2", nil, &dv)
		if len(dv.Articles) == 1 && dv.Input && dv.Fetch == nil {
			break
		}
		if dv.Fetch != nil && dv.Fetch.State == "failed" {
			t.Fatalf("fetch failed: %s", dv.Fetch.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("not fetched: %+v", dv.Fetch)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.api("POST", "/api/day/2/fetch", nil, &st)
	if st["state"] != "stored" {
		t.Fatalf("second request: %v", st)
	}
	if w := r.do("POST", "/api/day/9/fetch", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil); w.Code != http.StatusConflict {
		t.Fatalf("locked day: %d", w.Code)
	}
	var gs struct {
		Status struct {
			MinIntervalNS int64     `json:"min_interval_ns"`
			LastRequest   time.Time `json:"last_request"`
		} `json:"status"`
		FetchQueue int `json:"fetch_queue"`
	}
	r.api("GET", "/api/gateway", nil, &gs)
	if gs.Status.LastRequest.IsZero() || gs.FetchQueue != 0 {
		t.Fatalf("gateway: %+v", gs)
	}
}

// The submit box's preview: the day view's default answer carries the id of
// the run it came from, and GET /api/day/N/preview judges any other answer
// (typed, or another run's) with the same warnings and hints as the CLI.
func TestSubmitPreviewWarnings(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Hour))
	for _, line := range []string{"fetch 2", "run 2 -p 1"} {
		var resp commandResponse
		r.api("POST", "/api/command", map[string]string{"line": line}, &resp)
		if resp.Code != 0 {
			t.Fatalf("%s: %+v", line, resp)
		}
	}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	pv := dv.Parts[0]
	if pv.FromRunID == "" || pv.Preview == nil || pv.Preview.RunID != pv.FromRunID || len(pv.Preview.Warnings) != 0 {
		t.Fatalf("default answer: %+v %+v", pv, pv.Preview)
	}
	var p submit.Preview
	r.api("GET", "/api/day/2/preview?part=1&answer="+pv.DefaultAnswer+"&run="+pv.FromRunID, nil, &p)
	if p.RunID != pv.FromRunID || len(p.Warnings) != 0 || !p.CanSubmit() {
		t.Fatalf("from the run: %+v", p)
	}
	r.api("GET", "/api/day/2/preview?part=1&answer=0", nil, &p)
	if len(p.Warnings) != 1 || p.Warnings[0].Code != submit.WarnTyped || len(p.Hints) != 1 || p.Hints[0].Code != submit.HintZero {
		t.Fatalf("typed: %+v", p)
	}
	for path, want := range map[string]int{
		"/api/day/2/preview?part=1&answer=1&run=nosuchrun": http.StatusBadRequest,
		"/api/day/2/preview?part=3&answer=1":               http.StatusBadRequest,
		"/api/day/9/preview?part=1&answer=1":               http.StatusConflict,
	} {
		if w := r.do("GET", path, "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil); w.Code != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}
