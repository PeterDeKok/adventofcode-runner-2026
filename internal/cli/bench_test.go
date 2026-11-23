package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
)

// A benchmark whose runs printed different answers keeps its numbers, but
// marked unreliable and explained; a steady one reads as before.
func TestLocalTableMarksNondeterministic(t *testing.T) {
	at := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	steady := bench.Version{Solution: "main", Part: 1, Code: "abc", MedianNS: 2e6, LoNS: 1e6, HiNS: 3e6, Runs: 10, Verdict: "correct", Canonical: true, Personal: true, At: at}
	out := localTable([]bench.Version{steady})
	if strings.Contains(out, "!") || strings.Contains(out, "nondeterministic") {
		t.Fatalf("steady:\n%s", out)
	}
	odd := steady
	odd.Part, odd.Verdict, odd.Nondeterministic, odd.Differs = 2, "unverified", true, "7291 ×8 · 7290 ×5"
	out = localTable([]bench.Version{steady, odd})
	lines := strings.Split(out, "\n")
	if len(lines) < 5 || !strings.Contains(lines[3], "2ms !") || !strings.Contains(lines[3], "3ms !") ||
		lines[4] != "  ⚠ nondeterministic: its runs printed different answers (7291 ×8 · 7290 ×5); the times are unreliable" ||
		!strings.Contains(out, "! unreliable: the code did different work between runs") || strings.Contains(lines[2], "!") {
		t.Fatalf("odd:\n%s", out)
	}
}
