package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// VMMachine runs benchmarks in aoc's VMs.
type VMMachine struct{ *vm.Executor }

// Build runs a build phase in a build VM.
func (m VMMachine) Build(ctx context.Context, s executor.Spec) executor.Result {
	return m.Executor.Run(ctx, s)
}

// StartRun boots a run VM with the build's workspace.
func (m VMMachine) StartRun(ctx context.Context, s executor.Spec) (Session, error) {
	v, err := m.Executor.StartRun(ctx, s)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// Version identifies the kernel and the executor's image.
func (m VMMachine) Version(name string) string {
	a, err := vm.LoadAssets(m.Assets)
	if err != nil {
		return ""
	}
	return short(a.Kernel) + "/" + short(a.Images[name].SHA256)
}

// Recipe is the hash of the recipe the executor's image was built from.
func (m VMMachine) Recipe(name string) string {
	a, err := vm.LoadAssets(m.Assets)
	if err != nil {
		return ""
	}
	return a.Images[name].Recipe
}

// recipeOf asks a machine that knows recipes (VMMachine) for one.
func recipeOf(m any, name string) string {
	if r, ok := m.(interface{ Recipe(string) string }); ok && name != "" {
		return r.Recipe(name)
	}
	return ""
}

// Gate is the benchmark gate for the run VM size.
func (m VMMachine) Gate() (bool, string) {
	g := vm.CheckGate(Profile.CPUs)
	return g.OK(), g.Failures()
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// VMProfile is the fixed run VM size of benchmarks.
type VMProfile struct{ CPUs, MemoryMB int }

// Profile is the benchmark run VM profile.
var Profile = VMProfile{CPUs: 2, MemoryMB: 2048}

func (p VMProfile) String() string { return fmt.Sprintf("cpus=%d,mem=%d", p.CPUs, p.MemoryMB) }

var nonID = regexp.MustCompile(`[^a-z0-9-]+`)

// Fingerprint names this machine for bench/<machine>/ in the stats repo:
// a name plus a hash of what makes timings comparable (CPU model, logical
// CPUs, memory). The name is "bench" unless [bench] machine in the profile
// says otherwise; the host name is not used (the path is pushed).
func Fingerprint(name string) string {
	name = strings.Trim(nonID.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if name == "" {
		name = "bench"
	}
	var model, mem string
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
				model = strings.TrimSpace(v)
				break
			}
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		mem = strings.Fields(strings.SplitN(string(b), "\n", 2)[0] + " x x")[1]
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", model, runtime.NumCPU(), mem, runtime.GOARCH)))
	return name + "-" + hex.EncodeToString(h[:4])
}
