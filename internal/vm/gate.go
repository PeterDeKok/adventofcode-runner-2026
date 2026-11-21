package vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Gate is the benchmark gate: conditions under which VM timings are
// comparable. Benchmark jobs defer when it fails; manual runs go ahead,
// labelled non-canonical.
type Gate struct {
	Checks []Check
}

// OK reports whether every check passed.
func (g Gate) OK() bool {
	for _, c := range g.Checks {
		if !c.OK {
			return false
		}
	}
	return true
}

// Failures lists the failed checks as "name: status".
func (g Gate) Failures() string {
	var f []string
	for _, c := range g.Checks {
		if !c.OK {
			f = append(f, c.Name+": "+c.Status)
		}
	}
	return strings.Join(f, "; ")
}

// SysRoot is where sysfs is read (tests point it elsewhere).
var SysRoot = "/sys"

func sysRead(p string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(SysRoot, p))
	return strings.TrimSpace(string(b)), err == nil
}

// CheckGate evaluates the benchmark gate for a VM with cpus vCPUs.
func CheckGate(cpus int) Gate {
	var g Gate
	// AC power (a machine without batteries counts as on mains).
	supplies, _ := filepath.Glob(filepath.Join(SysRoot, "class/power_supply/*"))
	power := Check{"power", true, "no battery"}
	for _, s := range supplies {
		rel, _ := filepath.Rel(SysRoot, s)
		if t, _ := sysRead(filepath.Join(rel, "type")); t == "Mains" {
			if on, _ := sysRead(filepath.Join(rel, "online")); on == "1" {
				power = Check{"power", true, "on AC"}
				break
			}
			power = Check{"power", false, "on battery"}
		}
	}
	g.Checks = append(g.Checks, power)

	// Governor: performance on every CPU that has cpufreq.
	govs, _ := filepath.Glob(filepath.Join(SysRoot, "devices/system/cpu/cpu*/cpufreq/scaling_governor"))
	gov := Check{"governor", true, "no cpufreq (fixed frequency)"}
	seen := map[string]bool{}
	for _, p := range govs {
		b, _ := os.ReadFile(p)
		seen[strings.TrimSpace(string(b))] = true
	}
	if len(seen) > 0 {
		var names []string
		for n := range seen {
			names = append(names, n)
		}
		sort.Strings(names)
		gov = Check{"governor", len(seen) == 1 && seen["performance"], strings.Join(names, ",")}
		if !gov.OK {
			gov.Status += " (want performance: sudo cpupower frequency-set -g performance)"
		}
	}
	g.Checks = append(g.Checks, gov)

	// Turbo off (Intel pstate, or the generic boost switch).
	turbo := Check{"turbo", false, "cannot tell whether turbo is off"}
	if v, ok := sysRead("devices/system/cpu/intel_pstate/no_turbo"); ok {
		turbo = Check{"turbo", v == "1", map[bool]string{true: "off", false: "on (echo 1 | sudo tee /sys/devices/system/cpu/intel_pstate/no_turbo)"}[v == "1"]}
	} else if v, ok := sysRead("devices/system/cpu/cpufreq/boost"); ok {
		turbo = Check{"turbo", v == "0", map[bool]string{true: "off", false: "on (echo 0 | sudo tee /sys/devices/system/cpu/cpufreq/boost)"}[v == "0"]}
	}
	g.Checks = append(g.Checks, turbo)

	// Pinning: enough physical (performance) cores, and taskset.
	pin := Check{"pinning", false, ""}
	cores := PinCPUs(cpus)
	_, err := exec.LookPath("taskset")
	switch {
	case err != nil:
		pin.Status = "taskset not installed (util-linux)"
	case len(cores) < cpus:
		pin.Status = "fewer than " + strconv.Itoa(cpus) + " physical performance cores"
	default:
		pin = Check{"pinning", true, "vCPUs on CPUs " + intsString(cores)}
	}
	g.Checks = append(g.Checks, pin)
	return g
}

// PinCPUs picks n host CPUs for vCPUs: one logical CPU per physical core,
// performance cores only on hybrid CPUs, highest-numbered first so CPU 0
// (interrupts, housekeeping) stays free.
func PinCPUs(n int) []int {
	allowed := map[int]bool{}
	if v, ok := sysRead("bus/event_source/devices/cpu_core/cpus"); ok { // hybrid: P-cores
		for _, c := range cpuList(v) {
			allowed[c] = true
		}
	}
	paths, _ := filepath.Glob(filepath.Join(SysRoot, "devices/system/cpu/cpu[0-9]*/topology/core_cpus_list"))
	firsts := map[int]bool{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sib := cpuList(string(b))
		if len(sib) == 0 {
			continue
		}
		first := sib[0]
		if len(allowed) > 0 && !allowed[first] {
			continue
		}
		firsts[first] = true
	}
	var cpus []int
	for c := range firsts {
		cpus = append(cpus, c)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(cpus)))
	var out []int
	for _, c := range cpus {
		if c == 0 && len(cpus) > n {
			continue
		}
		if len(out) == n {
			break
		}
		out = append(out, c)
	}
	sort.Ints(out)
	return out
}

func cpuList(s string) []int {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		for i := a; i <= b; i++ {
			out = append(out, i)
		}
	}
	return out
}

func intsString(xs []int) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = strconv.Itoa(x)
	}
	return strings.Join(s, ",")
}
