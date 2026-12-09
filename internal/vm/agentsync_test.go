package vm

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// A stale guest agent in the assets (make install put a new one next to
// aoc) is refreshed with its boot disk; the same one is left alone; a
// build holding the lock means nothing changes now.
func TestSyncAgent(t *testing.T) {
	dir := t.TempDir()
	oldBin, newBin := []byte("\x7fELF an invented old agent"), []byte("\x7fELF an invented new agent")
	if err := InstallAgent(dir, oldBin); err != nil {
		t.Fatal(err)
	}
	disk := func() os.FileInfo {
		fi, err := os.Stat(AgentDiskPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	before := disk()

	// The same agent: untouched.
	if got, err := SyncAgent(dir, oldBin); err != nil || got != AgentCurrent {
		t.Fatalf("same agent: %v %v", got, err)
	}
	if !os.SameFile(before, disk()) {
		t.Fatal("the same agent rewrote the boot disk")
	}

	// A build holds the lock: nothing is swapped.
	lock, err := store.LockFile(filepath.Join(dir, ".build.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := SyncAgent(dir, newBin); err != nil || got != AgentBusy {
		t.Fatalf("locked: %v %v", got, err)
	}
	if b, _ := os.ReadFile(AgentPath(dir)); !bytes.Equal(b, oldBin) || !os.SameFile(before, disk()) {
		t.Fatal("swapped while a build held the lock")
	}
	lock.Unlock()

	// A running guest has the old disk open (QEMU does): the swap is a
	// rename, so what it reads does not change under it.
	open, err := os.Open(AgentDiskPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	oldDisk, _ := io.ReadAll(open)

	if got, err := SyncAgent(dir, newBin); err != nil || got != AgentRefreshed {
		t.Fatalf("stale: %v %v", got, err)
	}
	if b, _ := os.ReadFile(AgentPath(dir)); !bytes.Equal(b, newBin) {
		t.Fatal("the agent was not refreshed")
	}
	after := disk()
	if os.SameFile(before, after) {
		t.Fatal("the boot disk was not replaced")
	}
	newDisk, _ := os.ReadFile(AgentDiskPath(dir))
	if !bytes.Contains(newDisk, newBin) || bytes.Equal(newDisk, oldDisk) {
		t.Fatal("the new boot disk does not carry the new agent")
	}
	again := make([]byte, len(oldDisk))
	if _, err := open.ReadAt(again, 0); err != nil || !bytes.Equal(again, oldDisk) {
		t.Fatal("the running guest's disk changed under it")
	}

	// The warm dev VM booted from the old disk notices; one booted from
	// the new one does not.
	if !(&devVM{agentDisk: before}).agentChanged(dir) || (&devVM{agentDisk: after}).agentChanged(dir) {
		t.Fatal("agentChanged")
	}
	if got, err := SyncAgent(dir, newBin); err != nil || got != AgentCurrent {
		t.Fatalf("after refresh: %v %v", got, err)
	}
}

// The agent's boot disk missing (assets from before it) counts as stale.
func TestSyncAgentNoDisk(t *testing.T) {
	dir := t.TempDir()
	bin := []byte("\x7fELF an invented agent")
	os.MkdirAll(filepath.Join(dir, "agent"), 0o755)
	os.WriteFile(AgentPath(dir), bin, 0o755)
	if got, err := SyncAgent(dir, bin); err != nil || got != AgentRefreshed {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := os.Stat(AgentDiskPath(dir)); err != nil {
		t.Fatal(err)
	}
}

// A run that wanted a solve time and got none on an agent without the
// report capability (from before it) says that is why; an agent with it,
// a solve time that came back (the first report-capable agents predate
// the capability), or no harness say nothing.
func TestStdoutLimitOldAgent(t *testing.T) {
	over := agent.Result{ExitCode: -1, StdoutOverflow: true, Err: "stdout limit exceeded: printed more than 16 MiB; the phase was stopped"}
	r := toResult(over, 0, agent.Hello{Protocol: agent.Version})
	if !errors.Is(r.Err, executor.ErrStdoutLimit) || !strings.Contains(r.Err.Error(), "an older aoc, stops at 16 MiB per stream") {
		t.Fatalf("old agent: %v", r.Err)
	}
	r = toResult(over, 0, agent.Hello{Protocol: agent.Version, Caps: agent.Caps})
	if !errors.Is(r.Err, executor.ErrStdoutLimit) || strings.Contains(r.Err.Error(), "older") {
		t.Fatalf("current agent: %v", r.Err)
	}
}

func TestReportNoteAgentCaps(t *testing.T) {
	old := agent.Hello{Protocol: agent.Version}
	if note := reportNote(old, "tok", false); !strings.Contains(note, "an older aoc") || !strings.Contains(note, "does not report solve times") {
		t.Fatalf("old agent: %q", note)
	}
	for _, c := range []struct {
		h     agent.Hello
		token string
		got   bool
	}{{agent.Hello{Caps: agent.Caps, Build: "aoc v9"}, "tok", false}, {old, "tok", true}, {old, "", false}} {
		if note := reportNote(c.h, c.token, c.got); note != "" {
			t.Fatalf("%+v: %q", c, note)
		}
	}
}
