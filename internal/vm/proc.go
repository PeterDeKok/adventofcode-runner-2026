package vm

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
)

// proc owns one QEMU process. Exactly one goroutine (reap) waits for it, so
// every way a VM stops (Close, the idle sweep, a dead VM replaced, a
// cancelled call, a failed boot, QEMU dying by itself) ends in the same
// single cmd.Wait, and everyone else waits on exited.
//
// kill signals the process group by number, which is only safe while that
// number is still ours: reap first waits without reaping (WNOWAIT), marks
// the process gone under mu, and only then reaps. A kill therefore either
// reaches the live process or its zombie, never a recycled pid.
type proc struct {
	cmd    *exec.Cmd
	mu     sync.Mutex
	gone   bool // exited: from here on the pid may stop being ours
	exited chan struct{}
}

// children is every QEMU process this process started and has not reaped.
// A process that execs itself (the daemon's in-place restart) must stop
// them first: the new image does not know them, so one that exits later
// stays a zombie, and one that lives on keeps a dev cache disk the new
// daemon would boot a second VM on.
type children struct {
	mu      sync.Mutex
	live    map[*proc]struct{}
	refused bool
	clock   clock.Clock // stopAll's grace period (nil: real time)
}

var procs children

// errStopping: StopAll is in progress (the process is about to exec).
var errStopping = errors.New("VMs are shutting down (the daemon is restarting)")

func (c *children) start(cmd *exec.Cmd) (*proc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refused {
		return nil, errStopping
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, exited: make(chan struct{})}
	if c.live == nil {
		c.live = map[*proc]struct{}{}
	}
	c.live[p] = struct{}{}
	go p.reap(c)
	return p, nil
}

// reap is the one Wait.
func (p *proc) reap(c *children) {
	waitExited(p.cmd.Process.Pid)
	p.mu.Lock()
	p.gone = true
	p.mu.Unlock()
	p.cmd.Wait()
	c.mu.Lock()
	delete(c.live, p)
	c.mu.Unlock()
	close(p.exited)
}

// kill kills the process group (QEMU and the proxy helpers it runs); a
// no-op once the process has exited.
func (p *proc) kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.gone {
		syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// stopAll refuses new VMs, gives graceful up to grace, then kills what is
// left and waits until each is reaped.
func (c *children) stopAll(graceful func(), grace time.Duration) (undo func()) {
	c.mu.Lock()
	c.refused = true
	c.mu.Unlock()
	if graceful != nil {
		done := make(chan struct{})
		go func() { graceful(); close(done) }()
		var clk clock.Clock = clock.Real{}
		if c.clock != nil {
			clk = c.clock
		}
		select {
		case <-done:
		case <-clk.After(grace):
		}
		defer func() { <-done }() // killed VMs make it return
	}
	c.mu.Lock()
	var live []*proc
	for p := range c.live {
		live = append(live, p)
	}
	c.mu.Unlock()
	for _, p := range live {
		p.kill()
	}
	for _, p := range live {
		<-p.exited
	}
	return func() {
		c.mu.Lock()
		c.refused = false
		c.mu.Unlock()
	}
}

// StopAll is for a process about to exec itself: no VM may outlive the
// image that started it (see children). New VMs are refused, graceful (the
// dev VMs' Close: a clean shutdown keeps their cache disks consistent) gets
// up to grace, and every VM still running is then killed and reaped. undo
// allows VMs again, for when the exec failed.
func StopAll(graceful func(), grace time.Duration) (undo func()) {
	return procs.stopAll(graceful, grace)
}
