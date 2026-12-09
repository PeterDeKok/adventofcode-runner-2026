//go:build linux

package agent

import (
	"archive/tar"
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serveRig runs Serve (without cgroups: not PID 1 here) on one end of a
// pipe and returns the host end, past the hello.
func serveRig(t *testing.T) (*Conn, Hello) {
	return serveRigWith(t, Options{})
}

func serveRigWith(t *testing.T, o Options) (*Conn, Hello) {
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	o.BaseEnv = []string{"PATH=/usr/bin:/bin", "FROM_IMAGE=1"}
	go Serve(NewConn(b), o)
	c := NewConn(a)
	m, err := c.Recv()
	if err != nil || m.Kind != "hello" || m.Hello.Protocol != Version {
		t.Fatalf("hello: %+v %v", m, err)
	}
	return c, *m.Hello
}

func put(t *testing.T, c *Conn, dir string, files map[string]string) {
	t.Helper()
	if err := c.Send(Msg{Kind: "put", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	err := c.SendTree(func(tw *tar.Writer) error {
		for name, content := range files {
			tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
			tw.Write([]byte(content))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if m, err := c.Recv(); err != nil || m.Kind != "ok" {
		t.Fatalf("put: %+v %v", m, err)
	}
}

func execute(t *testing.T, c *Conn, x Exec) Result {
	t.Helper()
	if err := c.Send(Msg{Kind: "exec", Exec: &x}); err != nil {
		t.Fatal(err)
	}
	m, err := c.Recv()
	if err != nil || m.Kind != "result" {
		t.Fatalf("exec: %+v %v", m, err)
	}
	return *m.Result
}

func TestPutExecGet(t *testing.T) {
	c, h := serveRig(t)
	if h.Perf || h.CPUs < 1 || !h.Has(CapReport) || !strings.HasPrefix(h.Build, "aoc ") {
		t.Fatalf("hello: %+v", h)
	}
	work := t.TempDir()
	put(t, c, work, map[string]string{"solve.sh": "#!/bin/sh\necho \"$FROM_IMAGE $EXTRA\"\nwc -l < \"$1\"\n", "sub/x.txt": "x"})
	in := t.TempDir()
	put(t, c, in, map[string]string{"input.txt": "1\n2\n3\n"})
	r := execute(t, c, Exec{Command: "./solve.sh " + in + "/input.txt > /dev/stderr; ./solve.sh " + in + "/input.txt", Dir: work, Env: []string{"EXTRA=2"}})
	if r.Err != "" || r.ExitCode != 0 || strings.TrimSpace(string(r.Stdout)) != "1 2\n3" || r.UserNS == nil {
		t.Fatalf("%+v (stdout %q)", r, r.Stdout)
	}
	// Build artifacts come back as a tar of the workspace.
	execute(t, c, Exec{Command: "echo built > out.bin", Dir: work})
	c.Send(Msg{Kind: "get", Dir: work})
	var buf bytes.Buffer
	if err := c.RecvTreeRaw(&buf); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := Extract(tar.NewReader(&buf), dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "out.bin")); string(b) != "built\n" {
		t.Fatalf("artifact: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "sub", "x.txt")); string(b) != "x" {
		t.Fatal("nested file lost")
	}
	c.Send(Msg{Kind: "shutdown"})
	if m, err := c.Recv(); err != nil || m.Kind != "ok" {
		t.Fatalf("shutdown: %+v %v", m, err)
	}
}

func TestExecLimits(t *testing.T) {
	c, _ := serveRig(t)
	start := time.Now()
	r := execute(t, c, Exec{Command: "sleep 30", Dir: t.TempDir(), TimeoutNS: int64(200 * time.Millisecond)})
	if !r.TimedOut || time.Since(start) > 10*time.Second {
		t.Fatalf("timeout: %+v", r)
	}
	r = execute(t, c, Exec{Command: "yes aaaa", Dir: t.TempDir(), StdoutMax: 1 << 20})
	if !r.StdoutOverflow || len(r.Stdout) > 1<<20 || !strings.Contains(r.Err, "stdout limit") {
		t.Fatalf("overflow: %v %d %q", r.StdoutOverflow, len(r.Stdout), r.Err)
	}
	r = execute(t, c, Exec{Command: "echo oops >&2; exit 3", Dir: t.TempDir()})
	if r.ExitCode != 3 || !strings.Contains(string(r.Stderr), "oops") || r.Err == "" {
		t.Fatalf("failure: %+v", r)
	}
}

func TestExtractStaysInside(t *testing.T) {
	for _, h := range []tar.Header{
		{Name: "../../escape", Typeflag: tar.TypeReg},
		{Name: "/abs/escape", Typeflag: tar.TypeReg},
	} {
		dir := t.TempDir()
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		h.Mode, h.Size = 0o644, 1
		tw.WriteHeader(&h)
		tw.Write([]byte("x"))
		tw.Close()
		if err := Extract(tar.NewReader(&buf), filepath.Join(dir, "in")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "escape")); err == nil {
			t.Fatalf("%s escaped", h.Name)
		}
	}
	for _, target := range []string{"/etc/passwd", "../../x", "a/../../.."} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		tw.WriteHeader(&tar.Header{Name: "link", Linkname: target, Typeflag: tar.TypeSymlink})
		tw.Close()
		if err := Extract(tar.NewReader(&buf), t.TempDir()); err == nil {
			t.Errorf("symlink to %s accepted", target)
		}
	}
}

// Fresh runs see nothing an earlier run wrote: not in the workspace, the
// scratch directories, nor next to the input. Wall time is measured in the
// guest.
func TestFreshRunsStartClean(t *testing.T) {
	root := t.TempDir()
	work, scratch, in := filepath.Join(root, "work"), filepath.Join(root, "tmp"), filepath.Join(root, "input")
	for _, d := range []string{work, scratch, in} {
		os.MkdirAll(d, 0o755)
	}
	c, _ := serveRigWith(t, Options{FreshDir: filepath.Join(root, "fresh"), Scratch: []string{scratch}, InputDir: in})
	put(t, c, work, map[string]string{"solve.sh": "#!/bin/sh\nls -A . " + scratch + " " + in + " | tr '\\n' ' '\necho > memo; echo > " + scratch + "/memo; echo > " + in + "/memo\n"})
	put(t, c, in, map[string]string{"input.txt": "1\n"})
	var outs []string
	for range 2 {
		r := execute(t, c, Exec{Command: "./solve.sh", Dir: work, Fresh: true})
		if r.Err != "" || r.WallNS == nil || *r.WallNS <= 0 {
			t.Fatalf("%+v", r)
		}
		outs = append(outs, string(r.Stdout))
	}
	if outs[0] != outs[1] || strings.Contains(outs[1], "memo") {
		t.Fatalf("second run saw the first one's files:\n%q\n%q", outs[0], outs[1])
	}
	if _, err := os.Stat(filepath.Join(work, "memo")); !os.IsNotExist(err) {
		t.Fatal("a fresh run wrote into the workspace")
	}
	if b, _ := os.ReadFile(filepath.Join(in, "input.txt")); string(b) != "1\n" {
		t.Fatal("the input was removed")
	}
}

// A streaming exec sends its output as it is written, before the result,
// with timestamps; a plain exec sends none.
func TestStreamingExec(t *testing.T) {
	c, _ := serveRig(t)
	if err := c.Send(Msg{Kind: "exec", Exec: &Exec{Command: "echo one >&2; sleep 0.2; printf 'two'; echo three >&2", Dir: t.TempDir(), Stream: true}}); err != nil {
		t.Fatal(err)
	}
	type chunk struct {
		s  byte
		at time.Duration
		p  string
	}
	var got []chunk
	m, err := c.RecvResult(func(s byte, at time.Duration, p []byte) { got = append(got, chunk{s, at, string(p)}) })
	if err != nil || m.Kind != "result" || m.Result.ExitCode != 0 {
		t.Fatalf("exec: %+v %v", m, err)
	}
	var errs, outs string
	for _, g := range got {
		if g.s == 2 {
			errs += g.p
		} else {
			outs += g.p
		}
	}
	if errs != "one\nthree\n" || outs != "two" || got[0].p != "one\n" || got[len(got)-1].at < 200*time.Millisecond {
		t.Fatalf("chunks: %+v", got)
	}
	if string(m.Result.Stdout) != "two" || string(m.Result.Stderr) != "one\nthree\n" {
		t.Fatalf("result keeps the output too: %+v", m.Result)
	}
	// Without Stream: no output frames (Recv would fail on one).
	if r := execute(t, c, Exec{Command: "echo quiet >&2", Dir: t.TempDir()}); string(r.Stderr) != "quiet\n" {
		t.Fatalf("plain: %+v", r)
	}
}

// Past the old 16 MiB, a streaming exec still sends everything and stdout
// is not over its (default) limit; the result carries only stdout's end.
func TestStreamingPastOldLimit(t *testing.T) {
	c, _ := serveRig(t)
	const n = 20 << 20
	cmd := fmt.Sprintf("head -c %d /dev/zero | tr '\\0' a; echo; echo 42; head -c %d /dev/zero | tr '\\0' b >&2", n, n)
	if err := c.Send(Msg{Kind: "exec", Exec: &Exec{Command: cmd, Dir: t.TempDir(), Stream: true}}); err != nil {
		t.Fatal(err)
	}
	var sent [3]int
	m, err := c.RecvResult(func(s byte, _ time.Duration, p []byte) { sent[s] += len(p) })
	if err != nil || m.Kind != "result" {
		t.Fatalf("exec: %+v %v", m, err)
	}
	r := m.Result
	if r.Err != "" || r.StdoutOverflow || r.OutputCut || sent[1] != n+4 || sent[2] != n {
		t.Fatalf("err %q overflow %v cut %v sent %v", r.Err, r.StdoutOverflow, r.OutputCut, sent)
	}
	if len(r.Stdout) > ResultStdoutMax || !strings.HasSuffix(string(r.Stdout), "a\n42\n") {
		t.Fatalf("stdout: %d bytes, ends %q", len(r.Stdout), r.Stdout[max(0, len(r.Stdout)-8):])
	}
}

// The stdout buffer keeps only its end however much is written and
// however high the limit, and the limit counts everything.
func TestTailBufferBounded(t *testing.T) {
	over := 0
	b := &tailBuffer{keep: 1 << 10, limit: 64 << 20, onOverflow: func() { over++ }}
	p := make([]byte, 700)
	for i := range 100000 { // 70 MB
		p[0] = byte(i)
		b.Write(p)
	}
	if over != 1 || !b.overflowed || len(b.Bytes()) != 1<<10 || cap(b.buf) > 8<<10 {
		t.Fatalf("over %d, kept %d, cap %d", over, len(b.Bytes()), cap(b.buf))
	}
	big := &tailBuffer{keep: 4}
	big.Write([]byte("0123456789"))
	big.Write([]byte("ab"))
	if string(big.Bytes()) != "89ab" || big.overflowed {
		t.Fatalf("big write: %q", big.Bytes())
	}
}

// AOC_OUT: an empty directory per exec, named in the environment; a get of
// it after the run returns what the run wrote, and a get of a missing
// directory is an empty tree (the connection stays usable).
func TestOutDir(t *testing.T) {
	c, _ := serveRig(t)
	out := filepath.Join(t.TempDir(), "aoc-out")
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(out, "stale.txt"), []byte("old"), 0o644)
	r := execute(t, c, Exec{Command: `test ! -e "$AOC_OUT/stale.txt" && mkdir "$AOC_OUT/sub" && echo png > "$AOC_OUT/sub/a.png" && echo "$AOC_OUT"`, Dir: t.TempDir(), OutDir: out})
	if r.ExitCode != 0 || strings.TrimSpace(string(r.Stdout)) != out {
		t.Fatalf("exec: %+v", r)
	}
	if b, err := os.ReadFile(filepath.Join(out, "sub", "a.png")); err != nil || string(b) != "png\n" {
		t.Fatalf("file: %q %v", b, err)
	}
	execute(t, c, Exec{Command: `rm -rf "$AOC_OUT"`, Dir: t.TempDir(), OutDir: out})
	if err := c.Send(Msg{Kind: "get", Dir: out}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := c.RecvTreeRaw(&buf); err != nil {
		t.Fatal(err)
	}
	if r := execute(t, c, Exec{Command: "echo still here", Dir: t.TempDir()}); string(r.Stdout) != "still here\n" {
		t.Fatalf("after an empty get: %+v", r)
	}
}

// A run that prints more than a frame holds on stdout still gets its result
// back (stdout's tail), and the connection stays usable.
func TestLargeStdoutFitsTheResult(t *testing.T) {
	c, _ := serveRig(t)
	r := execute(t, c, Exec{Command: `head -c 6000000 /dev/zero | tr '\0' 'x'; echo; echo 42`, Dir: t.TempDir()})
	if r.ExitCode != 0 || len(r.Stdout) > ResultStdoutMax || !strings.HasSuffix(string(r.Stdout), "\n42\n") {
		t.Fatalf("exit %d, %d bytes, ends %q", r.ExitCode, len(r.Stdout), r.Stdout[max(0, len(r.Stdout)-10):])
	}
	if r := execute(t, c, Exec{Command: "echo ok", Dir: t.TempDir()}); string(r.Stdout) != "ok\n" {
		t.Fatalf("after: %+v", r)
	}
}
