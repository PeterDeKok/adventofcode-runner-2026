package vm

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// GuestInput is where a run VM finds the input.
const GuestInput = "/input/input.txt"

// MaxRepo bounds the code sent into a VM.
const MaxRepo = 256 << 20

// Executor runs phases in VMs. Builds run in a build VM (registry access
// through the proxy, writable dependency cache); runs in a fresh run VM per
// input, with no network device. A build's workspace is kept in memory and
// copied into each run VM.
type Executor struct {
	Assets    string
	RunCPUs   int
	RunMemMB  int
	BuildCPUs int
	BuildMem  int
	// ProxyPipe is the command QEMU runs per proxied connection; the proxy
	// socket path is appended (default: this binary's `vm proxy-pipe`).
	ProxyPipe []string
	// Proxy, if set, adjusts the build proxy (tests).
	Proxy func(*Proxy)
	Log   io.Writer

	mu     sync.Mutex
	builds map[string][]byte
}

func (*Executor) Name() string       { return "vm" }
func (*Executor) GuestInput() string { return GuestInput }

// Supports reports whether the executor has an image here.
func (e *Executor) Supports(name string) bool {
	a, err := LoadAssets(e.Assets)
	if err != nil {
		return false
	}
	_, ok := a.Images[name]
	ms, _ := Manifests()
	_, known := ms[name]
	return ok && known
}

func (e *Executor) log(f string, args ...any) {
	if e.Log != nil {
		fmt.Fprintf(e.Log, f, args...)
	}
}

// Run executes one phase.
func (e *Executor) Run(ctx context.Context, s executor.Spec) executor.Result {
	start := time.Now()
	var r executor.Result
	var err error
	if s.Phase == "build" {
		r, err = e.build(ctx, s)
	} else {
		r, err = e.run(ctx, s)
	}
	if err != nil {
		r.Err, r.ExitCode = err, -1
		if errors.Is(err, context.DeadlineExceeded) {
			r.TimedOut = true
		}
	}
	if r.Wall == 0 {
		r.Wall = time.Since(start)
	}
	return r
}

func (e *Executor) manifest(name string) (Manifest, error) {
	ms, err := Manifests()
	if err != nil {
		return Manifest{}, err
	}
	m, ok := ms[name]
	if !ok {
		return m, fmt.Errorf("%w: executor %q", executor.ErrUnsupported, name)
	}
	if !e.Supports(name) {
		return m, fmt.Errorf("no VM image for %q: run `aoc vm build`", name)
	}
	return m, nil
}

func (e *Executor) buildKey(s executor.Spec) string { return s.Dir + "\x00" + s.BuildKey }

func (e *Executor) build(ctx context.Context, s executor.Spec) (executor.Result, error) {
	var r executor.Result
	m, err := e.manifest(s.Executor)
	if err != nil {
		return r, err
	}
	repo, err := RepoTar(s.Dir)
	if err != nil {
		return r, err
	}
	// One build VM at a time per executor: the dependency cache is writable.
	cache, unlock, err := e.cacheDisk(s.Executor)
	if err != nil {
		return r, err
	}
	defer unlock()
	dir, err := os.MkdirTemp("", "aoc-proxy-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	px, err := StartProxy(dir, m.Allow)
	if err != nil {
		return r, err
	}
	defer px.Close()
	if e.Proxy != nil {
		e.Proxy(px)
	}
	pipe := e.ProxyPipe
	if pipe == nil {
		exe, err := os.Executable()
		if err != nil {
			return r, err
		}
		pipe = []string{exe, "vm", "proxy-pipe"}
	}
	vmctx, cancel := phaseContext(ctx, s.Timeout)
	defer cancel()
	e.log("build VM (%s): booting\n", s.Executor)
	sess, err := Start(vmctx, SessionOptions{
		Assets: e.Assets, Executor: s.Executor, CPUs: or(e.BuildCPUs, 4), MemoryMB: or(e.BuildMem, 4096),
		CacheDisk: cache, ProxyCmd: append(append([]string{}, pipe...), px.Sock),
	})
	if err != nil {
		return r, err
	}
	defer sess.Close()
	if err := sess.PutRaw(vmctx, "/work", bytes.NewReader(repo)); err != nil {
		return r, err
	}
	env := envList(m.BuildEnv)
	proxy := "http://" + ProxyAddr
	env = append(env, "HTTPS_PROXY="+proxy, "https_proxy="+proxy, "HTTP_PROXY="+proxy, "http_proxy="+proxy, "NO_PROXY=localhost,127.0.0.1")
	res, wall, err := sess.Exec(vmctx, agent.Exec{Command: s.Command, Dir: "/work", Env: env, TimeoutNS: int64(s.Timeout)})
	if err != nil {
		return r, err
	}
	r = toResult(res, wall)
	if r.Err != nil {
		if refused := refusals(px.Log()); refused != "" {
			r.Stderr = append(r.Stderr, []byte("\naoc: the build VM's proxy refused: "+refused)...)
		}
		return r, nil
	}
	var ws bytes.Buffer
	if err := sess.Get(vmctx, "/work", &ws); err != nil {
		return r, err
	}
	e.mu.Lock()
	if e.builds == nil {
		e.builds = map[string][]byte{}
	}
	e.builds[e.buildKey(s)] = ws.Bytes()
	e.mu.Unlock()
	return r, nil
}

func (e *Executor) run(ctx context.Context, s executor.Spec) (executor.Result, error) {
	var r executor.Result
	m, err := e.manifest(s.Executor)
	if err != nil {
		return r, err
	}
	e.mu.Lock()
	ws, built := e.builds[e.buildKey(s)]
	e.mu.Unlock()
	if !built {
		if ws, err = RepoTar(s.Dir); err != nil {
			return r, err
		}
	}
	vmctx, cancel := phaseContext(ctx, s.Timeout)
	defer cancel()
	cpus := or(e.RunCPUs, 2)
	gate := CheckGate(cpus)
	var pin []int
	for _, c := range gate.Checks {
		if c.Name == "pinning" && c.OK {
			pin = PinCPUs(cpus)
		}
	}
	sess, err := Start(vmctx, SessionOptions{Assets: e.Assets, Executor: s.Executor, CPUs: cpus, MemoryMB: or(e.RunMemMB, 2048), Pin: pin})
	if err != nil {
		return r, err
	}
	defer sess.Close()
	if err := sess.PutRaw(vmctx, "/work", bytes.NewReader(ws)); err != nil {
		return r, err
	}
	if s.Input != "" {
		in, err := fileTar(s.Input, filepath.Base(GuestInput))
		if err != nil {
			return r, err
		}
		if err := sess.PutRaw(vmctx, filepath.Dir(GuestInput), bytes.NewReader(in)); err != nil {
			return r, err
		}
	}
	res, wall, err := sess.Exec(vmctx, agent.Exec{Command: s.Command, Dir: "/work", Env: envList(m.RunEnv), TimeoutNS: int64(s.Timeout)})
	if err != nil {
		return r, err
	}
	r = toResult(res, wall)
	r.Bench = "canonical"
	if !gate.OK() {
		r.Bench = "non-canonical: " + gate.Failures()
	}
	if sess.Counting != "guest" && r.MetricsNote == "" {
		r.MetricsNote = sess.CountNote
	}
	return r, nil
}

func toResult(a agent.Result, wall time.Duration) executor.Result {
	r := executor.Result{Stdout: a.Stdout, Stderr: a.Stderr, ExitCode: a.ExitCode, TimedOut: a.TimedOut, Wall: wall, Instructions: a.Instructions, MetricsNote: a.MetricsErr}
	if a.UserNS != nil {
		r.User = time.Duration(*a.UserNS)
	}
	if a.SysNS != nil {
		r.Sys = time.Duration(*a.SysNS)
	}
	if a.PeakMemory != nil {
		r.PeakRSS = *a.PeakMemory
	}
	if a.Err != "" {
		if a.StdoutOverflow {
			r.Err = fmt.Errorf("%w: %s", executor.ErrStdoutLimit, a.Err)
		} else {
			r.Err = errors.New(a.Err)
		}
	}
	r.Self, r.HasSelf = executor.SelfTiming(r.Stderr)
	return r
}

// phaseContext allows the phase's own limit plus booting and copying.
func phaseContext(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, limit+2*time.Minute)
}

// cacheDisk returns the executor's writable dependency cache, created from
// the empty template on first use, locked for the build.
func (e *Executor) cacheDisk(name string) (string, func(), error) {
	p := filepath.Join(e.Assets, "caches", name+".ext4")
	lock, err := store.LockFile(p)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		if err := sparseCopy(filepath.Join(e.Assets, "cache-template.ext4"), p); err != nil {
			lock.Unlock()
			return "", nil, err
		}
	}
	return p, func() { lock.Unlock() }, nil
}

// RepoTar packs the code a VM gets: in a git checkout, the tracked and
// untracked-but-not-ignored files (so gitignored inputs and build output
// stay out); elsewhere every file except .git.
func RepoTar(dir string) ([]byte, error) {
	var files []string
	if out, err := exec.Command("git", "-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output(); err == nil {
		for _, f := range strings.Split(string(out), "\x00") {
			if f == "" {
				continue
			}
			if st, err := os.Lstat(filepath.Join(dir, f)); err == nil && !st.IsDir() {
				files = append(files, f)
			}
		}
	} else {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				files = append(files, rel)
			}
			return nil
		})
	}
	sort.Strings(files)
	var total int64
	for _, f := range files {
		if st, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			total += st.Size()
		}
	}
	if total > MaxRepo {
		return nil, fmt.Errorf("solution repo too large for a VM: %d MiB of files (limit %d MiB)", total>>20, MaxRepo>>20)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := agent.AddTree(tw, dir, files); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func fileTar(path, name string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o444, Size: int64(len(b)), Typeflag: tar.TypeReg})
	tw.Write(b)
	tw.Close()
	return buf.Bytes(), nil
}

func envList(m map[string]string) []string {
	var out []string
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func refusals(log []string) string {
	var r []string
	for _, l := range log {
		if strings.HasPrefix(l, "refused ") {
			r = append(r, strings.TrimPrefix(l, "refused "))
		}
	}
	return strings.Join(r, ", ")
}

func or(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// sparseCopy copies a mostly empty image without materialising its holes.
func sparseCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return sparseWrite(in, dst)
}
