package agent

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Options configure Serve.
type Options struct {
	// BaseEnv is the image's environment (its recipe's env, /aoc/env.json).
	BaseEnv []string
	// Cgroup is the cgroup2 directory phases run under ("" disables cgroups
	// and perf counters, as in tests on the host).
	Cgroup string
	// Reap waits for orphans after each phase (the agent is PID 1).
	Reap bool
	// Kernel, for the hello.
	Kernel string
	// For Exec.Fresh: FreshDir holds the fresh copy of the workspace;
	// Scratch are emptied; InputDir is emptied except input.txt.
	FreshDir string
	Scratch  []string
	InputDir string
	// Seal is remounted read-only before the first fresh run, so no run can
	// change the workspace later runs copy ("" in tests on the host).
	Seal string

	sealed *bool
	conn   *Conn // for output frames of streaming execs

	perf    bool // instruction counting works (probed at start)
	perfErr string
}

var phaseSeq atomic.Int64

// Serve answers host requests until shutdown or a broken connection.
func Serve(c *Conn, o Options) error {
	h := Hello{Protocol: Version, Kernel: o.Kernel, CPUs: runtime.NumCPU(), MemoryKB: memTotalKB(), Caps: Caps, Build: version.Runner()}
	if o.Cgroup != "" {
		h.Perf, h.PerfErr = perfProbe(o.Cgroup)
	} else {
		h.PerfErr = "no cgroup"
	}
	o.perf, o.perfErr = h.Perf, h.PerfErr
	o.sealed = new(bool)
	o.conn = c
	if err := c.Send(Msg{Kind: "hello", Hello: &h}); err != nil {
		return err
	}
	for {
		m, err := c.Recv()
		if err != nil {
			return err
		}
		switch m.Kind {
		case "put":
			err := c.RecvTree(m.Dir)
			if err != nil {
				err = c.Send(Msg{Kind: "error", Error: err.Error()})
			} else {
				err = c.Send(Msg{Kind: "ok"})
			}
			if err != nil {
				return err
			}
		case "get":
			if err := c.SendTree(func(tw *tar.Writer) error {
				if _, err := os.Lstat(m.Dir); errors.Is(err, fs.ErrNotExist) {
					return nil // e.g. a run removed its AOC_OUT: an empty tree, not a broken connection
				}
				return AddTree(tw, m.Dir, nil)
			}); err != nil {
				return err
			}
		case "exec":
			r := run(o, m.Exec)
			if err := c.Send(Msg{Kind: "result", Result: &r}); err != nil {
				return err
			}
		case "shutdown":
			syscall.Sync()
			return c.Send(Msg{Kind: "ok"})
		default:
			if err := c.Send(Msg{Kind: "error", Error: "unknown request " + strconv.Quote(m.Kind)}); err != nil {
				return err
			}
		}
	}
}

func run(o Options, x *Exec) Result {
	var r Result
	if x == nil {
		r.Err, r.ExitCode = "empty exec", -1
		return r
	}
	ctx := context.Background()
	if x.TimeoutNS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(x.TimeoutNS))
		defer cancel()
	}
	stdoutMax := x.StdoutMax
	if stdoutMax <= 0 {
		stdoutMax = StreamMax
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	errOverflow := errors.New("stdout limit exceeded")
	// Only stdout's end is kept (the answer is its last line, and a Result
	// carries ResultStdoutMax of it); the limit counts all of it, so
	// memory stays bounded whatever the limit.
	stdout := &tailBuffer{keep: ResultStdoutMax, limit: int64(stdoutMax), onOverflow: func() { stop(errOverflow) }}
	stderr := &tailBuffer{keep: 64 << 10}

	dir := x.Dir
	if x.Fresh {
		fresh, err := freshen(o, x.Dir)
		if err != nil {
			r.Err, r.ExitCode = "fresh workspace: "+err.Error(), -1
			return r
		}
		defer os.RemoveAll(fresh)
		dir = fresh
	}
	cmd := exec.Command("/bin/sh", "-c", x.Command)
	cmd.Dir = dir
	cmd.Env = append(append([]string{}, o.BaseEnv...), x.Env...)
	if x.OutDir != "" {
		if err := os.RemoveAll(x.OutDir); err != nil {
			r.Err, r.ExitCode = "AOC_OUT: "+err.Error(), -1
			return r
		}
		if err := os.MkdirAll(x.OutDir, 0o777); err != nil {
			r.Err, r.ExitCode = "AOC_OUT: "+err.Error(), -1
			return r
		}
		cmd.Env = append(cmd.Env, "AOC_OUT="+x.OutDir)
	}
	var rep *os.File
	if x.Report != "" {
		f, err := report.Open()
		if err != nil {
			r.Err, r.ExitCode = "report file: "+err.Error(), -1
			return r
		}
		defer f.Close()
		rep = f
		cmd.ExtraFiles = []*os.File{f}
		cmd.Env = append(cmd.Env, report.EnvVar(x.Report))
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	var outStart time.Time
	var cut atomic.Bool
	if x.Stream && o.conn != nil {
		cmd.Stdout = io.MultiWriter(stdout, &streamWriter{c: o.conn, stream: 1, start: &outStart, cut: &cut})
		cmd.Stderr = io.MultiWriter(stderr, &streamWriter{c: o.conn, stream: 2, start: &outStart, cut: &cut})
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var cg string
	var perf []int
	if o.Cgroup != "" {
		cg = filepath.Join(o.Cgroup, fmt.Sprintf("phase-%d", phaseSeq.Add(1)))
		if err := os.Mkdir(cg, 0o755); err != nil {
			r.MetricsErr = "cgroup: " + err.Error()
			cg = ""
		} else {
			defer os.Remove(cg)
			if fd, err := unix.Open(cg, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0); err == nil {
				defer unix.Close(fd)
				// Start inside the cgroup: nothing the phase does escapes it.
				cmd.SysProcAttr.UseCgroupFD, cmd.SysProcAttr.CgroupFD = true, fd
				if o.perf {
					var perr error
					perf, perr = perfOpen(fd)
					if perr != nil {
						r.MetricsErr = "instructions: " + perr.Error()
					}
				} else {
					r.MetricsErr = "instructions: " + o.perfErr
				}
				defer func() {
					for _, p := range perf {
						unix.Close(p)
					}
				}()
			}
		}
	}

	start := time.Now()
	outStart = start
	if err := cmd.Start(); err != nil {
		r.Err, r.ExitCode = err.Error(), -1
		return r
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var werr error
	select {
	case werr = <-done:
	case <-ctx.Done():
		kill(cg, cmd.Process.Pid)
		werr = <-done
	}
	wall := int64(time.Since(start))
	r.WallNS = &wall
	kill(cg, cmd.Process.Pid) // anything left behind (daemons, background jobs)
	if o.Reap {
		reap()
	}

	// The result is one frame (maxFrame): it carries stdout's tail only
	// (the buffer keeps no more). The answer is its last line; the full
	// output streamed already when asked.
	r.Stdout, r.Stderr = stdout.Bytes(), stderr.Bytes()
	r.OutputCut = cut.Load()
	if rep != nil {
		r.Report = report.Read(rep)
	}
	if st := cmd.ProcessState; st != nil {
		r.ExitCode = st.ExitCode()
		u, s := int64(st.UserTime()), int64(st.SystemTime())
		r.UserNS, r.SysNS = &u, &s
	}
	switch {
	case stdout.overflowed:
		r.StdoutOverflow = true
		r.Err = fmt.Sprintf("stdout limit exceeded: printed more than %d MiB; the phase was stopped", stdoutMax>>20)
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(context.Cause(ctx), context.DeadlineExceeded):
		r.TimedOut = true
		r.Err = fmt.Sprintf("timed out after %s", time.Duration(x.TimeoutNS))
	case werr != nil:
		r.Err = werr.Error()
	}
	if cg != "" {
		if b, err := os.ReadFile(filepath.Join(cg, "memory.peak")); err == nil {
			if v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
				r.PeakMemory = &v
			}
		}
	}
	if len(perf) > 0 {
		var total int64
		ok := true
		for _, p := range perf {
			var buf [8]byte
			if n, err := unix.Read(p, buf[:]); err != nil || n != 8 {
				ok = false
				break
			}
			total += int64(*(*uint64)(unsafe.Pointer(&buf[0])))
		}
		switch {
		case ok && total > 0:
			r.Instructions = &total
		case ok:
			r.MetricsErr = "instructions: the counter read 0; not recorded"
		default:
			r.MetricsErr = "instructions: reading the counters failed"
		}
	}
	return r
}

// freshen prepares a fresh run: scratch directories emptied, the input
// directory emptied but for input.txt, and a fresh copy of dir.
func freshen(o Options, dir string) (string, error) {
	if o.Seal != "" && o.sealed != nil && !*o.sealed {
		if err := unix.Mount("", o.Seal, "", unix.MS_REMOUNT|unix.MS_RDONLY|unix.MS_NODEV, ""); err != nil {
			return "", fmt.Errorf("sealing %s: %w", o.Seal, err)
		}
		*o.sealed = true
	}
	for _, d := range o.Scratch {
		if err := emptyDir(d, ""); err != nil {
			return "", err
		}
	}
	if o.InputDir != "" {
		if err := emptyDir(o.InputDir, "input.txt"); err != nil {
			return "", err
		}
	}
	if o.FreshDir == "" {
		return "", errors.New("no fresh directory configured")
	}
	if err := os.RemoveAll(o.FreshDir); err != nil {
		return "", err
	}
	if err := copyTree(dir, o.FreshDir); err != nil {
		return "", err
	}
	return o.FreshDir, nil
}

// emptyDir removes everything in dir except keep.
func emptyDir(dir, keep string) error {
	es, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range es {
		if e.Name() == keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// copyTree copies a directory tree (regular files, directories, symlinks),
// keeping permission bits.
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		switch {
		case fi.IsDir():
			return os.MkdirAll(t, fi.Mode().Perm()|0o700)
		case fi.Mode()&os.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, t)
		case fi.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(t, b, fi.Mode().Perm())
		}
		return nil // devices, sockets: not copied
	})
}

// kill ends every process of the phase: the whole cgroup when there is one,
// else the process group.
func kill(cg string, pid int) {
	if cg != "" {
		if os.WriteFile(filepath.Join(cg, "cgroup.kill"), []byte("1"), 0) == nil {
			for range 100 { // wait until it is empty, so it can be removed
				b, _ := os.ReadFile(filepath.Join(cg, "cgroup.procs"))
				if len(strings.TrimSpace(string(b))) == 0 {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			return
		}
	}
	syscall.Kill(-pid, syscall.SIGKILL)
}

// reap collects exited orphans (PID 1 inherits them).
func reap() {
	for {
		var ws unix.WaitStatus
		pid, err := unix.Wait4(-1, &ws, unix.WNOHANG, nil)
		if pid <= 0 || err != nil {
			return
		}
	}
}

// perfOpen opens user-space instruction counters for the cgroup: one per
// CPU (cgroup events are per CPU). On hybrid CPUs (Intel P/E cores) each core
// type has its own PMU, and the generic event must name it in the upper
// config bits, or it counts nothing; there each CPU gets its PMU's event.
func perfOpen(cgfd int) ([]int, error) {
	type pmu struct {
		ext  uint64 // PMU type << 32, 0 for the plain event
		cpus []int
	}
	var pmus []pmu
	if hybrid, _ := filepath.Glob("/sys/bus/event_source/devices/cpu_*"); len(hybrid) > 0 {
		for _, d := range hybrid {
			tb, err1 := os.ReadFile(filepath.Join(d, "type"))
			cb, err2 := os.ReadFile(filepath.Join(d, "cpus"))
			t, err3 := strconv.ParseUint(strings.TrimSpace(string(tb)), 10, 32)
			if err1 != nil || err2 != nil || err3 != nil {
				continue
			}
			pmus = append(pmus, pmu{ext: t << 32, cpus: cpuList(string(cb))})
		}
	}
	if len(pmus) == 0 {
		all := make([]int, runtime.NumCPU())
		for i := range all {
			all[i] = i
		}
		pmus = []pmu{{cpus: all}}
	}
	var fds []int
	for _, p := range pmus {
		for _, cpu := range p.cpus {
			attr := unix.PerfEventAttr{
				Type:   unix.PERF_TYPE_HARDWARE,
				Config: p.ext | unix.PERF_COUNT_HW_INSTRUCTIONS,
				Size:   uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
				Bits:   unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv,
			}
			fd, err := unix.PerfEventOpen(&attr, cgfd, cpu, -1, unix.PERF_FLAG_PID_CGROUP|unix.PERF_FLAG_FD_CLOEXEC)
			if err != nil {
				for _, f := range fds {
					unix.Close(f)
				}
				return nil, fmt.Errorf("cpu %d: %w", cpu, err)
			}
			fds = append(fds, fd)
		}
	}
	return fds, nil
}

// cpuList parses "0-3,8,10-11".
func cpuList(s string) []int {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		for i := a; i <= b; i++ {
			out = append(out, i)
		}
	}
	return out
}

// perfProbe reports whether instruction counting works here: the cgroup
// counters open, and a counter on this process sees a short loop. Some hosts
// expose a virtual PMU whose counters never move (hybrid Intel CPUs under
// KVM before Linux 6.2), others none at all (hybrid under 6.2+); either way
// instructions are reported missing, never as 0.
func perfProbe(root string) (bool, string) {
	dir := filepath.Join(root, "probe")
	if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
		return false, err.Error()
	}
	defer os.Remove(dir)
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false, err.Error()
	}
	defer unix.Close(fd)
	fds, err := perfOpen(fd)
	if err != nil {
		return false, perfMissing(err)
	}
	for _, f := range fds {
		unix.Close(f)
	}
	attr := unix.PerfEventAttr{
		Type: unix.PERF_TYPE_HARDWARE, Config: unix.PERF_COUNT_HW_INSTRUCTIONS,
		Size: uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
		Bits: unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv | unix.PerfBitDisabled,
	}
	self, err := unix.PerfEventOpen(&attr, 0, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
	if err != nil {
		return false, perfMissing(err)
	}
	defer unix.Close(self)
	unix.IoctlSetInt(self, unix.PERF_EVENT_IOC_ENABLE, 0)
	x := 0
	for i := range 1_000_000 {
		x += i
	}
	unix.IoctlSetInt(self, unix.PERF_EVENT_IOC_DISABLE, 0)
	var buf [8]byte
	if n, err := unix.Read(self, buf[:]); err != nil || n != 8 || *(*uint64)(unsafe.Pointer(&buf[0])) == 0 || x == 0 {
		return false, "performance counters read zero: the host's virtual PMU does not count (older KVM on a hybrid Intel CPU)"
	}
	return true, ""
}

// perfMissing explains a failure to open hardware counters. No such event
// means the VM has no PMU at all: KVM (Linux 6.2+) gives none to guests on
// hybrid Intel CPUs, and QEMU's pmu=off does the same.
func perfMissing(err error) string {
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.ENODEV) {
		return "no performance counters in the VM: the host gives it no virtual PMU (KVM offers none on hybrid Intel CPUs)"
	}
	return "performance counters: " + err.Error()
}

func memTotalKB() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemTotal:" {
			v, _ := strconv.ParseInt(f[1], 10, 64)
			return v
		}
	}
	return 0
}

// tailBuffer keeps the last keep bytes written and counts all of them;
// the first write that takes the count past limit (0: none) calls
// onOverflow.
type tailBuffer struct {
	buf        []byte
	keep       int
	limit      int64
	n          int64
	overflowed bool
	onOverflow func()
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.n += int64(len(p))
	if t.limit > 0 && t.n > t.limit && !t.overflowed {
		t.overflowed = true
		if t.onOverflow != nil {
			t.onOverflow()
		}
	}
	if len(p) >= t.keep {
		t.buf = append(t.buf[:0], p[len(p)-t.keep:]...)
		return len(p), nil
	}
	t.buf = append(t.buf, p...)
	// Trim lazily, at twice what is kept: amortised O(1) per byte.
	if len(t.buf) > 2*t.keep {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-t.keep:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) Bytes() []byte {
	if len(t.buf) > t.keep {
		return t.buf[len(t.buf)-t.keep:]
	}
	return t.buf
}

// streamWriter sends a streaming exec's output to the host as it is
// written, up to StreamMax per stream.
type streamWriter struct {
	c      *Conn
	stream byte
	start  *time.Time
	sent   int
	cut    *atomic.Bool
}

func (w *streamWriter) Write(p []byte) (int, error) {
	q := p
	if room := StreamMax - w.sent; len(q) > room {
		q = q[:max(room, 0)]
		w.cut.Store(true)
	}
	for len(q) > 0 {
		n := min(len(q), maxFrame-9)
		if err := w.c.SendOutput(w.stream, time.Since(*w.start), q[:n]); err != nil {
			return len(p), nil // the host went away; the phase still finishes
		}
		w.sent += n
		q = q[n:]
	}
	return len(p), nil
}
