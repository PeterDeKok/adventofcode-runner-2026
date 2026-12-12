package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// The test binary doubles as a fake `go tool pprof` / `go tool trace`
// (AOC_FAKE_TOOL): it says where it listens like the real ones do, then
// answers every request with its arguments.
func TestMain(m *testing.M) {
	if mode := os.Getenv("AOC_FAKE_TOOL"); mode != "" {
		fakeTool(mode, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeTool(mode string, args []string) {
	switch mode {
	case "fail":
		fmt.Fprintln(os.Stderr, "failed to read profile: unrecognized profile format")
		os.Exit(1)
	case "hang":
		fmt.Fprintln(os.Stderr, "Preparing trace for viewer...")
		time.Sleep(time.Minute)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "Serving web UI on http://%s\n", ln.Addr())
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "host=%s path=%s browser=%s args=%s", r.Host, r.URL.Path, os.Getenv("BROWSER"), strings.Join(args, " "))
	}))
}

// fakeTools runs the fake tool in mode; starts counts the processes.
func fakeTools(mode string, starts *atomic.Int32) toolUIs {
	return toolUIs{
		command: func(ctx context.Context, args []string) *exec.Cmd {
			starts.Add(1)
			c := exec.CommandContext(ctx, os.Args[0], args...)
			c.Env = append(os.Environ(), "AOC_FAKE_TOOL="+mode)
			return c
		},
		lookGo: func() error { return nil },
	}
}

func getBody(t *testing.T, url, host string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// One process per run and file, reused while it lives, behind a proxy
// that refuses foreign hosts and notices use; stopped when idle and on
// shutdown.
func TestToolUIs(t *testing.T) {
	var starts atomic.Int32
	m := fakeTools("ok", &starts)
	now := time.Unix(1_000_000, 0)
	m.now = func() time.Time { return now }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	key := toolKey{2026, 3, "r1", "pprof-cpu"}
	u, reused, err := m.open(ctx, key, pprofArgs("/runs/r1.files/cpu.pprof"))
	if err != nil || reused || !strings.HasPrefix(u, "http://127.0.0.1:") {
		t.Fatalf("open: %q %v %v", u, reused, err)
	}
	code, body := getBody(t, u+"ui/flamegraph", "")
	if code != 200 || !strings.Contains(body, "path=/ui/flamegraph") || !strings.Contains(body, "browser=true") ||
		!strings.Contains(body, "args=tool pprof -http=127.0.0.1: -no_browser /runs/r1.files/cpu.pprof") {
		t.Fatalf("through the proxy: %d %s", code, body)
	}
	// DNS rebinding: a foreign Host header never reaches the tool.
	port := strings.TrimSuffix(strings.TrimPrefix(u, "http://127.0.0.1:"), "/")
	for _, h := range []string{"evil.example:" + port, "127.0.0.1:1"} {
		if code, _ := getBody(t, u, h); code != http.StatusForbidden {
			t.Errorf("host %s: %d", h, code)
		}
	}
	// Reused while alive.
	if u2, reused, err := m.open(ctx, key, pprofArgs("x")); u2 != u || !reused || err != nil || starts.Load() != 1 {
		t.Fatalf("second open: %q %v %v (%d starts)", u2, reused, err, starts.Load())
	}
	// Another file is another process.
	u3, _, err := m.open(ctx, toolKey{2026, 3, "r1", "trace"}, []string{"tool", "trace", "-http=127.0.0.1:0", "t"})
	if err != nil || u3 == u {
		t.Fatalf("trace: %q %v", u3, err)
	}
	// Used within the idle time: kept.
	now = now.Add(9 * time.Minute)
	getBody(t, u, "")
	now = now.Add(9 * time.Minute)
	m.stopIdle()
	if code, _ := getBody(t, u, ""); code != 200 {
		t.Fatalf("stopped although used %d", code)
	}
	// The trace UI was not used for 18 minutes: stopped; the pprof one
	// once it has been idle too.
	waitGone(t, u3)
	now = now.Add(11 * time.Minute)
	m.stopIdle()
	waitGone(t, u)
	// Opened again: a new process.
	u4, reused, err := m.open(ctx, key, pprofArgs("x"))
	if err != nil || reused || starts.Load() != 3 {
		t.Fatalf("reopen: %q %v %v %d", u4, reused, err, starts.Load())
	}
	// Daemon shutdown stops everything.
	cancel()
	waitGone(t, u4)
}

func waitGone(t *testing.T, u string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if code, _ := getBody(t, u, ""); code != 200 {
			return
		}
	}
	t.Fatalf("%s still served", u)
}

func TestToolUIStartFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, c := range []struct{ mode, want string }{
		{"fail", "stopped before it served: failed to read profile"},
		{"hang", "did not start serving within 300ms: Preparing trace"},
	} {
		var starts atomic.Int32
		m := fakeTools(c.mode, &starts)
		m.start = 300 * time.Millisecond
		key := toolKey{2026, 3, "r1", "trace"}
		if _, _, err := m.open(ctx, key, []string{"tool", "trace", "x"}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.mode, err)
		}
		// A failure is not kept: the next click tries again.
		m.open(ctx, key, []string{"tool", "trace", "x"})
		if starts.Load() != 2 {
			t.Errorf("%s: %d starts", c.mode, starts.Load())
		}
	}
}

// The endpoint opens only a profile file of a run in the runs log (by its
// id and a fixed name), with the token like every API call.
func TestRunToolEndpoint(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var starts atomic.Int32
	r.s.tools = fakeTools("ok", &starts)
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "printf x > $AOC_OUT/cpu.pprof && printf y > $AOC_OUT/trace.out && mkdir $AOC_OUT/allocs.pprof && touch $AOC_OUT/allocs.pprof/z && echo 41"
`), 0o644)
	r.api("POST", "/api/command", map[string]string{"line": "run 1 -p 1 -repo " + repo}, &res)
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	id := dv.Runs[0].ID
	var list struct {
		HostGo bool `json:"host_go"`
	}
	r.api("GET", "/api/day/1/runs/"+id+"/files", nil, &list)
	if !list.HostGo {
		t.Fatal("files listing: host_go false")
	}
	post := func(id, tool, token string) (int, string) {
		w := r.do("POST", "/api/day/1/runs/"+id+"/tool", "127.0.0.1:8026", "http://127.0.0.1:8026", token, map[string]string{"tool": tool})
		return w.Code, w.Body.String()
	}
	code, body := post(id, "pprof-cpu", r.s.Token)
	if code != 200 || !strings.Contains(body, `"url":"http://127.0.0.1:`) {
		t.Fatalf("pprof-cpu: %d %s", code, body)
	}
	var out struct{ URL string }
	r.api("POST", "/api/day/1/runs/"+id+"/tool", map[string]string{"tool": "pprof-cpu"}, &out)
	_, served := getBody(t, out.URL, "")
	if want := filepath.Join(runs.FilesDir(r.s.App.Runs.Root, 2026, 1, id), "cpu.pprof"); !strings.HasSuffix(served, " "+want) {
		t.Fatalf("tool got %q, want the run's %s", served, want)
	}
	for _, c := range []struct {
		id, tool, token string
		want            int
		says            string
	}{
		{id, "pprof-cpu", "", http.StatusUnauthorized, ""},
		{id, "../../profile.toml", r.s.Token, 400, "tool: pprof-cpu"},
		{id, "pprof-allocs", r.s.Token, 404, "no allocs.pprof"}, // a folder by that name
		{"nope", "trace", r.s.Token, 404, "no files"},
	} {
		code, body := post(c.id, c.tool, c.token)
		if code != c.want && !(c.want == http.StatusUnauthorized && code == http.StatusForbidden) || !strings.Contains(body, c.says) {
			t.Errorf("%s %s: %d %s", c.id, c.tool, code, body)
		}
	}
	r.s.tools.lookGo = func() error { return errNoGo }
	if code, body := post(id, "trace", r.s.Token); code != http.StatusNotImplemented || !strings.Contains(body, "no Go toolchain") {
		t.Errorf("no go: %d %s", code, body)
	}
	r.api("GET", "/api/day/1/runs/"+id+"/files", nil, &list)
	if list.HostGo {
		t.Error("host_go without go")
	}
	r.s.tools.closeAll()
	if starts.Load() != 1 {
		t.Errorf("%d starts", starts.Load())
	}
}
