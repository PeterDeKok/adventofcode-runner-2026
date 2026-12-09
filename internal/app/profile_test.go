package app

import (
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// A profile run (aoc profile) of the code now is neither a commit's Runtime
// nor the README's time, however fast and correct it is.
func TestProfileRunsAreNoRuntime(t *testing.T) {
	c := newCommitEnv(t)
	c.run(100, runs.VariantProfile, c.hash, testAnswer)
	s := c.plan(t, commit.Request{Day: 3}).Commits[0]
	if got := trailer(s, "Runtime"); got != "" {
		t.Fatalf("Runtime %q from a profile run", got)
	}
	if table := c.a.ReadmeTable(2026); strings.Contains(table, "‡") || strings.Contains(table, "µs") || strings.Contains(table, "ns |") {
		t.Fatalf("README counted a profile run:\n%s", table)
	}
	c.run(2_000_000, "speed", c.hash, testAnswer)
	if got := trailer(c.plan(t, commit.Request{Day: 3}).Commits[0], "Runtime"); got != "2ms" {
		t.Fatalf("Runtime %q, want the speed run's", got)
	}
}
