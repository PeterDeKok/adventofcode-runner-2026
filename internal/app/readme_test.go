package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

func TestReadmeDur(t *testing.T) {
	for ns, want := range map[int64]string{
		850:           "850 ns",
		1_650:         "1.6 µs",
		12_345:        "12 µs",
		1_320_412:     "1.3 ms",
		42_000_000:    "42 ms",
		2_500_000_000: "2.50 s",
	} {
		if got := readmeDur(ns); got != want {
			t.Errorf("readmeDur(%d) = %q, want %q", ns, got, want)
		}
	}
}

// The stats table shows a benchmark's solve time when the timing harness
// measured it, and says what the times are; with both kinds in the table,
// the process times are marked.
func TestReadmeTableSolveTimes(t *testing.T) {
	c := newCommitEnv(t)
	path := filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl")
	at := calendar.Unlock(2026, 3).Add(time.Hour)
	store.AppendJSON(path, bench.LocalResult{Schema: bench.LocalSchema, At: at, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true,
		Verdict: runs.Correct, Bench: "canonical", Commit: "aaaa", Code: c.hash, WallNS: []int64{1_300_000, 1_320_000, 1_400_000},
		SolveNS: []int64{1_700, 1_600, 1_650}, Timing: runs.TimingHarness, Measurement: runs.MeasurementHarness, Protocol: bench.Protocol})
	table := c.a.ReadmeTable(2026)
	if !strings.Contains(table, "| [3](https://adventofcode.com/2026/day/3) | ★☆ | 1.6 µs | – |") ||
		!strings.Contains(table, "Times: the solve call alone") || strings.Contains(table, "†") {
		t.Fatalf("solve times:\n%s", table)
	}

	if err := c.a.Inputs.Accept(c.input, 2, testAnswer2, "", at); err != nil {
		t.Fatal(err)
	}
	store.AppendJSON(path, bench.LocalResult{Schema: bench.LocalSchema, At: at, Year: 2026, Day: 3, Part: 2, Input: c.input.ID, Personal: true,
		Verdict: runs.Correct, Bench: "canonical", Commit: "aaaa", Code: c.hash, WallNS: []int64{2_000_000, 2_100_000, 2_200_000}, Measurement: runs.MeasurementVersion, Protocol: bench.Protocol})
	table = c.a.ReadmeTable(2026)
	if !strings.Contains(table, "| ★★ | 1.6 µs | 2.1 ms † |") || !strings.Contains(table, "† the whole process") {
		t.Fatalf("mixed:\n%s", table)
	}
}

// The stats table shows a part's time by the rule every view follows
// (besttime.Part): the benchmark of the day's code as it is now, even when
// an old checkout was benchmarked after it; never other code's; with none,
// the current code's fastest correct dev run, marked ‡.
func TestReadmeTableCurrentCode(t *testing.T) {
	c := newCommitEnv(t)
	if c.hash == "" || c.a.DayCodeHash(2026, 3) != c.hash || c.a.RunCodeHasher(2026)(3) != c.hash {
		t.Fatalf("day hash %q, DayCodeHash %q, RunCodeHasher %q", c.hash, c.a.DayCodeHash(2026, 3), c.a.RunCodeHasher(2026)(3))
	}
	path := filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl")
	at := calendar.Unlock(2026, 3).Add(time.Hour)
	protocol := bench.Protocol
	add := func(at time.Time, commit, code string, wall int64, gate string, answers ...string) {
		store.AppendJSON(path, bench.LocalResult{Schema: bench.LocalSchema, At: at, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true,
			Verdict: runs.Correct, Bench: gate, Commit: commit, Code: code, WallNS: []int64{wall, wall, wall}, Measurement: runs.MeasurementVersion,
			Answers: answers, Protocol: protocol})
	}
	row := func(want string) string {
		t.Helper()
		table := c.a.ReadmeTable(2026)
		if !strings.Contains(table, "| ★☆ | "+want+" | – |") {
			t.Fatalf("want %s:\n%s", want, table)
		}
		return table
	}

	// Only other code's benchmarks (and one without a code hash): nothing.
	add(at, "aaaa", "", 5_000_000, "canonical")
	add(at.Add(time.Minute), "bbbb", "other-code", 4_000_000, "canonical")
	if table := row("–"); strings.Contains(table, "‡") {
		t.Fatalf("no dev run, no ‡:\n%s", table)
	}

	// A dev run of the code now (one of other code is faster), marked.
	c.run(800_000, "speed", "other-code", testAnswer)
	c.run(4_500_000, "speed", c.hash, testAnswer)
	if table := row("4.5 ms ‡"); !strings.Contains(table, "‡ no benchmark of this code yet: its fastest correct dev run") {
		t.Fatalf("dev run note:\n%s", table)
	}

	// The current code, then an old checkout benchmarked later.
	add(at.Add(2*time.Minute), "cccc", c.hash, 3_000_000, "canonical")
	if table := row("3.0 ms"); strings.Contains(table, "‡") {
		t.Fatalf("benchmarked, no ‡:\n%s", table)
	}
	add(at.Add(3*time.Minute), "dddd", "old-code", 2_000_000, "canonical")
	row("3.0 ms")

	// A nondeterministic benchmark of the code is skipped; a non-canonical
	// one counts, marked ≈.
	add(at.Add(4*time.Minute), "eeee", c.hash, 1_000_000, "canonical", testAnswer, "1")
	row("3.0 ms")
	add(at.Add(5*time.Minute), "ffff", c.hash, 2_500_000, "non-canonical: turbo on", testAnswer, testAnswer)
	if table := row("2.5 ms ≈"); !strings.Contains(table, "≈ measured on a machine that failed the benchmark gate") {
		t.Fatalf("≈ note:\n%s", table)
	}

	// A benchmark of an older protocol (no protocol recorded) counts,
	// marked °.
	protocol = 0
	add(at.Add(6*time.Minute), "gggg", c.hash, 1_500_000, "canonical", testAnswer, testAnswer)
	if table := row("1.5 ms °"); !strings.Contains(table, "° measured by an older benchmark method") {
		t.Fatalf("° note:\n%s", table)
	}
}
