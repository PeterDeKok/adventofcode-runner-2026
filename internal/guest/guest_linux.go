//go:build linux

// Package guest is the guest agent's init: PID 1 in aoc executor VMs. It
// mounts what a phase needs, then serves the host over the virtio-serial
// port named "aoc": it receives code and input into tmpfs, runs phases in
// fresh cgroups with metrics, sends build workspaces back, and powers off on
// shutdown or when the host goes away. It has no network code and reads no
// host files. cmd/aoc-agent runs it.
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

// The kernel starts the agent from its own small boot disk (label
// aoc-agent); the executor image is another read-only disk (label aoc),
// which the agent makes its root before anything else, as switch_root does.
// Images from before (the agent inside, booted as the root) still work: then
// there is nothing to switch.
func switchToImage() error {
	if _, err := os.Stat("/aoc/env.json"); err == nil {
		return nil // booted from the image itself
	}
	if err := unix.Mount("devtmpfs", "/dev", "devtmpfs", unix.MS_NOSUID, "mode=0755"); err != nil {
		return fmt.Errorf("mount /dev: %w", err)
	}
	dev, err := diskByLabel("aoc")
	if err != nil {
		return err
	}
	if err := unix.Mount(dev, "/image", "ext4", unix.MS_RDONLY|unix.MS_NODEV, ""); err != nil {
		return fmt.Errorf("mount the executor image %s: %w", dev, err)
	}
	if err := unix.Unmount("/dev", 0); err != nil {
		return fmt.Errorf("unmount /dev: %w", err)
	}
	if err := unix.Chdir("/image"); err != nil {
		return err
	}
	if err := unix.Mount(".", "/", "", unix.MS_MOVE, ""); err != nil {
		return fmt.Errorf("move the image to /: %w", err)
	}
	if err := unix.Chroot("."); err != nil {
		return fmt.Errorf("chroot: %w", err)
	}
	return unix.Chdir("/")
}

// diskByLabel finds the virtio disk whose ext2/ext4 volume name is label
// (no udev or blkid here: the superblock's name at byte 1144).
func diskByLabel(label string) (string, error) {
	devs, _ := filepath.Glob("/dev/vd[a-z]")
	for _, d := range devs {
		f, err := os.Open(d)
		if err != nil {
			continue
		}
		sb := make([]byte, 136)
		_, err = f.ReadAt(sb, 1024)
		f.Close()
		if err != nil || sb[56] != 0x53 || sb[57] != 0xef {
			continue
		}
		if strings.TrimRight(string(sb[120:136]), "\x00") == label {
			return d, nil
		}
	}
	return "", fmt.Errorf("no disk labelled %q among %v", label, devs)
}

func serve() error {
	if err := switchToImage(); err != nil {
		return err
	}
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
	// The build VM gets a writable dependency cache as another disk.
	if dev, err := diskByLabel("aoc-cache"); err == nil {
		if err := unix.Mount(dev, "/cache", "ext4", unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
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
