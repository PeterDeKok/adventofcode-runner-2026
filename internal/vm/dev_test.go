package vm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
)

// The dev VM: booted once, reused; each build sees the repo as it is now
// (edits and deletions), runs see no network, and a dead VM is replaced.
func TestDevVM(t *testing.T) {
	dir := assetsDir(t)
	repo := t.TempDir()
	write := func(name, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755)
		os.WriteFile(filepath.Join(repo, name), []byte(s), 0o644)
	}
	write("go.mod", "module dev\n\ngo 1.21\n")
	write("d01/main.go", "package main\n\nimport (\"fmt\"; \"os\")\n\nfunc main() { b, _ := os.ReadFile(os.Args[2]); fmt.Println(\"v1\", len(b)) }\n")
	write("stale.txt", "old")
	in := filepath.Join(t.TempDir(), "input.txt")
	os.WriteFile(in, []byte("12345\n"), 0o644)

	d := &Dev{Assets: dir, CPUs: 2, MemoryMB: 2048, Caches: t.TempDir(), ProxyPipe: testProxyPipe()} // not the daemon's cache disk
	defer d.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	phase := func(p, cmd string, input string) executor.Result {
		t.Helper()
		r := d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: cmd, Phase: p, BuildKey: "go build", Input: input, Timeout: time.Minute})
		if r.Err != nil && !strings.Contains(cmd, "ls stale") {
			t.Fatalf("%s %q: %v\n%s", p, cmd, r.Err, r.Stderr)
		}
		return r
	}
	phase("build", "go build -o bin/d01 ./d01", "")
	r := phase("run", "bin/d01 1 "+GuestInput, in)
	if strings.TrimSpace(string(r.Stdout)) != "v1 6" || r.Bench != DevBench {
		t.Fatalf("run: %q %q", r.Stdout, r.Bench)
	}
	if got := d.Running(); len(got) != 1 {
		t.Fatalf("running: %v", got)
	}
	// Edit and delete: the next build sees both.
	write("d01/main.go", "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v2\") }\n")
	os.Remove(filepath.Join(repo, "stale.txt"))
	start := time.Now()
	phase("build", "go build -o bin/d01 ./d01", "")
	if r := phase("run", "bin/d01 1 x", in); strings.TrimSpace(string(r.Stdout)) != "v2" {
		t.Fatalf("after the edit: %q", r.Stdout)
	}
	t.Logf("warm rebuild + run: %s", time.Since(start))
	if r := phase("run", "ls stale.txt", ""); r.ExitCode == 0 {
		t.Fatal("a deleted file is still in /work")
	}
	// Another repo with the same executor takes turns in the same VM (one
	// dev cache disk per executor), with its own files.
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "go.mod"), []byte("module other\n\ngo 1.21\n"), 0o644)
	os.MkdirAll(filepath.Join(other, "d01"), 0o755)
	os.WriteFile(filepath.Join(other, "d01", "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"other\") }\n"), 0o644)
	ob := d.Run(ctx, executor.Spec{Executor: "go", Dir: other, Command: "go build -o bin/d01 ./d01", Phase: "build", BuildKey: "go build", Timeout: time.Minute})
	or := d.Run(ctx, executor.Spec{Executor: "go", Dir: other, Command: "bin/d01", Phase: "run", BuildKey: "go build", Timeout: time.Minute})
	if ob.Err != nil || strings.TrimSpace(string(or.Stdout)) != "other" || len(d.Running()) != 1 {
		t.Fatalf("second repo: build %v, run %q %v, running %v", ob.Err, or.Stdout, or.Err, d.Running())
	}
	if r := d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: "ls stale.txt d01/main.go", Phase: "run", Timeout: time.Minute}); !strings.Contains(string(r.Stdout), "d01/main.go") {
		t.Fatalf("back to the first repo: %q %q", r.Stdout, r.Stderr)
	}

	// Output streams from the guest as it is written, with the time since
	// the start (order is kept within a stream; stdout and stderr are
	// separate pipes).
	streams := map[executor.Stream]string{}
	var first, last time.Duration
	r = d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: "echo a >&2; sleep 0.3; echo b; echo c >&2", Phase: "run", BuildKey: "go build", Timeout: time.Minute,
		Output: func(s executor.Stream, at time.Duration, p []byte) {
			if streams[executor.Stderr]+streams[executor.Stdout] == "" {
				first = at
			}
			streams[s] += string(p)
			last = max(last, at)
		}})
	if r.Err != nil || streams[executor.Stderr] != "a\nc\n" || streams[executor.Stdout] != "b\n" || first > 100*time.Millisecond || last < 300*time.Millisecond {
		t.Fatalf("streamed %q, first %v, last %v (%v)", streams, first, last, r.Err)
	}
	// The run mode reaches the guest as AOC_MODE, in builds and runs
	// alike (speed when none is given).
	for _, m := range []struct{ phase, mode, want string }{{"build", "debug", "debug"}, {"run", "draw", "draw"}, {"run", "", "speed"}} {
		r := d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: `echo "$AOC_MODE"`, Phase: m.phase, Mode: m.mode, Timeout: time.Minute})
		if r.Err != nil || strings.TrimSpace(string(r.Stdout)) != m.want {
			t.Fatalf("AOC_MODE in a %s (%q): %q %v", m.phase, m.mode, r.Stdout, r.Err)
		}
	}
	// The input kind reaches every run as AOC_INPUT_KIND and a sample's
	// params as AOC_PARAM_<NAME>; a real input never gets params, a build
	// gets neither, and the contract's Env cannot set them.
	show := `env | grep -E '^AOC_(INPUT_KIND|PARAM_)' | sort | tr '\n' ' '`
	params := map[string]string{"steps": "6", "size": "11,7"}
	for _, m := range []struct {
		phase, kind string
		want        string
	}{
		{"run", "sample", "AOC_INPUT_KIND=sample AOC_PARAM_SIZE=11,7 AOC_PARAM_STEPS=6"},
		{"run", "input", "AOC_INPUT_KIND=input"},
		{"run", "", "AOC_INPUT_KIND=input"},
		{"build", "sample", ""},
	} {
		r := d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: show, Phase: m.phase, InputKind: m.kind, Params: params, Timeout: time.Minute})
		if r.Err != nil || strings.TrimSpace(string(r.Stdout)) != m.want {
			t.Fatalf("input env in a %s on %q: %q %v", m.phase, m.kind, r.Stdout, r.Err)
		}
	}
	for _, kv := range []string{"AOC_INPUT_KIND=sample", "AOC_PARAM_STEPS=1", "AOC_MODE=draw"} {
		if r := d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: "true", Phase: "run", Env: []string{kv}, Timeout: time.Minute}); r.Err == nil {
			t.Fatalf("Env set %s in the dev VM", kv)
		}
	}
	// No network while code runs: the proxy refuses.
	r = phase("run", "wget -q -T 5 -O- https://proxy.golang.org/ 2>&1 || curl -s -m 5 https://proxy.golang.org/ 2>&1 || echo nonet", "")
	if strings.Contains(string(r.Stdout), "<html") {
		t.Fatalf("network during a run: %s", r.Stdout)
	}
	// aoc test: the samples file and the inputs it names are copied in (the
	// root filesystem is read-only) and the variable points at the copy.
	sample := filepath.Join(t.TempDir(), "s1.txt")
	os.WriteFile(sample, []byte("sample-input\n"), 0o644)
	list := filepath.Join(t.TempDir(), "samples.json")
	os.WriteFile(list, []byte(`[{"part":1,"input":"`+sample+`","answer":"7"}]`), 0o644)
	r = d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Phase: "test", Timeout: time.Minute,
		Env:     []string{"PUZZLE_SAMPLES=" + list},
		Command: `cat "$PUZZLE_SAMPLES"; echo; cat /input/samples/0.txt`})
	if r.Err != nil || !strings.Contains(string(r.Stdout), `"input":"/input/samples/0.txt"`) || !strings.Contains(string(r.Stdout), "sample-input") {
		t.Fatalf("test phase: %v\n%s\n%s", r.Err, r.Stdout, r.Stderr)
	}
	if len(d.Running()) != 1 {
		t.Fatal("a second VM was booted")
	}

	// A run waiting for the VM while the run holding it is cancelled (r
	// cancelling a watch run): the cancel kills that VM, and the waiting run
	// boots a fresh one instead of failing with "VM stopped".
	{
		waits := make(chan struct{}, 8)
		d.waits = func() { waits <- struct{}{} }
		cctx, ccancel := context.WithCancel(ctx)
		started := make(chan struct{})
		var once sync.Once
		firstDone := make(chan executor.Result, 1)
		go func() {
			firstDone <- d.Run(cctx, executor.Spec{Executor: "go", Dir: repo, Command: "echo go; sleep 60", Phase: "run", Timeout: 2 * time.Minute,
				Output: func(executor.Stream, time.Duration, []byte) { once.Do(func() { close(started) }) }})
		}()
		<-started
		<-waits // the first run's
		killed := d.vms[devKey("go")].sess.p
		second := make(chan executor.Result, 1)
		go func() {
			second <- d.Run(ctx, executor.Spec{Executor: "go", Dir: repo, Command: "echo fresh", Phase: "run", Timeout: time.Minute})
		}()
		select {
		case <-waits: // the second run has the VM and waits for it
		case <-time.After(10 * time.Second):
			t.Fatal("the second run never got to the VM")
		}
		ccancel()
		<-firstDone
		r := <-second
		d.waits = nil
		if r.Err != nil || strings.TrimSpace(string(r.Stdout)) != "fresh" {
			t.Fatalf("waiting run after a cancel: %v %q %q", r.Err, r.Stdout, r.Stderr)
		}
		reaped(t, killed)
	}

	// QEMU dying by itself: the next run boots a new VM, and the dead one
	// is reaped, not left defunct; so is the new one after Close.
	dead := d.vms[devKey("go")].sess.p
	syscall.Kill(dead.cmd.Process.Pid, syscall.SIGKILL)
	reaped(t, dead)
	if r := phase("run", "true", ""); r.ExitCode != 0 {
		t.Fatalf("after QEMU died: %+v", r)
	}
	again := d.vms[devKey("go")].sess.p
	if again == dead {
		t.Fatal("the dead VM was not replaced")
	}
	d.Close()
	reaped(t, again)
}
