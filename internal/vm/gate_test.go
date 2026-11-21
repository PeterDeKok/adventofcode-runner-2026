package vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeSys(t *testing.T, files map[string]string) {
	root := t.TempDir()
	for p, v := range files {
		f := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(v+"\n"), 0o644)
	}
	old := SysRoot
	SysRoot = root
	t.Cleanup(func() { SysRoot = old })
}

// A hybrid laptop: 4 P-cores with SMT (CPUs 0-7), 4 E-cores (8-11).
func hybrid(gov, noTurbo, online string) map[string]string {
	m := map[string]string{
		"class/power_supply/AC/type": "Mains", "class/power_supply/AC/online": online,
		"class/power_supply/BAT0/type":             "Battery",
		"devices/system/cpu/intel_pstate/no_turbo": noTurbo,
		"bus/event_source/devices/cpu_core/cpus":   "0-7",
		"bus/event_source/devices/cpu_atom/cpus":   "8-11",
	}
	pSiblings := []string{"0-1", "0-1", "2-3", "2-3", "4-5", "4-5", "6-7", "6-7"}
	for c := 0; c < 12; c++ {
		sib := itoa(c) // E-cores: no SMT
		if c < 8 {
			sib = pSiblings[c]
		}
		m["devices/system/cpu/cpu"+itoa(c)+"/topology/core_cpus_list"] = sib
		m["devices/system/cpu/cpu"+itoa(c)+"/cpufreq/scaling_governor"] = gov
	}
	return m
}

func itoa(i int) string { return intsString([]int{i}) }

func TestGate(t *testing.T) {
	fakeSys(t, hybrid("performance", "1", "1"))
	g := CheckGate(2)
	if !g.OK() {
		t.Fatalf("benchmark-ready host failed: %s", g.Failures())
	}
	// One thread per P-core, highest first, never an E-core, CPU 0 spared.
	if got := intsString(PinCPUs(2)); got != "4,6" {
		t.Fatalf("pin 2: %s", got)
	}
	if got := intsString(PinCPUs(4)); got != "0,2,4,6" {
		t.Fatalf("pin 4: %s", got)
	}
	if g := CheckGate(5); g.OK() || !strings.Contains(g.Failures(), "fewer than 5") {
		t.Fatalf("5 vCPUs on 4 P-cores: %s", g.Failures())
	}

	fakeSys(t, hybrid("powersave", "0", "0"))
	f := CheckGate(2).Failures()
	for _, want := range []string{"power: on battery", "governor: powersave", "turbo: on"} {
		if !strings.Contains(f, want) {
			t.Errorf("missing %q in %q", want, f)
		}
	}
}
