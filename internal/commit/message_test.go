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
	p.Before, p.BeforeMethod = dur(4225318*time.Nanosecond), MethodBenchmark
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
	// A dev run on either side: Runtime-Before, but no Speedup.
	dev := p
	dev.BeforeMethod = MethodFastest
	if got := strings.Join(keys(Trailers(TypePerf, dev, "aoc x")), " "); got != "Runtime Runtime-Method Runtime-Samples Runtime-Gate Peak-Memory Runtime-Before" {
		t.Fatalf("perf after a dev run: %s", got)
	}
	dev = p
	dev.Runtime = &Runtime{NS: 1320412, Method: MethodFastest, Executor: "vm-dev"}
	if got := strings.Join(keys(Trailers(TypePerf, dev, "aoc x")), " "); got != "Runtime Runtime-Method Runtime-Executor Runtime-Before" {
		t.Fatalf("perf of a dev run: %s", got)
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

// gitTrailers is what `git interpret-trailers --parse` reads from a message.
func gitTrailers(t *testing.T, msg string) string {
	t.Helper()
	cmd := exec.Command("git", "interpret-trailers", "--parse")
	cmd.Stdin = strings.NewReader(msg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// Both parts in one commit: each part's own trailers under its prefix,
// part 1 first, only for an accepted part; Language, Solution and Runner
// once, plain. git reads every one of them back.
func TestDayTrailers(t *testing.T) {
	isolate(t)
	p1, p2 := full(), full()
	p1.Solution, p2.Solution = "fast", "fast"
	p2.Part, p2.Wrong = 2, 0
	p2.Runtime = &Runtime{NS: 2_000_000, Method: MethodFastest, Executor: "vm-dev", PeakRSS: 4096}
	c := Commit{Type: TypeSolution, Scope: DayScope(3), Summary: "Invented Puzzle 3", Trailers: DayTrailers([]Part{p1, p2}, "aoc 61984d0")}
	want := "solution(d03): Invented Puzzle 3\n\n" +
		"P1-Runtime: 1.320412ms\nP1-Runtime-Method: benchmark-median\nP1-Runtime-Samples: 10\nP1-Runtime-Gate: non-canonical\nP1-Peak-Memory: 7340032\n" +
		"P1-Solve-Time: 26h0m3s\nP1-Solve-Time-Mine: 12m34.5s\nP1-Wrong-Answers: 2\n" +
		"P2-Runtime: 2ms\nP2-Runtime-Method: fastest-run\nP2-Runtime-Executor: vm-dev\nP2-Peak-Memory: 4096\n" +
		"P2-Solve-Time: 26h0m3s\nP2-Solve-Time-Mine: 12m34.5s\n" +
		"Language: go\nSolution: fast\nRunner: aoc 61984d0\n"
	if c.Message() != want {
		t.Fatalf("message:\n%s\nwant:\n%s", c.Message(), want)
	}
	if got := gitTrailers(t, c.Message()); got+"\n" != strings.SplitN(want, "\n\n", 2)[1] {
		t.Fatalf("git read:\n%s", got)
	}
	// Part 2 not accepted: none of its trailers.
	p2.Accepted = false
	if got := strings.Join(keys(DayTrailers([]Part{p1, p2}, "")), " "); strings.Contains(got, "P2-") || !strings.HasPrefix(got, "P1-Runtime ") || !strings.HasSuffix(got, "Language Solution") {
		t.Fatalf("part 2 not accepted: %s", got)
	}
}

// measure: the part's own trailers, plain (its scope is the part), and the
// Solution they belong to; nothing part-independent, nothing about history.
func TestMeasureTrailers(t *testing.T) {
	isolate(t)
	p := full()
	p.Before = dur(time.Second)
	c := Commit{Type: TypeMeasure, Scope: PartScope(3, 1), Summary: "Invented Puzzle 3", Trailers: Trailers(TypeMeasure, p, "aoc x")}
	want := "Runtime: 1.320412ms\nRuntime-Method: benchmark-median\nRuntime-Samples: 10\nRuntime-Gate: non-canonical\nPeak-Memory: 7340032\nSolve-Time: 26h0m3s\nSolve-Time-Mine: 12m34.5s\nWrong-Answers: 2"
	if got := gitTrailers(t, c.Message()); got != want {
		t.Fatalf("git read:\n%s\nwant:\n%s", got, want)
	}
	if ts := Trailers(TypeMeasure, Part{Part: 1, Solution: "fast", Language: "go"}, "aoc x"); len(ts) != 0 {
		t.Fatalf("nothing measured: %v", ts)
	}
}
