package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
)

// The pprof and trace web UIs of a profile run's files: the daemon starts
// `go tool pprof -http` or `go tool trace -http` on the host for one of
// the run's files (by the run's id and a fixed file name, never a path
// from the request), loopback only, and the dashboard opens it in a new
// tab. The tool is reached through a small proxy of ours on another
// loopback port: it refuses foreign Host headers (pprof's own server does
// not: DNS rebinding could read the profile) and it sees every request,
// so a UI nobody has used for toolIdle is stopped. One process per run
// and file, reused while it lives; all stop with the daemon.

// toolIdle: a UI with no requests for this long is stopped.
const toolIdle = 10 * time.Minute

// toolStart: how long a tool may take to say where it listens (go tool
// trace parses the whole trace first).
const toolStart = 2 * time.Minute

// toolKind is a web UI the dashboard can ask for: the run file it opens
// and the go command line for it.
type toolKind struct {
	file string
	args func(path string) []string
}

var toolKinds = map[string]toolKind{
	// -http with an empty port: pprof picks a free one and prints it (with
	// port 0 it would print ":0").
	"pprof-cpu":    {profile.CPUFile, pprofArgs},
	"pprof-allocs": {profile.AllocsFile, pprofArgs},
	"trace":        {profile.TraceFile, func(p string) []string { return []string{"tool", "trace", "-http=127.0.0.1:0", p} }},
}

func pprofArgs(p string) []string {
	return []string{"tool", "pprof", "-http=127.0.0.1:", "-no_browser", p}
}

// toolURL is how both tools say where they listen ("Serving web UI on
// http://127.0.0.1:41234", "Trace viewer is listening on http://127.0.0.1:41234").
var toolURL = regexp.MustCompile(`http://127\.0\.0\.1:([1-9][0-9]*)`)

// errNoGo: no Go toolchain where the daemon runs.
var errNoGo = errors.New("no Go toolchain on this machine (go is not in the daemon's PATH): the pprof and trace web UIs run `go tool` on the host; the files are still there to copy")

type toolKey struct {
	year, day int
	run, tool string
}

// toolUIs are the running web UIs.
type toolUIs struct {
	mu    sync.Mutex
	procs map[toolKey]*toolUI
	// command builds a tool's process from its go arguments (nil:
	// goCommand); lookGo says whether there is a go to run (nil:
	// exec.LookPath). Tests substitute both.
	command func(ctx context.Context, args []string) *exec.Cmd
	lookGo  func() error
	idle    time.Duration // 0: toolIdle
	start   time.Duration // 0: toolStart
	now     func() time.Time
	reaper  bool // the idle check runs
}

// toolUI is one running tool behind its proxy.
type toolUI struct {
	ready chan struct{} // closed once url or err is set
	url   string        // the proxy's URL
	err   error
	cmd   *exec.Cmd
	proxy *http.Server
	last  atomic.Int64  // unix ns of the last request (or open)
	done  chan struct{} // closed when the process has exited
}

func goCommand(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, "go", args...)
}

func (m *toolUIs) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *toolUIs) hasGo() error {
	if m.lookGo != nil {
		return m.lookGo()
	}
	if _, err := exec.LookPath("go"); err != nil {
		return errNoGo
	}
	return nil
}

// open returns the URL of the tool for key, started with args unless it
// runs already (reused). ctx bounds the process (the daemon's, not the
// request's).
func (m *toolUIs) open(ctx context.Context, key toolKey, args []string) (string, bool, error) {
	m.mu.Lock()
	if m.procs == nil {
		m.procs = map[toolKey]*toolUI{}
	}
	if !m.reaper {
		m.reaper = true
		go m.reap(ctx)
	}
	if p, ok := m.procs[key]; ok {
		m.mu.Unlock()
		<-p.ready
		select {
		case <-p.done:
		default:
			if p.err == nil {
				p.last.Store(m.clock().UnixNano())
				return p.url, true, nil
			}
		}
		// It failed or exited since: start another.
		m.mu.Lock()
		if m.procs[key] == p {
			delete(m.procs, key)
		}
		m.mu.Unlock()
		return m.open(ctx, key, args)
	}
	p := &toolUI{ready: make(chan struct{}), done: make(chan struct{})}
	m.procs[key] = p
	m.mu.Unlock()
	p.err = m.launch(ctx, p, args)
	p.last.Store(m.clock().UnixNano())
	close(p.ready)
	if p.err != nil {
		m.mu.Lock()
		if m.procs[key] == p {
			delete(m.procs, key)
		}
		m.mu.Unlock()
		return "", false, p.err
	}
	go func() {
		<-p.done
		p.proxy.Close()
		m.mu.Lock()
		if m.procs[key] == p {
			delete(m.procs, key)
		}
		m.mu.Unlock()
	}()
	return p.url, false, nil
}

// launch starts the tool, waits until it says where it listens and
// accepts connections there, and puts the proxy in front of it.
func (m *toolUIs) launch(ctx context.Context, p *toolUI, args []string) error {
	mk := m.command
	if mk == nil {
		mk = goCommand
	}
	cmd := mk(ctx, args)
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	// go tool trace opens a browser whatever its flags; $BROWSER comes
	// first in its list, and `true` opens nothing.
	cmd.Env = append(cmd.Env, "BROWSER=true")
	cmd.SysProcAttr = toolProcAttr()
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("go %s: %w", strings.Join(args[:2], " "), err)
	}
	p.cmd = cmd
	found := make(chan string, 1)
	var tailMu sync.Mutex
	var tail []string
	go func() {
		sc := bufio.NewScanner(pr)
		sent := false
		for sc.Scan() {
			l := sc.Text()
			if !sent {
				if mm := toolURL.FindString(l); mm != "" {
					found <- mm
					sent = true
				}
			}
			tailMu.Lock()
			if tail = append(tail, l); len(tail) > 5 {
				tail = tail[1:]
			}
			tailMu.Unlock()
		}
		io.Copy(io.Discard, pr)
	}()
	go func() {
		cmd.Wait()
		pw.Close()
		close(p.done)
	}()
	said := func() string {
		tailMu.Lock()
		defer tailMu.Unlock()
		if len(tail) == 0 {
			return ""
		}
		return ": " + strings.Join(tail, " / ")
	}
	limit := m.start
	if limit == 0 {
		limit = toolStart
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	var target string
	select {
	case target = <-found:
	case <-p.done:
		return fmt.Errorf("go %s stopped before it served%s", strings.Join(args[:2], " "), said())
	case <-deadline.C:
		m.kill(p)
		return fmt.Errorf("go %s did not start serving within %s%s", strings.Join(args[:2], " "), limit, said())
	}
	// pprof says where before it listens.
	host := strings.TrimPrefix(target, "http://")
	for {
		c, err := net.DialTimeout("tcp", host, time.Second)
		if err == nil {
			c.Close()
			break
		}
		select {
		case <-p.done:
			return fmt.Errorf("go %s stopped before it served%s", strings.Join(args[:2], " "), said())
		case <-deadline.C:
			m.kill(p)
			return fmt.Errorf("go %s did not accept connections within %s", strings.Join(args[:2], " "), limit)
		case <-time.After(50 * time.Millisecond):
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		m.kill(p)
		return err
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	to, _ := url.Parse(target)
	rp := &httputil.ReverseProxy{
		Rewrite:  func(r *httputil.ProxyRequest) { r.SetURL(to); r.Out.Host = to.Host },
		ErrorLog: log.New(io.Discard, "", 0),
	}
	p.proxy = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pt, err := net.SplitHostPort(r.Host)
		if err != nil || !loopbackName(strings.Trim(h, "[]")) || pt != port {
			http.Error(w, "wrong host", http.StatusForbidden) // DNS rebinding
			return
		}
		p.last.Store(m.clock().UnixNano())
		rp.ServeHTTP(w, r)
	})}
	go p.proxy.Serve(ln)
	p.url = "http://127.0.0.1:" + port + "/"
	return nil
}

func (m *toolUIs) kill(p *toolUI) {
	if p.cmd != nil && p.cmd.Process != nil {
		syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// reap stops idle tools every so often, and all of them when ctx ends.
func (m *toolUIs) reap(ctx context.Context) {
	every := m.idleFor() / 10
	if every > time.Minute {
		every = time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.closeAll()
			return
		case <-t.C:
			m.stopIdle()
		}
	}
}

func (m *toolUIs) idleFor() time.Duration {
	if m.idle > 0 {
		return m.idle
	}
	return toolIdle
}

// stopIdle stops the tools nobody has used for the idle time.
func (m *toolUIs) stopIdle() {
	cut := m.clock().Add(-m.idleFor()).UnixNano()
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.procs {
		select {
		case <-p.ready:
		default:
			continue // starting
		}
		if p.err == nil && p.last.Load() < cut {
			m.kill(p)
			delete(m.procs, k)
		}
	}
}

// closeAll stops every tool (daemon shutdown).
func (m *toolUIs) closeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.procs {
		m.kill(p)
		if p.proxy != nil {
			p.proxy.Close()
		}
		delete(m.procs, k)
	}
}

// handleRunTool starts (or reuses) a web UI for one of a run's profile
// files: POST {"tool": "pprof-cpu" | "pprof-allocs" | "trace"} →
// {"url": "http://127.0.0.1:PORT/", "reused": bool}.
func (s *Server) handleRunTool(w http.ResponseWriter, r *http.Request) {
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err != nil || s.App.Calendar.Check(year, day) != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad day"))
		return
	}
	var req struct {
		Tool string `json:"tool"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	kind, ok := toolKinds[req.Tool]
	if !ok {
		apiError(w, http.StatusBadRequest, errors.New("tool: pprof-cpu, pprof-allocs or trace"))
		return
	}
	id := r.PathValue("id")
	dir, ok := s.runFilesDir(year, day, id)
	if !ok {
		apiError(w, http.StatusNotFound, errors.New("no files for that run"))
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		apiError(w, http.StatusNotFound, errors.New("no files for that run"))
		return
	}
	st, err := root.Lstat(kind.file)
	root.Close()
	if err != nil || !st.Mode().IsRegular() {
		apiError(w, http.StatusNotFound, fmt.Errorf("this run has no %s", kind.file))
		return
	}
	if err := s.tools.hasGo(); err != nil {
		apiError(w, http.StatusNotImplemented, err)
		return
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	u, reused, err := s.tools.open(ctx, toolKey{year, day, id, req.Tool}, kind.args(filepath.Join(dir, kind.file)))
	if err != nil {
		apiError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, map[string]any{"url": u, "reused": reused})
}
