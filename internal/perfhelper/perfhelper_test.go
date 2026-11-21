//go:build linux

package perfhelper

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildHelper builds aoc-perf (without any capability: these tests check
// what it refuses before it would open anything).
func buildHelper(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "aoc-perf")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/aoc-perf").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func TestHelperOnlyServesItsCallersQEMU(t *testing.T) {
	bin := buildHelper(t)
	if out, err := exec.Command(bin, "-version").Output(); err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("-version: %q %v", out, err)
	}

	// A sibling that is not QEMU.
	sleep := exec.Command("sleep", "30")
	if err := sleep.Start(); err != nil {
		t.Fatal(err)
	}
	defer sleep.Process.Kill()
	if _, err := Request(bin, sleep.Process.Pid); err == nil || !strings.Contains(err.Error(), "is not QEMU") {
		t.Fatalf("non-QEMU sibling: %v", err)
	}
	// A process the caller did not start (the caller itself, init).
	for _, pid := range []int{os.Getpid(), 1} {
		if _, err := Request(bin, pid); err == nil || !(strings.Contains(err.Error(), "not started by the caller") || strings.Contains(err.Error(), "bad pid")) {
			t.Fatalf("pid %d: %v", pid, err)
		}
	}
	for _, arg := range []string{"0", "-5", "x"} {
		cmd := exec.Command(bin, arg)
		if err := cmd.Run(); err == nil {
			t.Fatalf("accepted %q", arg)
		}
	}
}

func TestCheckTarget(t *testing.T) {
	sleep := exec.Command("sleep", "30")
	sleep.Start()
	defer sleep.Process.Kill()
	pid := sleep.Process.Pid
	if err := CheckTarget(pid, os.Getuid(), os.Getpid()); err == nil || !strings.Contains(err.Error(), "is not QEMU") {
		t.Fatalf("sleep: %v", err)
	}
	if err := CheckTarget(pid, os.Getuid()+1, os.Getpid()); err == nil || !strings.Contains(err.Error(), "another user") {
		t.Fatalf("uid: %v", err)
	}
	if err := CheckTarget(pid, os.Getuid(), os.Getpid()+1); err == nil || !strings.Contains(err.Error(), "not started by the caller") {
		t.Fatalf("ppid: %v", err)
	}
}

func TestStatus(t *testing.T) {
	if st := Status(filepath.Join(t.TempDir(), "none")); st != "not installed" {
		t.Fatal(st)
	}
	bin := buildHelper(t)
	os.Chmod(bin, 0o755)
	if st := Status(bin); !strings.Contains(st, "no capability") {
		t.Fatalf("uncapable helper: %q", st)
	}
	os.Chmod(bin, 0o777)
	if st := Status(bin); !strings.Contains(st, "writable by others") {
		t.Fatalf("world-writable helper: %q", st)
	}
}
