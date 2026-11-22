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
		Files []fileEntry `json:"files"`
	}
	r.api("GET", "/api/day/1/runs/"+run.ID+"/files", nil, &list)
	if len(list.Files) != 2 || list.Files[1].Name != "viz/index.html" || !strings.Contains(list.Base, "/"+r.s.files.token+"/2026/1/"+run.ID+"/") {
		t.Fatalf("list: %+v", list)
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
