package vm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Dev is the development executor: one warm VM per (repo, executor), kept
// between runs so the edit-build-run loop costs about what it costs
// natively, with the board's environment (image toolchain, kernel, CPU and
// memory limits, no home directory, no network while the code runs).
//
// Each build (or run, when there is nothing to build) replaces /work with
// the repo's files. Builds may reach the registry through the proxy; runs
// and tests may not (the proxy is closed and its tunnels cut). State other
// than /work persists between runs, so dev runs are never canonical:
// benchmarks use the isolated Executor.
type Dev struct {
	Assets    string
	CPUs      int // default 4
	MemoryMB  int // default 4096
	ProxyPipe []string
	Log       io.Writer
	// Idle closes a VM unused this long (0: never; the owner closes them).
	Idle time.Duration
	// Caches holds the dev cache disks (default: the assets' caches/); tests
	// use their own, so they never wait on the daemon's warm VM.
	Caches string

	mu      sync.Mutex
	vms     map[string]*devVM
	janitor bool

	// waits, if set, is told when a run has the pool's VM and is about to
	// wait for its turn on it (tests wait on it instead of sleeping). Nil
	// outside tests.
	waits func()
}

type devVM struct {
	mu        sync.Mutex // one exec at a time
	sess      *Session
	exited    <-chan struct{} // the session's, kept: sess is cleared on close
	px        *Proxy
	pxDir     string
	unlock    func()
	buildEnv  []string
	runEnv    []string
	last      time.Time
	executor  string
	repo      string
	syncedFor string // the build key /work was last synced for
	// agentDisk is the guest agent's boot disk as it was when the VM
	// booted (nil: none, an image with the agent inside); agentChanged
	// compares it with the one there now.
	agentDisk os.FileInfo
}

// agentChanged reports whether the assets' guest agent boot disk is
// another file than the one the VM booted (SyncAgent replaces it by
// rename): the VM runs an older agent and is replaced between runs.
func (v *devVM) agentChanged(assets string) bool {
	fi, err := os.Stat(AgentDiskPath(assets))
	if v.agentDisk == nil {
		return err == nil
	}
	return err == nil && !os.SameFile(v.agentDisk, fi)
}

// ErrDevBusy means another process holds an executor's dev VM.
var ErrDevBusy = errors.New("dev VM busy")

// DevBench labels dev runs (they skip the benchmark gate and fresh VMs).
const DevBench = "dev: warm VM, not a benchmark"

func (*Dev) Name() string       { return "vm-dev" }
func (*Dev) GuestInput() string { return GuestInput }
func (*Dev) WorkDir() string    { return GuestWork }

// Supports reports whether the executor has an image here.
func (d *Dev) Supports(name string) bool { return (&Executor{Assets: d.Assets}).Supports(name) }

// devKey: one dev VM per executor, whatever the repo. Every build (and
// a run whose build key or repo changed) replaces /work with the repo's
// files, so repos take turns; per-repo VMs would also each need the
// executor's one dev cache disk, which only one VM can hold.
func devKey(executorName string) string { return executorName }

// Warm boots the VM for a repo and executor ahead of use (before an unlock).
func (d *Dev) Warm(ctx context.Context, executorName, repo string) error {
	_, err := d.get(ctx, executorName, repo)
	return err
}

// Running lists the warm VMs as "executor repo": only live ones. A VM
// that died (a cancelled run kills it) stays in the pool until the next
// run replaces it, and must not show as warm meanwhile.
func (d *Dev) Running() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, v := range d.vms {
		select {
		case <-v.exited:
			continue
		default:
		}
		out = append(out, v.executor+" "+v.repo)
	}
	return out
}

// Close shuts every VM down.
func (d *Dev) Close() error {
	d.mu.Lock()
	vms := d.vms
	d.vms = nil
	d.mu.Unlock()
	for _, v := range vms {
		v.close()
	}
	return nil
}

func (v *devVM) close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.sess != nil {
		v.sess.Close()
		v.sess = nil
	}
	if v.px != nil {
		v.px.Close()
		os.RemoveAll(v.pxDir)
		v.px = nil
	}
	if v.unlock != nil {
		v.unlock()
		v.unlock = nil
	}
}

func (d *Dev) get(ctx context.Context, executorName, repo string) (*devVM, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	key := devKey(executorName)
	d.mu.Lock()
	if v, ok := d.vms[key]; ok {
		select {
		case <-v.exited:
			delete(d.vms, key) // it died: boot a new one
			d.mu.Unlock()
			v.close()
			d.mu.Lock()
		default:
			v.repo = abs // the repo it serves now (Running)
			d.mu.Unlock()
			return v, nil
		}
	}
	d.mu.Unlock()

	v, err := d.boot(ctx, executorName, abs)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.vms == nil {
		d.vms = map[string]*devVM{}
	}
	if old, ok := d.vms[key]; ok { // booted concurrently: keep one
		go v.close()
		return old, nil
	}
	d.vms[key] = v
	if d.Idle > 0 && !d.janitor {
		d.janitor = true
		go d.sweep()
	}
	return v, nil
}

func (d *Dev) boot(ctx context.Context, executorName, repo string) (*devVM, error) {
	var m Manifest
	a, err := LoadAssets(d.Assets)
	ok := err == nil
	if ok {
		m, ok = a.Manifest(executorName)
	}
	if !ok {
		return nil, fmt.Errorf("%w: no VM image for %q here (aoc vm build, or a release download)", executor.ErrUnsupported, executorName)
	}
	// The dev VM's own dependency cache: the build VMs' one is locked per
	// build, and a dev VM lives for many.
	caches := d.Caches
	if caches == "" {
		caches = filepath.Join(d.Assets, "caches")
	}
	cachePath := filepath.Join(caches, executorName+"-dev.ext4")
	lock, err := store.TryLockFile(cachePath)
	if err != nil {
		return nil, fmt.Errorf("the %s dev VM's cache disk: %w", executorName, err)
	}
	if lock == nil { // held elsewhere: TryLockFile reports that as no lock, not an error
		return nil, fmt.Errorf("%w: another aoc process (the daemon, or a test) has the %s dev VM", ErrDevBusy, executorName)
	}
	if _, err := os.Stat(cachePath); errors.Is(err, os.ErrNotExist) {
		if err := sparseCopy(filepath.Join(d.Assets, "cache-template.ext4"), cachePath); err != nil {
			lock.Unlock()
			return nil, err
		}
	}
	v := &devVM{executor: executorName, repo: repo, unlock: func() { lock.Unlock() }, last: time.Now()}
	if v.pxDir, err = os.MkdirTemp("", "aoc-dev-proxy-"); err != nil {
		v.close()
		return nil, err
	}
	if v.px, err = StartProxy(v.pxDir, m.Allow); err != nil {
		v.close()
		return nil, err
	}
	v.px.SetOpen(false)
	pipe := d.ProxyPipe
	if pipe == nil {
		exe, err := os.Executable()
		if err != nil {
			v.close()
			return nil, err
		}
		// A test binary is not aoc: run as the helper it would run the
		// tests again, each starting VMs that start more helpers.
		if strings.HasSuffix(exe, ".test") {
			v.close()
			return nil, errors.New("no ProxyPipe set: under go test this binary is the test binary, not aoc")
		}
		pipe = []string{exe, "vm", "proxy-pipe"}
	}
	if d.Log != nil {
		fmt.Fprintf(d.Log, "dev VM (%s): booting\n", executorName)
	}
	// The VM outlives this request: boot with a context of its own.
	bctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-bctx.Done():
		}
	}()
	// Before Start: a disk swapped between this and QEMU opening it only
	// costs one more reboot (agentChanged), never a stale agent unnoticed.
	if fi, err := os.Stat(AgentDiskPath(d.Assets)); err == nil {
		v.agentDisk = fi
	}
	v.sess, err = Start(bctx, SessionOptions{
		Assets: d.Assets, Executor: executorName, CPUs: or(d.CPUs, 4), MemoryMB: or(d.MemoryMB, 4096),
		CacheDisk: cachePath, ProxyCmd: append(append([]string{}, pipe...), v.px.Sock),
	})
	if err != nil {
		v.close()
		return nil, err
	}
	v.exited = v.sess.exited
	proxy := "http://" + ProxyAddr
	v.buildEnv = append(envList(m.BuildEnv), "HTTPS_PROXY="+proxy, "https_proxy="+proxy, "HTTP_PROXY="+proxy, "http_proxy="+proxy, "NO_PROXY=localhost,127.0.0.1")
	// Runs and tests use the build environment too (Go's GOCACHE on the
	// cache disk, so `go test` builds incrementally); the proxy is closed.
	v.runEnv = append(append([]string{}, v.buildEnv...), envList(m.RunEnv)...)
	return v, nil
}

func (d *Dev) sweep() {
	for {
		time.Sleep(time.Minute)
		for _, v := range d.idle() {
			if d.Log != nil {
				fmt.Fprintf(d.Log, "dev VM (%s): idle for %s, shutting down\n", v.executor, d.Idle)
			}
			v.close()
		}
	}
}

// idle takes the VMs unused for d.Idle out of the pool. A VM whose lock is
// taken is running something, so it is not idle; it is never waited for
// here, because d.mu is held and a long run would block everything that
// asks the pool meanwhile (the dashboard's state, for one).
func (d *Dev) idle() []*devVM {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []*devVM
	for k, v := range d.vms {
		if !v.mu.TryLock() {
			continue
		}
		old := time.Since(v.last) > d.Idle
		v.mu.Unlock()
		if old {
			out = append(out, v)
			delete(d.vms, k)
		}
	}
	return out
}

// held gets the executor's VM and holds it (v.mu locked). The VM can die
// while a run waits for it: get hands out the live VM a cancelled run still
// holds, and cancelling that run kills it. A VM found dead once held is
// dropped and a fresh one booted, instead of failing every step with "VM
// stopped" (a watch run cancelled by r did exactly that).
func (d *Dev) held(ctx context.Context, executorName, repo string) (*devVM, error) {
	renewed := false
	for attempt := 0; ; attempt++ {
		v, err := d.get(ctx, executorName, repo)
		if err != nil {
			return nil, err
		}
		if d.waits != nil {
			d.waits()
		}
		v.mu.Lock()
		if v.sess == nil {
			v.mu.Unlock()
			return nil, errors.New("the dev VM was shut down")
		}
		select {
		case <-v.sess.exited:
		default:
			if renewed || !v.agentChanged(d.Assets) {
				return v, nil
			}
			// A new guest agent since it booted (SyncAgent): replace the
			// VM now, between runs (v.mu is held: it runs nothing), so
			// this run gets the agent this aoc installed. Once per run.
			renewed = true
			if d.Log != nil {
				fmt.Fprintf(d.Log, "dev VM (%s): a new guest agent is installed, restarting it\n", executorName)
			}
			d.forget(executorName, v)
			v.mu.Unlock()
			v.close()
			attempt--
			continue
		}
		why := v.sess.why()
		v.mu.Unlock()
		if attempt > 0 {
			return nil, fmt.Errorf("VM stopped: %s", why)
		}
		d.forget(executorName, v)
		v.close()
	}
}

// forget takes v out of the pool (when it is still the executor's VM).
func (d *Dev) forget(executorName string, v *devVM) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.vms[devKey(executorName)] == v {
		delete(d.vms, devKey(executorName))
	}
}

// Run executes one phase in the repo's dev VM.
func (d *Dev) Run(ctx context.Context, s executor.Spec) executor.Result {
	start := time.Now()
	r, err := d.run(ctx, s)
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

func (d *Dev) run(ctx context.Context, s executor.Spec) (executor.Result, error) {
	var r executor.Result
	// AOC_* is the tool's (AOC_MODE, AOC_INPUT_KIND, AOC_PARAM_*), as natively.
	if err := executor.CheckEnv(s.Env); err != nil {
		return r, err
	}
	inputEnv, err := executor.InputEnv(s.Phase, s.InputKind, s.Params)
	if err != nil {
		return r, err
	}
	v, err := d.held(ctx, s.Executor, s.Dir)
	if err != nil {
		return r, err
	}
	defer v.mu.Unlock()
	defer func() { v.last = time.Now() }()
	ctx, cancel := phaseContext(ctx, s.Timeout)
	defer cancel()

	// /work gets the repo for a build, and for a run or test that has no
	// build of its own (the build key ties a run to the build it uses).
	syncKey := s.BuildKey + "\x00" + s.Dir
	if s.Phase == "build" || s.Phase == "test" || s.BuildKey == "" || v.syncedFor != syncKey {
		if err := v.sync(ctx, s.Dir); err != nil {
			return r, err
		}
		v.syncedFor = syncKey
	}
	if s.Phase == "build" {
		if err := putAux(ctx, v.sess, s.Aux); err != nil {
			return r, err
		}
	}
	env := append(append([]string{}, v.runEnv...), s.Env...)
	switch s.Phase {
	case "build":
		env = append(append([]string{}, v.buildEnv...), s.Env...)
		v.px.SetOpen(true)
		defer v.px.SetOpen(false)
	case "test":
		var err error
		if env, err = v.putSamples(ctx, env); err != nil {
			return r, err
		}
	}
	if s.Input != "" {
		in, err := fileTar(s.Input, filepath.Base(GuestInput))
		if err != nil {
			return r, err
		}
		if err := v.sess.PutRaw(ctx, filepath.Dir(GuestInput), bytes.NewReader(in)); err != nil {
			return r, err
		}
	}
	env = append(append(env, executor.ModeEnv(s.Mode)), inputEnv...)
	x := agent.Exec{Command: s.Command, Dir: "/work", Env: env, TimeoutNS: int64(s.Timeout), Report: s.Report}
	if s.Files != "" && s.Phase != "build" {
		x.OutDir = executor.GuestOut
	}
	res, wall, err := v.sess.Exec(ctx, x, s.Output)
	if err != nil {
		return r, err
	}
	r = toResult(res, wall, v.sess.Hello)
	r.Solve, r.HasSolve = report.Parse(res.Report, s.Report)
	r.SolveNote = reportNote(v.sess.Hello, s.Report, r.HasSolve)
	if x.OutDir != "" {
		if r.Files, r.Dropped, err = collectFiles(ctx, v.sess, s.Files); err != nil {
			return r, err
		}
	}
	if s.Phase == "build" && r.Err != nil {
		if refused := refusals(v.px.Log()); refused != "" {
			r.Stderr = append(r.Stderr, []byte("\naoc: the dev VM's proxy refused: "+refused)...)
		}
	}
	if s.Phase != "build" {
		r.Bench = executor.WithBenchMode(DevBench)
		if v.sess.Counting != "guest" && r.MetricsNote == "" {
			r.MetricsNote = v.sess.CountNote
		}
	}
	return r, nil
}

// sync replaces /work with the repo's files (build output in the repo is
// rebuilt; the toolchain's cache lives on the cache disk).
func (v *devVM) sync(ctx context.Context, repo string) error {
	t, err := RepoTar(repo)
	if err != nil {
		return err
	}
	res, _, err := v.sess.Exec(ctx, agent.Exec{Command: "mkdir -p /work && find /work -mindepth 1 -delete", Dir: "/", TimeoutNS: int64(30 * time.Second)}, nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("clearing /work in the dev VM: %s", res.Stderr)
	}
	return v.sess.PutRaw(ctx, "/work", bytes.NewReader(t))
}

// putSamples copies $PUZZLE_SAMPLES and the inputs it names into the VM and
// points the variable at the copy.
func (v *devVM) putSamples(ctx context.Context, env []string) ([]string, error) {
	idx := -1
	for i, kv := range env {
		if strings.HasPrefix(kv, "PUZZLE_SAMPLES=") {
			idx = i
		}
	}
	if idx < 0 {
		return env, nil
	}
	b, err := os.ReadFile(strings.TrimPrefix(env[idx], "PUZZLE_SAMPLES="))
	if err != nil {
		return nil, err
	}
	var samples []map[string]any
	if err := json.Unmarshal(b, &samples); err != nil {
		return nil, err
	}
	dir := path.Join(path.Dir(GuestInput), "samples") // the root filesystem is read-only
	for i, s := range samples {
		p, _ := s["input"].(string)
		if p == "" {
			continue
		}
		name := fmt.Sprintf("%d.txt", i)
		t, err := fileTar(p, name)
		if err != nil {
			return nil, err
		}
		if err := v.sess.PutRaw(ctx, dir, bytes.NewReader(t)); err != nil {
			return nil, err
		}
		s["input"] = path.Join(dir, name)
	}
	out, _ := json.Marshal(samples)
	f, err := os.CreateTemp("", "aoc-samples-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	f.Write(out)
	f.Close()
	t, err := fileTar(f.Name(), "samples.json")
	if err != nil {
		return nil, err
	}
	if err := v.sess.PutRaw(ctx, dir, bytes.NewReader(t)); err != nil {
		return nil, err
	}
	env = append([]string{}, env...)
	env[idx] = "PUZZLE_SAMPLES=" + path.Join(dir, "samples.json")
	return env, nil
}
