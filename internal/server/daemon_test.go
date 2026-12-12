package server

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets/agenttest"
)

func testDaemonEnv(t *testing.T, extra map[string]string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "cfg")
	os.MkdirAll(cfg, 0o700)
	os.WriteFile(filepath.Join(cfg, "profile.toml"), []byte("schema = 1\nyear = 2026\n[gateway]\nmin_interval = \"0s\"\n"), 0o600)
	env := map[string]string{
		"AOC_DATA_DIR": filepath.Join(dir, "data"), "AOC_CONFIG_DIR": cfg, "HOME": dir,
		"XDG_RUNTIME_DIR": t.TempDir(), "AOC_RUN_MODE": "native",
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

// chanWriter sends each write to a channel, to see when output arrives.
type chanWriter chan string

func (c chanWriter) Write(p []byte) (int, error) { c <- string(p); return len(p), nil }

func runCLI(env map[string]string, args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := cli.Run(context.Background(), cli.Env{Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return env[k] }}, args)
	return out.String(), errb.String(), code
}

// The daemon holds the gateway: CLI commands that need it run inside the
// daemon (here proven by the CLI's own view pointing at a dead server), the
// daemon reports its state, and stops on request.
func TestDaemonRunsCLICommands(t *testing.T) {
	start := calendar.Unlock(2026, 2).Add(time.Minute)
	off, anchored, _ := clock.ParseFakeNow(start.Format(time.RFC3339))
	fake := fakeaoc.New(2026, 12, off)
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	env := testDaemonEnv(t, map[string]string{"AOC_BASE_URL": ts.URL, "AOC_FAKE_NOW": anchored})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	var dout, derr bytes.Buffer
	go func() {
		done <- cli.Run(ctx, cli.Env{Stdout: &dout, Stderr: &derr, Getenv: func(k string) string { return env[k] }},
			[]string{"daemon", "run", "-addr", "127.0.0.1:0", "-no-fetch"})
	}()
	var st DaemonStatus
	for deadline := time.Now().Add(10 * time.Second); ; {
		if ok, err := cli.DaemonCall(func(k string) string { return env[k] }, "GET", "/api/daemon", nil, &st, time.Second); ok && err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not start: %s %s", dout.String(), derr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Cookie != CookieUnlocked || st.PID != os.Getpid() || !strings.HasPrefix(st.Dashboard, "http://127.0.0.1:") {
		t.Fatalf("status: %+v", st)
	}

	// The CLI's own view cannot reach AoC; the daemon can.
	cliEnv := map[string]string{}
	for k, v := range env {
		cliEnv[k] = v
	}
	cliEnv["AOC_BASE_URL"] = "http://127.0.0.1:1"
	if out, e, code := runCLI(cliEnv, "fetch", "2"); code != 0 || !strings.Contains(out, "story fetched") {
		t.Fatalf("forwarded fetch: %d %s %s", code, out, e)
	}
	if len(fake.Requests()) == 0 {
		t.Fatal("the daemon did not fetch")
	}
	cliEnv["AOC_NO_DAEMON"] = "1"
	if _, _, code := runCLI(cliEnv, "fetch", "3"); code == 0 {
		t.Fatal("a local fetch against a dead server succeeded: the forwarding proves nothing")
	}
	if out, _, _ := runCLI(env, "daemon", "status"); !strings.Contains(out, "cookie:    unlocked") {
		t.Fatalf("status: %s", out)
	}

	// Forwarded output arrives live: the sample's line is printed while the
	// input run still waits.
	repo, gate := gatedRepo(t)
	lines := make(chan string, 64)
	runDone := make(chan int, 1)
	go func() {
		runDone <- cli.Run(context.Background(), cli.Env{Stdout: chanWriter(lines), Stderr: chanWriter(lines),
			Getenv: func(k string) string { return cliEnv[k] }}, []string{"run", "2", "-p", "1", "-repo", repo})
	}()
	for seen := ""; !strings.Contains(seen, "sample"); {
		select {
		case l := <-lines:
			if strings.Contains(l, "day 2 part 1") {
				t.Fatalf("input result before its gate opened: %q", l)
			}
			seen += l
		case code := <-runDone:
			t.Fatalf("forwarded run ended before its gate opened: %d %q", code, seen)
		case <-time.After(20 * time.Second):
			t.Fatalf("no live output; so far %q", seen)
		}
	}
	os.WriteFile(gate, nil, 0o644)
	if code := <-runDone; code != 0 {
		t.Fatalf("forwarded run: %d", code)
	}

	// A forwarded submit asks here while the daemon waits; no submits nothing.
	// The typed answer differs from the run's, so the warning's question
	// comes first (answered yes), then the usual one.
	var out bytes.Buffer
	var asked []string
	code := cli.Run(context.Background(), cli.Env{Stdout: &out, Stderr: &out, Getenv: func(k string) string { return cliEnv[k] },
		Confirm: func(p string) (bool, error) { asked = append(asked, p); return strings.HasPrefix(p, "⚠"), nil }}, []string{"submit", "2", "-p", "1", "777"})
	if code != 0 || len(asked) != 2 || !strings.Contains(asked[0], "submit anyway") || !strings.Contains(asked[1], `Submit "777"`) || !strings.Contains(out.String(), "not submitted") {
		t.Fatalf("forwarded submit: %d asked %q: %s", code, asked, out.String())
	}
	for _, q := range fake.Requests() {
		if q.Method == "POST" {
			t.Fatal("a declined submit reached the server")
		}
	}
	// A second daemon for the same data dir refuses to start.
	if _, e, code := runCLI(env, "daemon", "run", "-addr", "127.0.0.1:0"); code == 0 || !strings.Contains(e, "already running") {
		t.Fatalf("second daemon: %d %s", code, e)
	}
	if _, _, code := runCLI(env, "daemon", "stop"); code != 0 {
		t.Fatal("stop")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not stop")
	}
	if out, _, _ := runCLI(env, "daemon", "status"); !strings.Contains(out, "not running") {
		t.Fatalf("after stop: %s", out)
	}
}

// With the agent store, a refused approval leaves the daemon running but
// locked (requests are refused with the reason); unlock retries.
func TestDaemonLockedThenUnlocked(t *testing.T) {
	ag := agenttest.New(t)
	fp := secrets.Fingerprint(ag.Blob())
	env := testDaemonEnv(t, map[string]string{"SSH_AUTH_SOCK": ag.Sock})
	prof := filepath.Join(env["AOC_CONFIG_DIR"], "profile.toml")
	b, _ := os.ReadFile(prof)
	os.WriteFile(prof, append(b, []byte("[secrets]\nstore = \"agent\"\nagent_key = \""+fp+"\"\n")...), 0o600)
	vault := &secrets.AgentStore{Dir: filepath.Join(env["AOC_CONFIG_DIR"], "secrets"), KeyID: fp, Socket: ag.Sock}
	if err := vault.Set(secrets.SessionCookie, "53616c7465645f5f"); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(app.Options{Getenv: func(k string) string { return env[k] }})
	if err != nil {
		t.Fatal(err)
	}
	s := New(a, 2026, static)
	ag.Refuse.Store(true)
	if st := s.Unlock(); st != CookieLocked {
		t.Fatalf("refused approval: %s", st)
	}
	if _, err := s.keeper.Get(secrets.SessionCookie); err != ErrLocked {
		t.Fatalf("locked get: %v", err)
	}
	if has, _ := s.keeper.Has(secrets.SessionCookie); !has {
		t.Fatal("a locked cookie is still a stored cookie")
	}
	st := s.daemonStatus()
	if st.Cookie != CookieLocked || !strings.Contains(st.CookieWhy, "refused") || st.Store != "agent" {
		t.Fatalf("status: %+v", st)
	}
	ag.Refuse.Store(false)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/daemon/unlock", nil)
	req.Host = "127.0.0.1:8026"
	req.Header.Set("X-AOC-Token", s.Token)
	s.Handler().ServeHTTP(w, req)
	if v, err := s.keeper.Get(secrets.SessionCookie); err != nil || v != "53616c7465645f5f" || !strings.Contains(w.Body.String(), `"cookie":"unlocked"`) {
		t.Fatalf("after unlock: %q %v %s", v, err, w.Body.String())
	}
}

// A restart hands the cookie over through an inherited descriptor; nothing
// else carries it.
func TestHandOver(t *testing.T) {
	env := testDaemonEnv(t, nil)
	a, _ := app.Open(app.Options{Getenv: func(k string) string { return env[k] }})
	s := New(a, 2026, static)
	s.keeper.set(CookieUnlocked, "53616c7465645f5f", "")
	extra, keep, err := s.handOver()
	if err != nil || len(extra) != 1 || !strings.HasPrefix(extra[0], HandOverEnv+"=") || keep == nil {
		t.Fatalf("%q %v", extra, err)
	}
	defer keep.Close()
	if strings.Contains(extra[0], "5361") {
		t.Fatal("the cookie is in the environment")
	}
	if extra[0] != HandOverEnv+"="+strconv.Itoa(int(keep.Fd())) {
		t.Fatalf("the variable names another descriptor: %s", extra[0])
	}
	// A restarted daemon takes the descriptor it inherited; in this one
	// process it takes a duplicate, so nothing is closed twice (a second
	// close would hit whatever file reused the number).
	dup, err := syscall.Dup(int(keep.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(HandOverEnv, strconv.Itoa(dup))
	if v, ok := takeHandOver(); !ok || v != "53616c7465645f5f" {
		t.Fatalf("taken: %q %v", v, ok)
	}
	if os.Getenv(HandOverEnv) != "" {
		t.Fatal("the variable stays set")
	}
	// Nothing to hand over while locked.
	s.keeper.set(CookieLocked, "", "refused")
	if extra, keep, _ := s.handOver(); extra != nil || keep != nil {
		t.Fatalf("handed over a locked cookie: %q", extra)
	}
}

// Jobs run when due, survive a restart (the last run is kept), and catch
// up on what was missed.
func TestSchedulerCatchesUp(t *testing.T) {
	dir := t.TempDir()
	clk := clock.NewFake(time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC))
	var runs atomic.Int32
	job := Job{Name: "j", Every: func(time.Time) time.Duration { return time.Hour }, Run: func(context.Context) error { runs.Add(1); return nil }}
	type pass struct {
		now     time.Time
		started []string
	}
	passes := make(chan pass, 16)
	ctx, cancel := context.WithCancel(context.Background())
	s := newScheduler(dir, clk)
	s.passed = func(now time.Time, started []string) {
		select {
		case passes <- pass{now, started}:
		case <-ctx.Done():
		}
	}
	s.add(job)
	go s.loop(ctx, time.Minute)
	waitFor(t, func() bool { return runs.Load() == 1 && !s.states()[0].Running })
	clk.Advance(30 * time.Minute)
	s.Now()
	// A pass that looked at the clock after the advance, and started nothing.
	for due := clk.Now(); ; {
		select {
		case p := <-passes:
			if p.now.Before(due) {
				continue
			}
			if len(p.started) != 0 || runs.Load() != 1 {
				t.Fatalf("ran before it was due: started %q, %d runs", p.started, runs.Load())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no pass after the clock moved on")
		}
		break
	}
	cancel()
	// "Restart" two hours later: it is overdue and runs once.
	clk.Advance(2 * time.Hour)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	s2 := newScheduler(dir, clk)
	if s2.last["j"].IsZero() {
		t.Fatal("last run not kept")
	}
	s2.add(job)
	go s2.loop(ctx2, time.Minute)
	waitFor(t, func() bool { return runs.Load() == 2 })
	if st := s2.states()[0]; st.Every != "1h0m0s" || st.LastRun.IsZero() {
		t.Fatalf("state: %+v", st)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestControlSocketIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run", "daemon.sock")
	ln, err := ListenControl(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if st, _ := os.Stat(filepath.Dir(path)); st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(path); st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("socket mode %v", st.Mode().Perm())
	}
	got := make(chan bool, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			got <- peerIsUs(c)
			c.Close()
		}
	}()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !<-got {
		t.Fatal("our own process was not recognised")
	}
	if _, err := ListenControl(path); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second listener: %v", err)
	}
	_ = strconv.Itoa
}

// A daemon that starts before the SSH agent (at login) unlocks once the
// agent is up and its vault unlocked (the key listed), with one request; a
// refused approval is not asked again.
func TestUnlockWhenTheAgentComesUp(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		ag := agenttest.New(t)
		fp := secrets.Fingerprint(ag.Blob())
		late := filepath.Join(t.TempDir(), "late-agent.sock") // nothing listens yet
		env := testDaemonEnv(t, nil)
		prof := filepath.Join(env["AOC_CONFIG_DIR"], "profile.toml")
		b, _ := os.ReadFile(prof)
		os.WriteFile(prof, append(b, []byte("[secrets]\nstore = \"agent\"\nagent_key = \""+fp+"\"\nagent_socket = \""+late+"\"\n")...), 0o600)
		vault := &secrets.AgentStore{Dir: filepath.Join(env["AOC_CONFIG_DIR"], "secrets"), KeyID: fp, Socket: ag.Sock}
		if err := vault.Set(secrets.SessionCookie, "53616c7465645f5f"); err != nil {
			t.Fatal(err)
		}
		a, err := app.Open(app.Options{Getenv: func(k string) string { return env[k] }})
		if err != nil {
			t.Fatal(err)
		}
		s := New(a, 2026, static)
		if st := s.Unlock(); st != CookieLocked {
			t.Fatalf("agent not up: %s", st)
		}
		tr := newUnlockTrace(&s.keeper)
		seen := 0
		signsBefore := ag.Signs.Load()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { s.unlockWhenAgentUp(ctx, 20*time.Millisecond, time.Minute); close(done) }()
		tr.wait(t, &seen, "a look for the agent before it is up", func(st unlockStep) bool { return st.kind == agentNotYet && st.err != nil })
		// The agent comes up, its vault locked (the key is not listed): a
		// relay at the profile's socket path.
		ag.Hide.Store(true)
		ln, err := net.Listen("unix", late)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					up, err := net.Dial("unix", ag.Sock)
					if err != nil {
						return
					}
					defer up.Close()
					go io.Copy(up, c)
					io.Copy(c, up)
				}()
			}
		}()
		// Up, but the vault is locked: the loop asked the agent, which did
		// not list the key, and goes on waiting; nothing was asked to approve.
		tr.wait(t, &seen, "a look at the agent once it is up", func(st unlockStep) bool { return st.kind == agentNotYet && st.err == nil })
		if state, _, _, _ := s.keeper.snapshot(); state != CookieLocked || ag.Signs.Load() != signsBefore {
			t.Fatalf("vault locked: %s, %d signature requests", state, ag.Signs.Load()-signsBefore)
		}
		ag.Refuse.Store(refuse)
		ag.Hide.Store(false) // the vault is unlocked
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("still waiting after the agent came up")
		}
		cancel()
		ln.Close()
		state, _, _, _ := s.keeper.snapshot()
		if want := map[bool]string{false: CookieUnlocked, true: CookieLocked}[refuse]; state != want {
			t.Errorf("refuse=%v: %s, want %s", refuse, state, want)
		}
		if n := ag.Signs.Load() - signsBefore; n != 1 {
			t.Errorf("refuse=%v: %d signature requests (approvals asked), want 1", refuse, n)
		}
	}
}

// Unlocks take turns: while one waits for approval, the daemon's retry
// skips, and [unlock] pressed meanwhile waits and returns that result;
// one approval is asked, not three.
func TestUnlocksNeverAskTwice(t *testing.T) {
	ag := agenttest.New(t)
	fp := secrets.Fingerprint(ag.Blob())
	env := testDaemonEnv(t, map[string]string{"SSH_AUTH_SOCK": ag.Sock})
	prof := filepath.Join(env["AOC_CONFIG_DIR"], "profile.toml")
	b, _ := os.ReadFile(prof)
	os.WriteFile(prof, append(b, []byte("[secrets]\nstore = \"agent\"\nagent_key = \""+fp+"\"\n")...), 0o600)
	vault := &secrets.AgentStore{Dir: filepath.Join(env["AOC_CONFIG_DIR"], "secrets"), KeyID: fp, Socket: ag.Sock}
	if err := vault.Set(secrets.SessionCookie, "53616c7465645f5f"); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(app.Options{Getenv: func(k string) string { return env[k] }})
	if err != nil {
		t.Fatal(err)
	}
	s := New(a, 2026, static)
	ag.Refuse.Store(true)
	if st := s.Unlock(); st != CookieLocked {
		t.Fatalf("setup: %s", st)
	}
	ag.Refuse.Store(false)
	before := ag.Signs.Load()
	hold := make(chan struct{}) // the person takes a moment to approve
	ag.Hold.Store(&hold)
	tr := newUnlockTrace(&s.keeper)
	seen := 0

	results := make(chan string, 2)
	go func() { results <- s.Unlock() }() // [unlock]
	tr.wait(t, &seen, "the first unlock asking", func(st unlockStep) bool { return st.kind == unlockAsks })
	loopDone := make(chan struct{})
	go func() { s.unlockWhenAgentUp(context.Background(), 20*time.Millisecond, time.Minute); close(loopDone) }()
	tr.wait(t, &seen, "the daemon's retry skipping", func(st unlockStep) bool { return st.kind == agentBusy })
	go func() { results <- s.Unlock() }() // [unlock] again, impatient
	tr.wait(t, &seen, "the second unlock waiting", func(st unlockStep) bool { return st.kind == unlockWaits })
	close(hold) // approved
	for i := 0; i < 2; i++ {
		if st := <-results; st != CookieUnlocked {
			t.Fatalf("unlock %d: %s", i, st)
		}
	}
	select {
	case <-loopDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon's retry still runs after the unlock")
	}
	if n := ag.Signs.Load() - before; n != 1 {
		t.Fatalf("%d approvals asked, want 1", n)
	}
}

// unlockTrace records the keeper's unlock steps for tests to wait on.
type unlockTrace struct {
	mu    sync.Mutex
	steps []unlockStep
	more  chan struct{} // closed (and replaced) at each step
}

func newUnlockTrace(k *keeper) *unlockTrace {
	tr := &unlockTrace{more: make(chan struct{})}
	k.trace = tr.add
	return tr
}

func (tr *unlockTrace) add(s unlockStep) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps = append(tr.steps, s)
	close(tr.more)
	tr.more = make(chan struct{})
}

// wait returns the first step from *from on that ok accepts, at most 10 s
// from now, and moves *from past it.
func (tr *unlockTrace) wait(t *testing.T, from *int, what string, ok func(unlockStep) bool) unlockStep {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		tr.mu.Lock()
		for ; *from < len(tr.steps); *from++ {
			if st := tr.steps[*from]; ok(st) {
				*from++
				tr.mu.Unlock()
				return st
			}
		}
		more := tr.more
		tr.mu.Unlock()
		select {
		case <-more:
		case <-deadline:
			t.Fatalf("no %s", what)
		}
	}
}
