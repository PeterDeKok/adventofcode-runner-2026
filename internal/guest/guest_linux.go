//go:build linux

// Package guest is the guest agent's init: PID 1 in aoc executor VMs. It
// mounts what a phase needs, then serves the host over the virtio-serial
// port named "aoc": it receives code and input into tmpfs, runs phases in
// fresh cgroups with metrics, sends build workspaces back, and powers off on
// shutdown or when the host goes away. It has no network code and reads no
// host files. Both cmd/aoc-agent and aoc itself (as /aoc/agent in an image)
// run it.
package guest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
)

// IsInit reports whether this process is an image's init (/aoc/agent as
// PID 1), so aoc's own binary runs the agent instead of its CLI.
func IsInit() bool { return os.Getpid() == 1 && os.Args[0] == "/aoc/agent" }

// Main runs the agent and powers the VM off; it does not return.
func Main() {
	if os.Getpid() != 1 {
		fmt.Fprintln(os.Stderr, "aoc-agent runs as PID 1 inside an aoc VM")
		os.Exit(2)
	}
	err := serve()
	if err != nil {
		fmt.Fprintln(os.Stderr, "aoc-agent:", err)
	}
	unix.Sync()
	unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
	select {}
}

func serve() error {
	mounts := []struct {
		src, dst, fstype string
		flags            uintptr
		data             string
	}{
		{"proc", "/proc", "proc", unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC, ""},
		{"sysfs", "/sys", "sysfs", unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC, ""},
		{"devtmpfs", "/dev", "devtmpfs", unix.MS_NOSUID, "mode=0755"},
		{"cgroup2", "/sys/fs/cgroup", "cgroup2", unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC, ""},
		{"tmpfs", "/tmp", "tmpfs", unix.MS_NOSUID | unix.MS_NODEV, "mode=1777"},
		{"tmpfs", "/work", "tmpfs", unix.MS_NODEV, "mode=0755"},
		{"tmpfs", "/input", "tmpfs", unix.MS_NODEV | unix.MS_NOSUID, "mode=0755"},
		{"tmpfs", "/run", "tmpfs", unix.MS_NOSUID | unix.MS_NODEV, "mode=0755"},
	}
	for _, m := range mounts {
		os.MkdirAll(m.dst, 0o755) // fails harmlessly on the read-only root
		if err := unix.Mount(m.src, m.dst, m.fstype, m.flags, m.data); err != nil {
			return fmt.Errorf("mount %s: %w", m.dst, err)
		}
	}
	// The build VM gets a writable dependency cache as a second disk.
	if _, err := os.Stat("/dev/vdb"); err == nil {
		if err := unix.Mount("/dev/vdb", "/cache", "ext4", unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
			return fmt.Errorf("mount /cache: %w", err)
		}
		os.Chmod("/cache", 0o777)
	}
	os.WriteFile("/sys/fs/cgroup/cgroup.subtree_control", []byte("+memory +pids"), 0)
	os.WriteFile("/proc/sys/kernel/perf_event_paranoid", []byte("-1"), 0)
	loopbackUp()

	env := []string{"HOME=/tmp/home", "TMPDIR=/tmp", "LANG=C.UTF-8"}
	if b, err := os.ReadFile("/aoc/env.json"); err == nil {
		var img []string
		if json.Unmarshal(b, &img) == nil {
			env = append(img, env...)
		}
	}
	os.MkdirAll("/tmp/home", 0o755)

	port, err := findPort("aoc")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	var u unix.Utsname
	unix.Uname(&u)
	return agent.Serve(agent.NewConn(f), agent.Options{
		BaseEnv: env, Cgroup: "/sys/fs/cgroup", Reap: true,
		FreshDir: "/run/aoc-fresh", Scratch: []string{"/tmp", "/run", "/dev/shm"}, InputDir: "/input", Seal: "/work",
		Kernel: strings.TrimRight(string(u.Release[:]), "\x00"),
	})
}

// findPort maps a virtio-serial port name to its device (no udev here).
func findPort(name string) (string, error) {
	dirs, _ := filepath.Glob("/sys/class/virtio-ports/*")
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "name"))
		if err == nil && strings.TrimSpace(string(b)) == name {
			return "/dev/" + filepath.Base(d), nil
		}
	}
	return "", fmt.Errorf("no virtio-serial port named %q", name)
}

// loopbackUp brings up lo, which some toolchains expect even offline.
func loopbackUp() {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer unix.Close(fd)
	ifr, err := unix.NewIfreq("lo")
	if err != nil {
		return
	}
	if err := unix.IoctlIfreq(fd, unix.SIOCGIFFLAGS, ifr); err != nil {
		return
	}
	ifr.SetUint16(ifr.Uint16() | unix.IFF_UP)
	unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, ifr)
}
