package commit

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func dur(d time.Duration) *time.Duration { return &d }

func full() Part {
	return Part{
		Part: 1, Runtime: &Runtime{NS: 1320412, Method: MethodBenchmark, Samples: 10, Gate: GateNon, PeakRSS: 7340032},
		Official: dur(26*time.Hour + 3*time.Second), Yours: dur(12*time.Minute + 34*time.Second + 500*time.Millisecond),
		Wrong: 2, Language: "go", Accepted: true,
	}
}

func keys(ts []Trailer) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Key)
	}
	return out
}

func value(ts []Trailer, k string) string {
	for _, t := range ts {
		if t.Key == k {
			return t.Value
		}
	}
	return ""
}

// The solution commit carries every trailer whose data exists, in a fixed
// order, with machine-readable values: durations exact in Go's syntax (no
// >24h shortening), integers for counts and bytes.
func TestSolutionTrailers(t *testing.T) {
	ts := Trailers(TypeSolution, full(), "aoc 61984d0")
	want := "Runtime Runtime-Method Runtime-Samples Runtime-Gate Peak-Memory Solve-Time Solve-Time-Mine Wrong-Answers Language Runner"
	if got := strings.Join(keys(ts), " "); got != want {
		t.Fatalf("keys:\n got %s\nwant %s", got, want)
	}
	if v := value(ts, KeyRuntime); v != "1.320412ms" {
		t.Fatalf("Runtime %q", v)
	}
	if d, err := time.ParseDuration(value(ts, KeySolveTime)); err != nil || d != 26*time.Hour+3*time.Second {
		t.Fatalf("Solve-Time %q: not the real value", value(ts, KeySolveTime))
	}
	if d, err := time.ParseDuration(value(ts, KeySolveTimeMine)); err != nil || d != 12*time.Minute+34*time.Second+500*time.Millisecond {
		t.Fatalf("Solve-Time-Mine %q", value(ts, KeySolveTimeMine))
	}
	for _, k := range []string{KeyRuntimeSamples, KeyPeakMemory, KeyWrongAnswers} {
		if _, err := strconv.ParseInt(value(ts, k), 10, 64); err != nil {
			t.Fatalf("%s %q is not an integer", k, value(ts, k))
		}
	}

	// Each one absent without its data; Wrong-Answers only above 0;
	// Solution only when not main; a fastest run names its executor and
	// has neither samples nor gate.
	p := Part{Part: 2, Solution: "fast", Runtime: &Runtime{NS: 900, Method: MethodFastest, Executor: "vm-dev"}}
	ts = Trailers(TypeSolution, p, "")
	if got := strings.Join(keys(ts), " "); got != "Runtime Runtime-Method Runtime-Executor Solution" {
		t.Fatalf("sparse keys: %s", got)
	}
	if got := Trailers(TypeSolution, Part{Part: 1, Solution: "main"}, "aoc x"); strings.Join(keys(got), " ") != "Runner" {
		t.Fatalf("nothing known: %v", got)
	}
}

func TestTrailersPerType(t *testing.T) {
	p := full()
	p.Before = dur(4225318 * time.Nanosecond)
	if got := strings.Join(keys(Trailers(TypeFix, p, "aoc x")), " "); got != "Runtime Runtime-Method Runtime-Samples Runtime-Gate Peak-Memory" {
		t.Fatalf("fix: %s", got)
	}
	perf := Trailers(TypePerf, p, "aoc x")
	if got := strings.Join(keys(perf), " "); got != "Runtime Runtime-Method Runtime-Samples Runtime-Gate Peak-Memory Runtime-Before Speedup" {
		t.Fatalf("perf: %s", got)
	}
	if value(perf, KeyRuntimeBefore) != "4.225318ms" || value(perf, KeySpeedup) != "3.2" {
		t.Fatalf("perf values: %v", perf)
	}
	for _, typ := range []string{TypeLib, TypeRefactor, TypeDraw} {
		if ts := Trailers(typ, p, "aoc x"); len(ts) != 0 {
			t.Fatalf("%s carries trailers: %v", typ, ts)
		}
	}
	// No runtime: fix and perf have nothing to say.
	if ts := Trailers(TypePerf, Part{Part: 1, Before: dur(time.Second)}, "aoc x"); len(ts) != 0 {
		t.Fatalf("perf without a runtime: %v", ts)
	}
	for in, want := range map[[2]time.Duration]string{
		{4225318, 1320412}: "3.2", {104, 100}: "1.04", {1235, 100}: "12.35", {100, 100}: "1",
	} {
		if got := Speedup(in[0], in[1]); got != want {
			t.Errorf("Speedup(%v, %v) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// git itself reads the trailers back: the block is the message's last
// paragraph, one `Key: value` per line, a body (the note) before it.
func TestMessageTrailersParseWithGit(t *testing.T) {
	isolate(t)
	c := Commit{Type: TypeSolution, Scope: PartScope(3, 1), Summary: "Invented Puzzle 3", Body: "First try was a BFS.\n\nThen: memoised.",
		Trailers: Trailers(TypeSolution, full(), "aoc 61984d0")}
	msg := c.Message()
	if !strings.HasPrefix(msg, "solution(d03:p1): Invented Puzzle 3\n\nFirst try was a BFS.\n\nThen: memoised.\n\nRuntime: 1.320412ms\n") {
		t.Fatalf("message:\n%s", msg)
	}
	cmd := exec.Command("git", "interpret-trailers", "--parse")
	cmd.Stdin = strings.NewReader(msg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, tr := range c.Trailers {
		want = append(want, tr.Key+": "+tr.Value)
	}
	if strings.TrimSpace(string(out)) != strings.Join(want, "\n") {
		t.Fatalf("git read:\n%s\nwant:\n%s", out, strings.Join(want, "\n"))
	}

	lib := Commit{Type: TypeLib, Summary: "grid: neighbours with diagonals"}
	if lib.Message() != "lib: grid: neighbours with diagonals\n" {
		t.Fatalf("lib message %q", lib.Message())
	}
	if s := (Commit{Type: TypeRefactor, Scope: DaysScope([]int{3, 5, 12}), Summary: "use grid.Neighbours"}).Subject(); s != "refactor(d03,d05,d12): use grid.Neighbours" {
		t.Fatalf("refactor subject %q", s)
	}
}
