package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/unlock"
)

// Files a run wrote to AOC_OUT are listed for the dashboard and served
// from the files origin only: behind its token, for loopback host names,
// sandboxed, never outside the run's folder.
func TestRunFilesOrigin(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.s.StartFiles(ctx); err != nil {
		t.Fatal(err)
	}
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "mkdir -p $AOC_OUT/viz && printf '<script>fetch(\"x\")</script>' > $AOC_OUT/viz/index.html && printf 'P' > $AOC_OUT/a.png && echo 41"
`), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -repo " + repo}, &res)
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	run := dv.Runs[0]
	if run.Files != 2 {
		t.Fatalf("run: %+v", run.Record)
	}
	var list struct {
		Base  string      `json:"base"`
		Dir   string      `json:"dir"`
		Files []fileEntry `json:"files"`
	}
	r.api("GET", "/api/day/1/runs/"+run.ID+"/files", nil, &list)
	if len(list.Files) != 2 || list.Files[1].Name != "viz/index.html" || !strings.Contains(list.Base, "/"+r.s.files.token+"/2026/1/"+run.ID+"/") {
		t.Fatalf("list: %+v", list)
	}
	// The folder on disk, for the run details' [copy path].
	if b, err := os.ReadFile(filepath.Join(list.Dir, "a.png")); err != nil || string(b) != "P" {
		t.Fatalf("dir %q: %q %v", list.Dir, b, err)
	}
	get := func(url, host string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", url, nil)
		if host != "" {
			req.Host = host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := get(list.Base+"viz/index.html", "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<script>") || !strings.HasPrefix(csp, "sandbox allow-scripts;") ||
		strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "connect-src "+list.Base[:strings.LastIndex(strings.TrimSuffix(list.Base, "/"), "/")+1]) ||
		resp.Header.Get("Referrer-Policy") != "no-referrer" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("page: %d %q\n%v", resp.StatusCode, body, resp.Header)
	}
	if !strings.Contains(csp, "/"+run.ID+"/ ") && !strings.Contains(csp, "/"+run.ID+"/;") {
		t.Fatalf("CSP not scoped to the run's folder: %s", csp)
	}
	// A link planted in the folder is not followed.
	fd := runs.FilesDir(r.s.App.Runs.Root, 2026, 1, run.ID)
	os.Symlink("/etc/passwd", filepath.Join(fd, "pw"))
	origin := strings.SplitN(strings.TrimPrefix(list.Base, "http://"), "/", 2)[0]
	for _, c := range []struct {
		url, host string
		want      int
	}{
		{strings.Replace(list.Base, r.s.files.token, strings.Repeat("0", 32), 1) + "a.png", "", 404},
		{list.Base + "a.png", "evil.example:" + strings.Split(origin, ":")[1], 403},
		{list.Base + "pw", "", 404},
		{list.Base + "..%2F..%2F..%2Fprofile.toml", "", 404},
		{"http://" + origin + "/" + r.s.files.token + "/2026/1/nope/a.png", "", 404},
	} {
		if resp := get(c.url, c.host); resp.StatusCode != c.want {
			t.Errorf("%s (host %q): %d, want %d", c.url, c.host, resp.StatusCode, c.want)
		}
	}
	if resp, _ := http.Post(list.Base+"a.png", "text/plain", nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", resp.StatusCode)
	}
}

func TestBoxStats(t *testing.T) {
	b := box([]int64{40, 10, 30, 20, 50})
	if b.N != 5 || b.Min != 10 || b.Q1 != 20 || b.Median != 30 || b.Q3 != 40 || b.Max != 50 || b.Total != 150 {
		t.Fatalf("%+v", b)
	}
	if b := box([]int64{10, 20}); b.Median != 15 || b.Q1 != 12 || b.Q3 != 17 {
		t.Fatalf("even: %+v", b)
	}
	if box(nil) != nil {
		t.Fatal("empty")
	}
}

// The year overview counts stars and takes each solved part's time from
// the fastest correct run of the day's code now when there is no
// benchmark; runs of other code (another repo) do not count.
func TestYearOverview(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	r.api("POST", "/api/command", map[string]string{"line": "fetch 2"}, &res)
	a := r.s.App
	e2, _, _ := a.Inputs.Personal(2026, 2)
	a.Inputs.Accept(e2, 1, "7", "test", time.Now()) // solved, run only in another repo
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 7\"\n"), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 2 -p 1 -repo " + repo}, &res)
	// Day 1 runs in the configured repo; its answer is then accepted.
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1"}, &res)
	recs, _, _ := a.Runs.Read(2026, 1)
	if len(recs) == 0 || recs[len(recs)-1].Answer == "" {
		t.Fatalf("day 1 run: %+v %+v", recs, res)
	}
	e, _, _ := a.Inputs.Personal(2026, 1)
	a.Inputs.Accept(e, 1, recs[len(recs)-1].Answer, "test", time.Now())
	var v yearOverview
	r.api("GET", "/api/year", nil, &v)
	if v.Stars != 2 || v.StarsMax != 2*v.Days || len(v.Times) != 1 || v.Times[0].Source != "run" || v.Times[0].Day != 1 ||
		len(v.Untimed) != 1 || v.Untimed[0].Day != 2 || v.Part1 == nil || v.Part1.N != 1 || v.Part2 != nil || v.Slowest == nil {
		t.Fatalf("overview: %+v", v)
	}
	// The calendar blocks take the same times, so they add up to the total.
	var st stateView
	r.api("GET", "/api/state", nil, &st)
	if len(st.Days[0].Times) != 1 || st.Days[0].Times[0] != v.Times[0] || len(st.Days[1].Times) != 0 || st.Days[1].Stars != 1 ||
		v.All == nil || st.Days[0].Times[0].NS != v.All.Total {
		t.Fatalf("blocks: %+v %+v, overview %+v", st.Days[0], st.Days[1], v.Times)
	}
	recs2, _, _ := a.Runs.Read(2026, 2)
	if len(v.Runs) != v.Days || v.Runs[0] != len(recs) || len(recs2) == 0 || v.Runs[1] != len(recs2) || v.Runs[2] != 0 || len(v.Langs) != v.Days {
		t.Fatalf("runs per day: %+v", v.Runs)
	}
}

// The year overview names each day's language: the executor of its main
// solution, only where the day has code.
func TestYearOverviewLangs(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 3).Add(time.Minute))
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 1\"\n\n[day.02]\nexecutor = \"node\"\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "d01"), 0o755)
	os.MkdirAll(filepath.Join(repo, "d02"), 0o755)
	r.s.App.Config.Profile.Repo = repo
	var v yearOverview
	r.api("GET", "/api/year", nil, &v)
	if len(v.Langs) != v.Days || v.Langs[0] != "go" || v.Langs[1] != "node" || v.Langs[2] != "" {
		t.Fatalf("langs: %q", v.Langs)
	}
}

// The day view says what the unlock watcher is doing: waiting until unlock
// plus its delay, then fetching; nothing once the day has its data.
func TestAutoFetchProgress(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(-time.Minute))
	r.s.AutoFetch = true
	r.s.watcher = &unlock.Watcher{Year: 2026, Delay: 2 * time.Second}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	at := calendar.Unlock(2026, 2).Add(2 * time.Second)
	if dv.AutoFetch == nil || dv.AutoFetch.State != "waiting" || !dv.AutoFetch.At.Equal(at) {
		t.Fatalf("before unlock: %+v", dv.AutoFetch)
	}
	// Unlocked but not yet due: an on-demand fetch leaves it to auto-fetch
	// and sends nothing.
	r.clk.Advance(time.Minute + time.Second)
	before := len(r.fake.Requests())
	var st map[string]any
	r.api("POST", "/api/day/2/fetch", nil, &st)
	if st["state"] != "auto" || len(r.fake.Requests()) != before {
		t.Fatalf("on-demand before the watcher: %v, %d requests", st, len(r.fake.Requests())-before)
	}
	r.clk.Advance(2 * time.Second)
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.AutoFetch == nil || dv.AutoFetch.State != "story" {
		t.Fatalf("due, not fetched: %+v", dv.AutoFetch)
	}
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 2"}, &res)
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.AutoFetch != nil {
		t.Fatalf("fetched: %+v", dv.AutoFetch)
	}
}
