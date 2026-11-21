// Package perfhelper is the small privileged helper (aoc-perf) that opens
// instruction counters on a VM for aoc, and aoc's side of talking to it.
//
// Ubuntu's default kernel.perf_event_paranoid (4) refuses all unprivileged
// counting. Instead of lowering it machine-wide, the owner installs aoc-perf
// once with the CAP_PERFMON file capability. aoc starts it with the PID of a
// QEMU it just launched; the helper checks that PID, opens one counter per
// vCPU thread and host PMU with attributes it alone decides, passes the
// counter file descriptors back over a socket, and exits. aoc then only
// enables, disables and reads them; it never holds the capability.
//
// The helper refuses any target that is not a QEMU process of the same user
// started by the same parent (its sibling), so it cannot be used to watch
// other programs. It reads nothing from the environment.
package perfhelper

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Version is the helper protocol. aoc refuses a helper of another version.
const Version = 1

// DefaultPath is where `aoc vm perf-helper` tells the owner to install it:
// root-owned, outside anything the user (or aoc's self-update) can write.
const DefaultPath = "/usr/local/libexec/aoc/aoc-perf"

// maxFDs caps the counters per request (vCPUs × PMUs).
const maxFDs = 128

type header struct {
	Version int    `json:"version"`
	FDs     int    `json:"fds"`
	Error   string `json:"error,omitempty"`
}

// ---- helper side ---------------------------------------------------------

// Serve is aoc-perf's main: args are [pid], the reply goes to file
// descriptor 3. It returns the exit code.
func Serve(args []string) int {
	if len(args) == 1 && args[0] == "-version" {
		fmt.Println(Version)
		return 0
	}
	sock := 3
	fds, err := openFor(args)
	h := header{Version: Version, FDs: len(fds)}
	if err != nil {
		h.Error = err.Error()
	}
	b, _ := json.Marshal(h)
	var oob []byte
	if len(fds) > 0 {
		oob = unix.UnixRights(fds...)
	}
	if serr := unix.Sendmsg(sock, b, oob, nil, 0); serr != nil {
		fmt.Fprintln(os.Stderr, "aoc-perf: reply:", serr)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "aoc-perf:", err)
		return 1
	}
	return 0
}

func openFor(args []string) ([]int, error) {
	if len(args) != 1 {
		return nil, errors.New("usage: aoc-perf PID (started by aoc, reply on fd 3)")
	}
	pid, err := strconv.Atoi(args[0])
	if err != nil || pid <= 1 {
		return nil, fmt.Errorf("bad pid %q", args[0])
	}
	if err := CheckTarget(pid, os.Getuid(), os.Getppid()); err != nil {
		return nil, err
	}
	tids, err := VCPUThreads(pid)
	if err != nil {
		return nil, err
	}
	var fds []int
	for _, tid := range tids {
		for _, ext := range PMUs() {
			fd, err := OpenCounter(tid, ext)
			if err != nil {
				for _, f := range fds {
					unix.Close(f)
				}
				return nil, fmt.Errorf("counter on thread %d: %w", tid, err)
			}
			fds = append(fds, fd)
			if len(fds) > maxFDs {
				return nil, errors.New("too many vCPU threads")
			}
		}
	}
	return fds, nil
}

// CheckTarget accepts pid only if it is a QEMU system emulator of real user
// uid whose parent is ppid.
func CheckTarget(pid, uid, ppid int) error {
	st, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return fmt.Errorf("process %d: %w", pid, err)
	}
	var gotUID, gotPPID = -1, -1
	for _, l := range strings.Split(string(st), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] == "Uid:" {
			gotUID, _ = strconv.Atoi(f[1])
		}
		if len(f) >= 2 && f[0] == "PPid:" {
			gotPPID, _ = strconv.Atoi(f[1])
		}
	}
	if gotUID != uid {
		return fmt.Errorf("process %d belongs to another user", pid)
	}
	if gotPPID != ppid {
		return fmt.Errorf("process %d was not started by the caller", pid)
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return fmt.Errorf("process %d: %w", pid, err)
	}
	if !strings.HasPrefix(filepath.Base(exe), "qemu-system-") {
		return fmt.Errorf("process %d is not QEMU (%s)", pid, filepath.Base(exe))
	}
	return nil
}

// VCPUThreads lists a QEMU process's vCPU threads ("CPU <n>/KVM"; QEMU names
// them with -name …,debug-threads=on).
func VCPUThreads(pid int) ([]int, error) {
	dirs, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*", pid))
	if err != nil {
		return nil, err
	}
	var tids []int
	for _, d := range dirs {
		comm, err := os.ReadFile(filepath.Join(d, "comm"))
		if err != nil {
			continue
		}
		c := strings.TrimSpace(string(comm))
		if strings.HasPrefix(c, "CPU ") && strings.HasSuffix(c, "/KVM") {
			if tid, err := strconv.Atoi(filepath.Base(d)); err == nil {
				tids = append(tids, tid)
			}
		}
	}
	if len(tids) == 0 {
		return nil, errors.New("no QEMU vCPU threads found")
	}
	return tids, nil
}

// PMUs returns the config extension of each host CPU PMU: the PMU type in the
// upper bits on hybrid CPUs (P- and E-cores), else just the generic event.
func PMUs() []uint64 {
	var out []uint64
	dirs, _ := filepath.Glob("/sys/bus/event_source/devices/cpu_*")
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "type"))
		if err != nil {
			continue
		}
		if t, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32); err == nil {
			out = append(out, t<<32)
		}
	}
	if len(out) == 0 {
		out = []uint64{0}
	}
	return out
}

// OpenCounter opens a disabled counter of the instructions thread tid runs
// in guest user mode on one PMU. The attributes are fixed: user mode only
// (no kernel, guest or host), guest mode only (exclude_host).
func OpenCounter(tid int, ext uint64) (int, error) {
	attr := unix.PerfEventAttr{
		Type:   unix.PERF_TYPE_HARDWARE,
		Config: ext | unix.PERF_COUNT_HW_INSTRUCTIONS,
		Size:   uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
		Bits:   unix.PerfBitDisabled | unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv | unix.PerfBitExcludeHost,
	}
	return unix.PerfEventOpen(&attr, tid, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
}

// ---- aoc side ------------------------------------------------------------

// Request runs the helper at path for qemuPid (a child of this process) and
// returns the counters it opened.
func Request(path string, qemuPid int) ([]int, error) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	mine := pair[0]
	defer unix.Close(mine)
	theirs := os.NewFile(uintptr(pair[1]), "aoc-perf-reply")
	cmd := exec.Command(path, strconv.Itoa(qemuPid))
	cmd.Env = []string{} // the helper reads nothing from the environment
	cmd.ExtraFiles = []*os.File{theirs}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err = cmd.Start()
	theirs.Close()
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 4096)
	oob := make([]byte, unix.CmsgSpace(4*maxFDs))
	n, oobn, _, _, rerr := unix.Recvmsg(mine, buf, oob, unix.MSG_CMSG_CLOEXEC)
	werr := cmd.Wait()
	var fds []int
	if rerr == nil && oobn > 0 {
		msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
		if err == nil {
			for _, m := range msgs {
				if got, err := unix.ParseUnixRights(&m); err == nil {
					fds = append(fds, got...)
				}
			}
		}
	}
	fail := func(err error) ([]int, error) {
		for _, f := range fds {
			unix.Close(f)
		}
		return nil, err
	}
	if rerr != nil || n == 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && werr != nil {
			msg = werr.Error()
		}
		return fail(fmt.Errorf("aoc-perf gave no answer: %s", msg))
	}
	var h header
	if err := json.Unmarshal(buf[:n], &h); err != nil {
		return fail(fmt.Errorf("aoc-perf: %w", err))
	}
	if h.Version != Version {
		return fail(fmt.Errorf("aoc-perf speaks version %d, aoc needs %d: reinstall it (aoc vm perf-helper)", h.Version, Version))
	}
	if h.Error != "" {
		return fail(errors.New("aoc-perf: " + h.Error))
	}
	if len(fds) != h.FDs || len(fds) == 0 {
		return fail(fmt.Errorf("aoc-perf sent %d counters, announced %d", len(fds), h.FDs))
	}
	return fds, nil
}

// Status describes the helper at path: "" when usable as far as can be told
// without a VM (installed, right version, has the capability).
func Status(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "not installed"
	}
	if st.Mode().Perm()&0o022 != 0 {
		return "writable by others: reinstall it root-owned, mode 0755"
	}
	out, err := exec.Command(path, "-version").Output()
	if err != nil {
		return "does not run: " + err.Error()
	}
	if v := strings.TrimSpace(string(out)); v != strconv.Itoa(Version) {
		return fmt.Sprintf("version %s, aoc needs %d: reinstall it", v, Version)
	}
	caps, err := unix.Getxattr(path, "security.capability", make([]byte, 64))
	if err != nil || caps == 0 {
		return "has no capability: sudo setcap cap_perfmon+ep " + path
	}
	return ""
}
