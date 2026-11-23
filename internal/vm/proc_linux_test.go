package vm

import (
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
)

// startFake starts a stand-in for QEMU (sleep, or a shell that exits by
// itself) the way Start starts QEMU: own process group, through c.
func startFake(t *testing.T, c *children, args ...string) *proc {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = procAttr()
	p, err := c.start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// reaped fails the test if pid is still a child of this process (a zombie
// included): waitid without reaping answers ECHILD only for a pid that is
// no child of ours any more.
func reaped(t *testing.T, p *proc) {
	t.Helper()
	select {
	case <-p.exited:
	case <-time.After(30 * time.Second): // a safety net, not a wait the test relies on
		t.Fatal("never reaped")
	}
	var info unix.Siginfo
	err := unix.Waitid(unix.P_PID, p.cmd.Process.Pid, &info, unix.WEXITED|unix.WNOHANG|unix.WNOWAIT, nil)
	if !errors.Is(err, unix.ECHILD) {
		t.Fatalf("pid %d is still our child (defunct): waitid %v", p.cmd.Process.Pid, err)
	}
}

// Every way a VM stops leaves no defunct child: killed (Close's last
// resort, a cancelled call, a failed boot), and exiting by itself.
func TestProcReapedOnce(t *testing.T) {
	var c children
	killed := startFake(t, &c, "sleep", "60")
	killed.kill()
	reaped(t, killed)
	killed.kill() // after the reap: a no-op, not a signal to a recycled pid

	died := startFake(t, &c, "sh", "-c", "exit 3")
	reaped(t, died)
	if len(c.live) != 0 {
		t.Fatalf("still registered: %d", len(c.live))
	}
}

// Kills from several owners at once (a cancelled call, Close, the idle
// sweep) race the one reaper without a second Wait (go test -race).
func TestProcKillRacesReap(t *testing.T) {
	var c children
	for range 20 {
		p := startFake(t, &c, "sleep", "60")
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { p.kill(); <-p.exited; p.kill() })
		}
		wg.Wait()
		reaped(t, p)
	}
}

// The in-place restart: new VMs are refused, the graceful close gets its
// grace period, and what is left (a VM busy past it) is killed and reaped
// before stopAll returns. undo allows VMs again.
func TestStopAll(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC))
	c := children{clock: clk}
	busy := startFake(t, &c, "sleep", "60") // a run in progress keeps its VM
	idle := startFake(t, &c, "sleep", "60")
	graceful := func() {
		idle.kill() // the idle VM shuts down cleanly
		<-idle.exited
		<-busy.exited // the busy one holds Close until it is killed
	}
	stopped := make(chan func())
	go func() { stopped <- c.stopAll(graceful, 10*time.Second) }()
	if !clk.BlockUntil(1, 10*time.Second) {
		t.Fatal("stopAll is not waiting for the grace period")
	}
	if _, err := c.start(exec.Command("sleep", "60")); !errors.Is(err, errStopping) {
		t.Fatalf("a VM started while stopping: %v", err)
	}
	clk.Advance(10 * time.Second)
	undo := <-stopped
	reaped(t, idle)
	reaped(t, busy)
	undo()
	p := startFake(t, &c, "sleep", "60")
	p.kill()
	reaped(t, p)
}
