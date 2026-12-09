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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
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
func (*Executor) WorkDir() string    { return GuestWork }

// GuestWork is where a VM has the repo (a copy) and builds and runs in it.
const GuestWork = "/work"

// Supports reports whether the executor has an image here.
func (e *Executor) Supports(name string) bool {
	a, err := LoadAssets(e.Assets)
	if err != nil {
		return false
	}
	_, ok := a.Manifest(name)
	return ok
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
		r.Bench = executor.WithBenchMode(r.Bench)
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
	a, err := LoadAssets(e.Assets)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: no VM assets (%v): run `aoc vm build`", executor.ErrUnsupported, err)
	}
	m, ok := a.Manifest(name)
	if !ok {
		return m, fmt.Errorf("%w: no VM image for %q: run `aoc vm build`", executor.ErrUnsupported, name)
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
		// A test binary is not aoc: run as the helper it would run the
		// tests again, each starting VMs that start more helpers.
		if strings.HasSuffix(exe, ".test") {
			return r, errors.New("no ProxyPipe set: under go test this binary is the test binary, not aoc")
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
	if err := putAux(vmctx, sess, s.Aux); err != nil {
		return r, err
	}
	env := envList(m.BuildEnv)
	proxy := "http://" + ProxyAddr
	env = append(env, "HTTPS_PROXY="+proxy, "https_proxy="+proxy, "HTTP_PROXY="+proxy, "http_proxy="+proxy, "NO_PROXY=localhost,127.0.0.1")
	env = append(env, executor.ModeEnv(s.Mode))
	res, wall, err := sess.Exec(vmctx, agent.Exec{Command: s.Command, Dir: "/work", Env: env, TimeoutNS: int64(s.Timeout)}, s.Output)
	if err != nil {
		return r, err
	}
	r = toResult(res, wall, sess.Hello)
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
	vmctx, cancel := phaseContext(ctx, s.Timeout)
	defer cancel()
	v, err := e.StartRun(vmctx, s)
	if err != nil {
		return executor.Result{}, err
	}
	defer v.Close()
	return v.Run(vmctx, RunOptions{Command: s.Command, Input: s.Input, Timeout: s.Timeout, Output: s.Output, Files: s.Files, Report: s.Report,
		InputKind: s.InputKind, Params: s.Params})
}

// RunVM is a run VM (no network device) holding one build's workspace, for
// one or many runs.
type RunVM struct {
	sess *Session
	env  []string
	gate Gate
}

// RunOptions describe one run in a RunVM.
type RunOptions struct {
	Command string
	Input   string        // host path, copied to GuestInput
	Timeout time.Duration // 0: none
	// Fresh runs in a fresh copy of the workspace with emptied scratch
	// space, so nothing an earlier run wrote is visible (benchmarks).
	Fresh bool
	// Output receives the run's output as it is written (never benchmarks).
	Output executor.OutputFunc
	// Files is the host directory for the run's AOC_OUT (never benchmarks).
	Files string
	// Report is the run's token for the timing harness's report channel
	// (executor.Spec.Report); "" for none.
	Report string
	// InputKind and Params are the run's AOC_INPUT_KIND and AOC_PARAM_*
	// (executor.InputEnv): "" is a real input, as every benchmark's is.
	InputKind string
	Params    map[string]string
}

// collectFiles copies a run's AOC_OUT out of the VM into dir, within the
// executor's limits.
func collectFiles(ctx context.Context, sess *Session, dir string) (int, executor.Dropped, error) {
	pr, pw := io.Pipe()
	type res struct {
		n   int
		d   executor.Dropped
		err error
	}
	done := make(chan res, 1)
	go func() {
		n, d, err := executor.CollectTar(pr, dir)
		io.Copy(io.Discard, pr) // after an error: let the sender finish
		done <- res{n, d, err}
	}()
	gerr := sess.Get(ctx, executor.GuestOut, pw)
	pw.CloseWithError(gerr)
	r := <-done
	if gerr != nil {
		return r.n, r.d, fmt.Errorf("collecting AOC_OUT: %w", gerr)
	}
	return r.n, r.d, r.err
}

// StartRun boots a run VM with the workspace of s's build (s.Executor,
// s.Dir, s.BuildKey, s.Mode; the repo itself when nothing was built).
func (e *Executor) StartRun(ctx context.Context, s executor.Spec) (*RunVM, error) {
	m, err := e.manifest(s.Executor)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	ws, built := e.builds[e.buildKey(s)]
	e.mu.Unlock()
	if !built {
		if ws, err = RepoTar(s.Dir); err != nil {
			return nil, err
		}
	}
	cpus := or(e.RunCPUs, 2)
	gate := CheckGate(cpus)
	var pin []int
	for _, c := range gate.Checks {
		if c.Name == "pinning" && c.OK {
			pin = PinCPUs(cpus)
		}
	}
	sess, err := Start(ctx, SessionOptions{Assets: e.Assets, Executor: s.Executor, CPUs: cpus, MemoryMB: or(e.RunMemMB, 2048), Pin: pin})
	if err != nil {
		return nil, err
	}
	if err := sess.PutRaw(ctx, "/work", bytes.NewReader(ws)); err != nil {
		sess.Close()
		return nil, err
	}
	// The mode is the build's (s.Mode): every run in this VM runs that build.
	return &RunVM{sess: sess, env: append(envList(m.RunEnv), executor.ModeEnv(s.Mode)), gate: gate}, nil
}

// Bench is "canonical" when the benchmark gate passed at boot, else
// "non-canonical: <failed checks>".
func (v *RunVM) Bench() string {
	if v.gate.OK() {
		return "canonical"
	}
	return "non-canonical: " + v.gate.Failures()
}

// Run executes one run.
func (v *RunVM) Run(ctx context.Context, o RunOptions) (executor.Result, error) {
	var r executor.Result
	inputEnv, err := executor.InputEnv("run", o.InputKind, o.Params)
	if err != nil {
		return r, err
	}
	if o.Input != "" {
		in, err := fileTar(o.Input, filepath.Base(GuestInput))
		if err != nil {
			return r, err
		}
		if err := v.sess.PutRaw(ctx, filepath.Dir(GuestInput), bytes.NewReader(in)); err != nil {
			return r, err
		}
	}
	x := agent.Exec{Command: o.Command, Dir: "/work", Env: append(append([]string{}, v.env...), inputEnv...), TimeoutNS: int64(o.Timeout), Fresh: o.Fresh, Report: o.Report}
	if o.Files != "" {
		x.OutDir = executor.GuestOut
	}
	res, wall, err := v.sess.Exec(ctx, x, o.Output)
	if err != nil {
		return r, err
	}
	r = toResult(res, wall, v.sess.Hello)
	r.Solve, r.HasSolve = report.Parse(res.Report, o.Report)
	r.SolveNote = reportNote(v.sess.Hello, o.Report, r.HasSolve)
	if x.OutDir != "" {
		if r.Files, r.Dropped, err = collectFiles(ctx, v.sess, o.Files); err != nil {
			return r, err
		}
	}
	r.Bench = v.Bench()
	if v.sess.Counting != "guest" && r.MetricsNote == "" {
		r.MetricsNote = v.sess.CountNote
	}
	return r, nil
}

// Close shuts the VM down.
func (v *RunVM) Close() error { return v.sess.Close() }

func toResult(a agent.Result, wall time.Duration, h agent.Hello) executor.Result {
	r := executor.Result{Stdout: a.Stdout, Stderr: a.Stderr, ExitCode: a.ExitCode, TimedOut: a.TimedOut, Wall: wall, Instructions: a.Instructions, MetricsNote: a.MetricsErr,
		OutputCut: a.OutputCut}
	if a.WallNS != nil {
		r.ProcWall = time.Duration(*a.WallNS)
	}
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
			// The agent's text already starts with the same words.
			r.Err = fmt.Errorf("%w%s%s", executor.ErrStdoutLimit, strings.TrimPrefix(a.Err, executor.ErrStdoutLimit.Error()), oldAgentLimit(h))
		} else {
			r.Err = errors.New(a.Err)
		}
	}
	r.Self, r.HasSelf = executor.SelfTiming(r.Stderr)
	return r
}

// reportNote says why a run that asked for a solve time (token) got none
// when its guest agent is the reason: the agent's hello lacks the report
// capability (agent.CapReport), so the run says plainly that its agent is
// too old rather than leaving the host to guess. The token is sent all the
// same (agents ignore what they do not know, and the first agents with the
// report channel predate the capability), so this is only said when no
// solve time came back.
func reportNote(h agent.Hello, token string, got bool) string {
	if token == "" || got || h.Has(agent.CapReport) {
		return ""
	}
	return "timing harness: the VM's guest agent (from " + h.BuildName() + ") does not report solve times; timed as a process. aoc refreshes the agent from the aoc-agent next to it (make install) before the next VM boots"
}

// oldAgentLimit is what a stdout overflow adds when the guest agent is from
// before CapStream256: its limits are the old 16 MiB, not 256, and the
// fix is a newer agent, not a quieter solution.
func oldAgentLimit(h agent.Hello) string {
	if h.Has(agent.CapStream256) {
		return ""
	}
	return " (the VM's guest agent, from " + h.BuildName() + ", stops at 16 MiB per stream; aoc refreshes the agent from the aoc-agent next to it (make install) before the next VM boots)"
}

// putAux adds a build's aux files (executor.Spec.Aux) to the VM's /work.
func putAux(ctx context.Context, sess *Session, aux map[string][]byte) error {
	if len(aux) == 0 {
		return nil
	}
	names := make([]string, 0, len(aux))
	for n := range aux {
		if !filepath.IsLocal(n) {
			return fmt.Errorf("aux file %q: not a path inside the workspace", n)
		}
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(n), Mode: 0o644, Size: int64(len(aux[n])), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := tw.Write(aux[n]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return sess.PutRaw(ctx, GuestWork, &buf)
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
	files, err := repofiles.List(dir)
	if err != nil {
		return nil, err
	}
	for i, f := range files {
		files[i] = filepath.FromSlash(f)
	}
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
