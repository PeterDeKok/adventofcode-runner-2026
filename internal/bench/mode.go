package bench

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Mode switches the machine into benchmark mode around jobs (turbo off,
// performance governor), so scheduled jobs pass the benchmark gate.
type Mode interface {
	On(ctx context.Context) error
	Off(ctx context.Context) error
}

// DefaultModePath is where `aoc vm bench-mode` tells the owner to install
// the aoc-bench-mode script (root-owned).
const DefaultModePath = "/usr/local/libexec/aoc/aoc-bench-mode"

// SudoMode runs the root-owned aoc-bench-mode script through a sudoers rule
// that allows exactly "on", "off" and "status" (sudo -n: never a prompt).
type SudoMode struct{ Path string }

func (m SudoMode) run(ctx context.Context, arg string) (string, error) {
	out, err := exec.CommandContext(ctx, "sudo", "-n", m.Path, arg).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("sudo -n %s %s: %v: %s", m.Path, arg, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// On enters benchmark mode.
func (m SudoMode) On(ctx context.Context) error { _, err := m.run(ctx, "on"); return err }

// Off restores what On changed.
func (m SudoMode) Off(ctx context.Context) error { _, err := m.run(ctx, "off"); return err }

// ModeStatus describes the bench-mode helper: "" when usable (installed
// root-owned, not writable by others, and the sudo rule works).
func ModeStatus(ctx context.Context, path string) (state, problem string) {
	if !filepath.IsAbs(path) {
		return "", "the path must be absolute (sudo rules match the full path)"
	}
	if _, err := os.Stat(path); err != nil {
		return "", "not installed"
	}
	// The script and its directory must be root's alone: whoever can
	// change them runs code as root through the sudo rule.
	for _, p := range []string{path, filepath.Dir(path)} {
		fi, err := os.Stat(p)
		if err != nil {
			return "", err.Error()
		}
		if fi.Mode().Perm()&0o022 != 0 || !ownedByRoot(fi) {
			return "", p + " must be owned by root and writable by root only: reinstall it as shown"
		}
	}
	out, err := SudoMode{Path: path}.run(ctx, "status")
	if err != nil {
		return "", "the sudo rule is missing or does not match (sudo -n fails)"
	}
	return out, ""
}

// WithMode returns the helper as a Mode when it is installed, else nil.
func WithMode(path string) Mode {
	if !filepath.IsAbs(path) {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return SudoMode{Path: path}
}

func ownedByRoot(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}
