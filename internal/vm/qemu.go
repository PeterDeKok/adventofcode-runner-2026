package vm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
)

// Guest network addresses of QEMU's user-mode network. The build VM's only
// route out is the proxy at ProxyAddr, forwarded to the host.
const (
	guestIP   = "10.0.2.15"
	gatewayIP = "10.0.2.2"
	ProxyAddr = "10.0.2.100:3128"
)

// SessionOptions describe one VM.
type SessionOptions struct {
	Assets    string // assets directory
	Executor  string
	CPUs      int
	MemoryMB  int
	CacheDisk string   // writable dependency cache (build VM), "" for none
	ProxyCmd  []string // network: command QEMU runs per proxied connection; nil: no network device
	Boot      time.Duration
	Pin       []int // host CPUs for QEMU (taskset); nil: unpinned

	cpu string // QEMU -cpu (default "host"); tests use "host,pmu=off"
}

// Session is a running VM with its agent connection.
type Session struct {
	Hello   agent.Hello
	cmd     *exec.Cmd
	p       *proc // the QEMU process; nil until it started
	conn    *agent.Conn
	sock    net.Conn
	dir     string
	stderr  bytes.Buffer
	exited  chan struct{}
	console string

	// Instruction counting: "guest" (the VM's own PMU), "host" (counted
	// from the host, see guestCounter) or "" (none; CountNote says why).
	Counting  string
	CountNote string
	host      *guestCounter
}

// Start boots a VM and waits for the agent's hello.
func Start(ctx context.Context, o SessionOptions) (*Session, error) {
	if err := Platform(); err != nil {
		return nil, err
	}
	if o.CPUs <= 0 {
		o.CPUs = 2
	}
	if o.MemoryMB <= 0 {
		o.MemoryMB = 2048
	}
	if o.Boot <= 0 {
		o.Boot = 60 * time.Second
	}
	kernel := filepath.Join(o.Assets, "kernel", "bzImage")
	var image string
	if a, err := LoadAssets(o.Assets); err == nil {
		image, _ = a.ImagePath(o.Assets, o.Executor)
	}
	if image == "" {
		return nil, fmt.Errorf("VM assets have no %s image: run `aoc vm build`, or use a release", o.Executor)
	}
	for _, p := range []string{kernel, image} {
		if _, err := os.Stat(p); err != nil {
			return nil, fmt.Errorf("VM assets incomplete (%v): run `aoc vm build`, or use a release", err)
		}
	}
	dir, err := os.MkdirTemp("", "aoc-vm-")
	if err != nil {
		return nil, err
	}
	s := &Session{dir: dir, console: filepath.Join(dir, "console.log")}
	fail := func(err error) (*Session, error) {
		if s.p != nil {
			s.p.kill()
			<-s.exited // reaped: a failed boot leaves nothing behind
		}
		os.RemoveAll(dir)
		return nil, err
	}
	sockPath := filepath.Join(dir, "agent.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return fail(err)
	}
	defer ln.Close()

	if o.cpu == "" {
		o.cpu = "host"
	}
	// The VM boots the agent from its own small disk, which then makes the
	// image its root; images with the agent inside (older assets) boot as
	// the root themselves. Disks are found by label in the guest.
	root := image
	var imageDrive []string
	if _, err := os.Stat(AgentDiskPath(o.Assets)); err == nil {
		root = AgentDiskPath(o.Assets)
		imageDrive = []string{"-drive", "file=" + image + ",if=none,id=image,format=raw,readonly=on", "-device", "virtio-blk-pci,drive=image"}
	}
	cmdline := []string{"console=ttyS0", "root=/dev/vda", "ro", "rootfstype=ext4", "init=/aoc/agent", "quiet", "panic=-1", "random.trust_cpu=on"}
	args := []string{
		"-machine", "q35,accel=kvm", "-cpu", o.cpu, "-smp", strconv.Itoa(o.CPUs), "-m", strconv.Itoa(o.MemoryMB),
		"-nodefaults", "-no-user-config", "-nographic", "-no-reboot",
		"-name", "aoc,debug-threads=on", // names vCPU threads "CPU n/KVM" (host-side counting)
		"-serial", "file:" + s.console,
		"-kernel", kernel,
		"-drive", "file=" + root + ",if=none,id=root,format=raw,readonly=on", "-device", "virtio-blk-pci,drive=root",
		"-device", "virtio-rng-pci",
		"-device", "virtio-serial-pci,id=vs",
		"-chardev", "socket,id=agent,path=" + sockPath,
		"-device", "virtserialport,bus=vs.0,chardev=agent,name=aoc",
	}
	args = append(args, imageDrive...)
	if o.CacheDisk != "" {
		args = append(args, "-drive", "file="+o.CacheDisk+",if=none,id=cache,format=raw", "-device", "virtio-blk-pci,drive=cache")
	}
	if o.ProxyCmd != nil {
		quoted := make([]string, len(o.ProxyCmd))
		for i, a := range o.ProxyCmd {
			quoted[i] = contract.ShellQuote(a)
		}
		// restrict=on: the guest can reach nothing but the guestfwd target.
		args = append(args,
			"-netdev", "user,id=n0,restrict=on,net=10.0.2.0/24,host="+gatewayIP+",guestfwd=tcp:"+ProxyAddr+"-cmd:"+strings.Join(quoted, " "),
			"-device", "virtio-net-pci,netdev=n0")
		cmdline = append(cmdline, "ip="+guestIP+"::"+gatewayIP+":255.255.255.0::eth0:off")
	} else {
		args = append(args, "-nic", "none")
	}
	args = append(args, "-append", strings.Join(cmdline, " "))

	bin := QEMU
	if len(o.Pin) > 0 {
		args = append([]string{"-c", intsString(o.Pin), QEMU}, args...)
		bin = "taskset"
	}
	s.cmd = exec.Command(bin, args...)
	s.cmd.Stdout, s.cmd.Stderr = io.Discard, &s.stderr
	s.cmd.SysProcAttr = procAttr()
	p, err := procs.start(s.cmd)
	if err != nil {
		return fail(fmt.Errorf("starting %s: %w", QEMU, err))
	}
	s.p, s.exited = p, p.exited

	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	boot, cancel := context.WithTimeout(ctx, o.Boot)
	defer cancel()
	select {
	case s.sock = <-accepted:
	case <-s.exited:
		return fail(fmt.Errorf("qemu exited: %s", s.why()))
	case <-boot.Done():
		return fail(fmt.Errorf("VM did not start: %w; %s", boot.Err(), s.why()))
	}
	s.conn = agent.NewConn(s.sock)
	hello := make(chan error, 1)
	go func() {
		m, err := s.conn.Recv()
		if err == nil && (m.Kind != "hello" || m.Hello == nil) {
			err = fmt.Errorf("agent: unexpected %q", m.Kind)
		}
		if err == nil {
			s.Hello = *m.Hello
		}
		hello <- err
	}()
	select {
	case err := <-hello:
		if err != nil {
			return fail(fmt.Errorf("agent: %w; %s", err, s.why()))
		}
	case <-s.exited:
		return fail(fmt.Errorf("VM stopped while booting: %s", s.why()))
	case <-boot.Done():
		return fail(fmt.Errorf("agent did not answer: %w; %s", boot.Err(), s.why()))
	}
	if s.Hello.Protocol != agent.Version {
		return fail(fmt.Errorf("guest agent protocol %d (from %s), host %d: the guest agent and this aoc do not match (after make install, restart the daemon; or aoc vm build)", s.Hello.Protocol, s.Hello.BuildName(), agent.Version))
	}
	if s.Hello.Perf {
		s.Counting = "guest"
	} else if err := s.countFromHost(ctx); err != nil {
		s.CountNote = s.Hello.PerfErr + "; " + err.Error()
	} else {
		s.Counting = "host"
		s.CountNote = HostCountingNote
	}
	return s, nil
}

// HostCountingNote labels instruction counts taken from the host.
const HostCountingNote = "instructions counted from the host: all guest user space during the phase, including the agent's small share"

// countFromHost sets up host-side counting and checks it sees a probe phase.
func (s *Session) countFromHost(ctx context.Context) error {
	g, err := openGuestCounter(s.cmd.Process.Pid)
	if err != nil {
		return err
	}
	g.start()
	_, _, err = s.Exec(ctx, agent.Exec{Command: "true", Dir: "/"}, nil)
	n, serr := g.stop()
	switch {
	case err != nil:
		g.Close()
		return fmt.Errorf("host-side counting probe: %w", err)
	case serr != nil:
		g.Close()
		return serr
	case n == 0:
		g.Close()
		return errors.New("host-side counting read zero")
	}
	s.host = g
	return nil
}

// why summarises a failure from QEMU's stderr and the console log.
func (s *Session) why() string {
	msg := strings.TrimSpace(s.stderr.String())
	if b, err := os.ReadFile(s.console); err == nil && len(b) > 0 {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 5 {
			lines = lines[len(lines)-5:]
		}
		msg += " | console: " + strings.Join(lines, " / ")
	}
	if msg == "" {
		return "no output"
	}
	return msg
}

// call sends a request and waits for one control reply, failing if the VM
// dies or ctx ends (which kills the VM).
func (s *Session) call(ctx context.Context, send func() error, reply func() error) error {
	done := make(chan error, 1)
	go func() {
		if err := send(); err != nil {
			done <- err
			return
		}
		done <- reply()
	}()
	select {
	case err := <-done:
		return err
	case <-s.exited:
		<-done // its connection is closed: the reader returns
		return fmt.Errorf("VM stopped: %s", s.why())
	case <-ctx.Done():
		// Wait until it is gone, and for the reader too: the caller then
		// lets go of the VM, and the next run must find it dead (and boot
		// another, closing this session), not take over one still dying.
		s.kill()
		<-s.exited
		<-done
		return ctx.Err()
	}
}

func (s *Session) expectOK() error {
	m, err := s.conn.Recv()
	if err != nil {
		return err
	}
	if m.Kind != "ok" {
		return fmt.Errorf("agent: %s %s", m.Kind, m.Error)
	}
	return nil
}

// PutRaw sends a tar stream to be unpacked under dir.
func (s *Session) PutRaw(ctx context.Context, dir string, tarStream io.Reader) error {
	return s.call(ctx, func() error {
		if err := s.conn.Send(agent.Msg{Kind: "put", Dir: dir}); err != nil {
			return err
		}
		return s.conn.SendRaw(tarStream)
	}, s.expectOK)
}

// Get receives dir as a tar stream.
func (s *Session) Get(ctx context.Context, dir string, w io.Writer) error {
	return s.call(ctx, func() error { return s.conn.Send(agent.Msg{Kind: "get", Dir: dir}) },
		func() error { return s.conn.RecvTreeRaw(w) })
}

// Exec runs one phase and returns its result and the host-measured wall time
// of the phase (request sent to result received).
// Exec runs one phase. With out set, the phase streams its output there as
// it is written.
func (s *Session) Exec(ctx context.Context, x agent.Exec, out executor.OutputFunc) (agent.Result, time.Duration, error) {
	x.Stream = out != nil
	var onOut func(byte, time.Duration, []byte)
	if out != nil {
		onOut = func(st byte, at time.Duration, p []byte) { out(executor.Stream(st), at, p) }
	}
	var r agent.Result
	var start time.Time
	err := s.call(ctx, func() error {
		if s.host != nil {
			s.host.start()
		}
		start = time.Now()
		return s.conn.Send(agent.Msg{Kind: "exec", Exec: &x})
	}, func() error {
		m, err := s.conn.RecvResult(onOut)
		if s.host != nil {
			n, cerr := s.host.stop()
			if err == nil && cerr == nil && m.Result != nil && m.Result.Instructions == nil {
				m.Result.Instructions = &n
			}
		}
		if err != nil {
			return err
		}
		if m.Kind != "result" || m.Result == nil {
			return fmt.Errorf("agent: %s %s", m.Kind, m.Error)
		}
		r = *m.Result
		return nil
	})
	return r, time.Since(start), err
}

// Close shuts the VM down (cleanly if it answers) and removes its files.
func (s *Session) Close() error {
	defer os.RemoveAll(s.dir)
	if s.host != nil {
		defer s.host.Close()
	}
	if s.conn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.call(ctx, func() error { return s.conn.Send(agent.Msg{Kind: "shutdown"}) }, s.expectOK)
		cancel()
	}
	select {
	case <-s.exited:
	case <-time.After(10 * time.Second):
		s.kill()
		<-s.exited
	}
	if s.sock != nil {
		s.sock.Close()
	}
	return nil
}

func (s *Session) kill() { s.p.kill() }
