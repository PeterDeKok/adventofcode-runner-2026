package commit

import (
	"fmt"
	"strings"
	"testing"
)

// facts builds plan input by hand: paths with their areas ("lib/x" shared,
// "dNN/…" that day, anything else the repo's).
func facts(paths ...string) Facts {
	f := Facts{Year: 2026, Title: "Invented Puzzle 3", Runner: "aoc test", Areas: map[string]Area{},
		Parts: map[int]Part{1: {Part: 1, Accepted: true}, 2: {Part: 2, Accepted: true}}}
	for _, p := range paths {
		f.Changes = append(f.Changes, Change{Path: p, Worktree: true, Status: "modified"})
		a := Area{Shared: strings.HasPrefix(p, "lib/")}
		if len(p) > 3 && p[0] == 'd' && p[3] == '/' {
			a.Day = int(p[1]-'0')*10 + int(p[2]-'0')
		}
		f.Areas[p] = a
	}
	return f
}

func subjects(p Plan) string {
	var s []string
	for _, c := range p.Commits {
		s = append(s, c.Subject())
	}
	return strings.Join(s, " | ")
}

func codes(ws []Warning) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Code)
	}
	return strings.Join(s, ",")
}

// perf (the suggestion and the Speedup trailer) only compares benchmark
// medians: a dev run on either side gives neither, Runtime-Before stays
// (it is what git holds), and the plan says to bench first.
func TestPerfOnlyBenchmarkVsBenchmark(t *testing.T) {
	bench := func(ns int64) *Runtime {
		return &Runtime{NS: ns, Method: MethodBenchmark, Samples: 10, Gate: GateCanonical}
	}
	dev := func(ns int64) *Runtime { return &Runtime{NS: ns, Method: MethodFastest, Executor: "vm-dev", Run: 4} }
	solve := func(rt *Runtime) *Runtime { rt.Timing = TimingHarness; return rt }
	for _, tc := range []struct {
		name         string
		runtime      *Runtime
		beforeMethod string
		perf         bool
		hint         string // part of the plan's SpeedupHint ("" none)
	}{
		{"benchmark vs benchmark", bench(1000), MethodBenchmark, true, ""},
		{"solve-time benchmarks", solve(bench(1000)), MethodBenchmarkSolve, true, ""},
		{"a dev run now", dev(1000), MethodBenchmark, false, "bench first to get a Speedup"},
		{"a dev run before", bench(1000), MethodFastest, false, "the last committed Runtime (abc1234) is a dev run"},
		{"dev runs on both sides", dev(1000), MethodFastestSolve, false, "bench first to get a Speedup"},
		{"an old commit without a Runtime-Method", bench(1000), "", false, "the last committed Runtime (abc1234) is a dev run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := facts("d03/main.go")
			f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: tc.runtime, Before: dur(3200), BeforeCommit: "abc1234", BeforeMethod: tc.beforeMethod}
			typ, why := Suggest(f, 3, 1, nil)
			if (typ == TypePerf) != tc.perf {
				t.Fatalf("suggested %q (%s)", typ, why)
			}
			if !tc.perf && !strings.Contains(why, "only benchmark medians on both sides make a perf") {
				t.Fatalf("why: %s", why)
			}
			p := Build(f, Request{Day: 3, Part: 1, Type: TypePerf, Note: "a map"})
			if len(p.Commits) != 1 {
				t.Fatalf("plan: %+v", p)
			}
			ts := p.Commits[0].Trailers
			if value(ts, KeyRuntimeBefore) != "3.2µs" || (value(ts, KeySpeedup) == "3.2") != tc.perf || (value(ts, KeySpeedup) == "") == tc.perf {
				t.Fatalf("trailers: %+v", ts)
			}
			if (p.SpeedupHint == "") != (tc.hint == "") || !strings.Contains(p.SpeedupHint, tc.hint) {
				t.Fatalf("hint %q, want %q", p.SpeedupHint, tc.hint)
			}
			// Not faster: nothing to hint about, whatever the methods.
			f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: tc.runtime, Before: dur(500), BeforeCommit: "abc1234", BeforeMethod: tc.beforeMethod}
			if p := Build(f, Request{Day: 3, Part: 1, Type: TypeFix, Note: "x"}); p.SpeedupHint != "" {
				t.Fatalf("slower, hint %q", p.SpeedupHint)
			}
		})
	}
}

func TestSuggestion(t *testing.T) {
	committed := func(f Facts) Facts {
		for n, p := range f.Parts {
			p.Committed = "abc1234"
			f.Parts[n] = p
		}
		return f
	}
	f := facts("d03/main.go")
	if typ, why := Suggest(f, 3, 1, nil); typ != TypeSolution || !strings.Contains(why, "no solution commit") {
		t.Fatalf("new part: %s %s", typ, why)
	}
	f = committed(facts("d03/main.go"))
	p := f.Parts[1]
	p.Runtime, p.Before, p.BeforeMethod = &Runtime{NS: 1000, Method: MethodBenchmark}, dur(3200), MethodBenchmark
	f.Parts[1] = p
	if typ, why := Suggest(f, 3, 1, nil); typ != TypePerf || why != "faster than the last committed Runtime (3.2µs → 1µs)" {
		t.Fatalf("faster: %s %s", typ, why)
	}
	// No fallback: as fast is not faster, and nothing else says what it is.
	p.Runtime.NS = 3200
	f.Parts[1] = p
	if typ, why := Suggest(f, 3, 1, nil); typ != "" || why != "part 1 is committed (abc1234) and nothing tells what this change is" {
		t.Fatalf("not faster: %q %s", typ, why)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go", "d03/main.go", "d05/main.go")), 3, 1, nil); typ != TypeRefactor {
		t.Fatalf("shared and other days: %s", typ)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go")), 3, 1, nil); typ != TypeLib {
		t.Fatalf("shared only: %s", typ)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go", "d03/main.go")), 3, 1, nil); typ != "" {
		t.Fatalf("shared and the day: %s", typ)
	}
	// A part committed in a day commit (both parts at once) is committed:
	// solution is never suggested for it, whatever else holds.
	f = facts("lib/grid.go")
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	if typ, _ := Suggest(f, 3, 1, nil); typ != TypeLib {
		t.Fatalf("committed part, shared only: %s", typ)
	}
}

// Nothing suggested: no type is picked, no commit planned, and the plan
// asks for one; picking one plans it.
func TestNoTypeNoPlan(t *testing.T) {
	f := facts("d03/main.go")
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	p := Build(f, Request{Day: 3, Part: 1})
	if p.Type != "" || p.Suggested != "" || len(p.Commits) != 0 || p.Ready() || len(p.Needs) != 1 || !strings.Contains(p.Needs[0], "a type (-type)") {
		t.Fatalf("no type: %+v", p)
	}
	if len(p.Choices) != 1 || p.Choices[0].Path != "d03/main.go" {
		t.Fatalf("the files are still offered: %+v", p.Choices)
	}
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeFix, Note: "off by one"}); !p.Ready() || subjects(p) != "fix(d03:p1): off by one" {
		t.Fatalf("picked: %s %v", subjects(p), p.Needs)
	}
}

// lib first, then the part. Part 2 of a day whose parts were never
// committed is one commit for the whole day, `solution(d03)`, with all the
// day's files and each part's trailers under its prefix.
func TestOrderLibThenDay(t *testing.T) {
	f := facts("lib/grid.go", "d03/main.go", "d04/main.go", "go.mod")
	p := Build(f, Request{Day: 3, Part: 2, Lib: "grid: N", Note: "a note"})
	if got := subjects(p); got != "lib: grid: N | solution(d03): Invented Puzzle 3" {
		t.Fatalf("order: %s", got)
	}
	c := p.Commits
	if len(c[0].Files) != 1 || c[0].Files[0].Path != "lib/grid.go" || len(c[1].Files) != 1 || c[1].Files[0].Path != "d03/main.go" || c[1].Empty || c[1].Part != 0 {
		t.Fatalf("files: %+v", c)
	}
	if c[1].Body != "a note" {
		t.Fatalf("body: %q", c[1].Body)
	}
	if got := strings.Join(keys(c[1].Trailers), " "); got != "Runner" {
		t.Fatalf("nothing measured, so no part trailers: %s", got)
	}
	if !p.Ready() {
		t.Fatalf("needs %v refusals %v", p.Needs, p.Refusals)
	}
	if len(p.Others) != 2 || p.Others[0].Why != "day 4" || p.Others[1].Why != "repo" {
		t.Fatalf("others: %+v", p.Others)
	}
	// Part 1 asked: part 1 alone, even with part 2 accepted.
	if got := subjects(Build(f, Request{Day: 3, Part: 1, Lib: "grid: N"})); got != "lib: grid: N | solution(d03:p1): Invented Puzzle 3" {
		t.Fatalf("part 1: %s", got)
	}

	// Part 1 committed: part 2 alone. Shared code without a lib summary
	// is asked for; unticked, it stays out and nothing is asked.
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	p = Build(f, Request{Day: 3, Part: 2})
	if got := subjects(p); got != "lib:  | solution(d03:p2): Invented Puzzle 3" || p.Ready() || !strings.Contains(p.Needs[0], "-lib") {
		t.Fatalf("lib without summary: %s %v", got, p.Needs)
	}
	p = Build(f, Request{Day: 3, Part: 2, Exclude: []string{"lib/grid.go"}})
	if got := subjects(p); got != "solution(d03:p2): Invented Puzzle 3" || !p.Ready() {
		t.Fatalf("lib unticked: %s %v", got, p.Needs)
	}

	// refactor: every changed day in one commit, its scope the days.
	p = Build(f, Request{Day: 3, Part: 1, Type: TypeRefactor, Lib: "grid: N", Note: "use grid.N"})
	if got := subjects(p); got != "lib: grid: N | refactor(d03,d04): use grid.N" || len(p.Commits[1].Files) != 2 {
		t.Fatalf("refactor: %s %+v", got, p.Commits)
	}
	// lib alone: -m is its summary, the days' changes stay out.
	p = Build(f, Request{Day: 3, Part: 1, Type: TypeLib, Note: "grid: N"})
	if got := subjects(p); got != "lib: grid: N" || len(p.Others) != 3 {
		t.Fatalf("lib: %s %+v", got, p.Others)
	}
	// The user's types need a summary; with nothing changed, nothing to do.
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeDraw, Lib: "x"}); p.Ready() || !strings.Contains(strings.Join(p.Needs, ";"), "a summary (-m)") {
		t.Fatalf("draw without summary: %v", p.Needs)
	}
	if p = Build(facts("d04/main.go"), Request{Day: 3, Part: 1, Type: TypeFix, Note: "x"}); p.Ready() || !strings.Contains(p.Needs[0], "nothing changed in day 3") {
		t.Fatalf("nothing to fix: %v", p.Needs)
	}
	// A solution needs the title from the stored page.
	f = facts("d03/main.go")
	f.Title = ""
	if p = Build(f, Request{Day: 3, Part: 1}); p.Ready() || !strings.Contains(p.Needs[0], "aoc fetch 3") {
		t.Fatalf("no title: %v", p.Needs)
	}
}

func TestWarnings(t *testing.T) {
	f := facts("d03/main.go")
	f.Parts[1] = Part{Part: 1, Accepted: false}
	p := Build(f, Request{Day: 3, Part: 1})
	if got := codes(p.Warnings); got != "not_accepted,no_benchmark" || !p.NoBenchmark || p.Bench != "aoc bench 3 -p 1" {
		t.Fatalf("unaccepted, no runtime: %s %v %q", got, p.NoBenchmark, p.Bench)
	}
	f.Parts[1] = Part{Part: 1, Accepted: true, CodeRun: "the code changed since run #4 gave the accepted answer",
		Runtime: &Runtime{NS: 5, Method: MethodFastest}, Differs: "#4 7291, #6 7290"}
	p = Build(f, Request{Day: 3, Part: 1, Solution: "fast"})
	if got := codes(p.Warnings); got != "code_changed,no_benchmark,nondeterministic" || p.Bench != "aoc bench 3 -p 1 -s fast" {
		t.Fatalf("changed, fastest run, differs: %s %q", got, p.Bench)
	}
	f.Parts[1] = Part{Part: 1, Accepted: true, Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}
	if p = Build(f, Request{Day: 3, Part: 1}); len(p.Warnings) != 0 || p.NoBenchmark {
		t.Fatalf("clean: %+v", p.Warnings)
	}
	// draw carries no runtime, so a missing benchmark is not its business.
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc"}
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeDraw, Note: "x"}); len(p.Warnings) != 0 {
		t.Fatalf("draw: %+v", p.Warnings)
	}
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeSolution}); codes(p.Warnings) != "already_committed,no_benchmark" ||
		p.Warnings[0].Text != "part 1 already has a solution commit (abc): this is probably a fix, perf, refactor, draw or measure" {
		t.Fatalf("solution again: %+v", p.Warnings)
	}
	// One commit for the day: each part's warnings, named by part; a part
	// not accepted has no trailers, so no Runtime to miss.
	f.Parts[1] = Part{Part: 1, Accepted: true, Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}
	f.Parts[2] = Part{Part: 2, Accepted: false}
	p = Build(f, Request{Day: 3, Part: 2})
	if len(p.Warnings) != 1 || p.Warnings[0].Text != "part 2 is not accepted yet" || p.NoBenchmark {
		t.Fatalf("day commit: %+v", p.Warnings)
	}
	f.Parts[2] = Part{Part: 2, Accepted: true, Differs: "#4 1, #5 2"}
	p = Build(f, Request{Day: 3, Part: 2})
	if codes(p.Warnings) != "no_benchmark,nondeterministic" || p.Warnings[1].Text != "part 2: this code gave different answers on your input (#4 1, #5 2)" || p.Bench != "aoc bench 3 -p 2" {
		t.Fatalf("day commit, part 2 accepted: %+v %q", p.Warnings, p.Bench)
	}
	if got := p.Unacknowledged([]string{WarnNoBenchmark, WarnNondeterministic}); len(got) != 0 {
		t.Fatalf("acknowledged: %+v", got)
	}
}

// BenchParts are exactly the parts the commits carry a Runtime of that is
// not a benchmark of this code, and Bench benchmarks all of them.
func TestBenchParts(t *testing.T) {
	benched := &Runtime{NS: 5, Method: MethodBenchmark}
	fastest := &Runtime{NS: 5, Method: MethodFastest}
	cases := []struct {
		name   string
		p1, p2 *Runtime
		req    Request
		parts  string
		bench  string
	}{
		{"day commit, both missing", nil, fastest, Request{Day: 3, Part: 2}, "[1 2]", "aoc bench 3"},
		{"day commit, both missing, a solution", nil, nil, Request{Day: 3, Part: 2, Solution: "fast"}, "[1 2]", "aoc bench 3 -s fast"},
		{"day commit, only part 1 missing", fastest, benched, Request{Day: 3, Part: 2}, "[1]", "aoc bench 3 -p 1"},
		{"day commit, only part 2 missing", benched, nil, Request{Day: 3, Part: 2}, "[2]", "aoc bench 3 -p 2"},
		{"day commit, none missing", benched, benched, Request{Day: 3, Part: 2}, "[]", ""},
		// A part commit carries its own part's Runtime only.
		{"part 2 commit, only part 1 missing", fastest, benched, Request{Day: 3, Part: 2, Type: TypeSolution}, "[]", ""},
		{"part 1 commit, part 1 missing", nil, nil, Request{Day: 3, Part: 1}, "[1]", "aoc bench 3 -p 1"},
	}
	for _, c := range cases {
		f := facts("d03/main.go")
		f.Parts[1] = Part{Part: 1, Accepted: true, Runtime: c.p1}
		f.Parts[2] = Part{Part: 2, Accepted: true, Runtime: c.p2}
		if strings.HasPrefix(c.name, "part 2 commit") {
			f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: c.p1}
		}
		p := Build(f, c.req)
		if fmt.Sprint(p.BenchParts) != c.parts || p.Bench != c.bench || p.NoBenchmark != (c.bench != "") {
			t.Errorf("%s: parts %v bench %q no_benchmark %v", c.name, p.BenchParts, p.Bench, p.NoBenchmark)
		}
	}
	if got := BenchOf(nil) + " | " + BenchOf([]int{1}) + " | " + BenchOf([]int{1, 2}); got != "this code | part 1's code | parts 1 and 2's code" {
		t.Fatalf("BenchOf: %s", got)
	}
}

// measure: an empty commit of one part's numbers, the title as subject,
// no files (every change is listed as not included, nothing staged is in
// the way), never suggested.
func TestMeasure(t *testing.T) {
	f := facts("lib/grid.go", "d03/main.go", "go.mod")
	f.Changes[1].Staged = true
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: &Runtime{NS: 2_500_000, Method: MethodBenchmark, Samples: 10, Gate: GateNon}, Official: dur(3 * 3600e9), Wrong: 1}
	p := Build(f, Request{Day: 3, Part: 1, Type: TypeMeasure, Solution: "fast", Note: "recorded late"})
	if p.Suggested == TypeMeasure || !p.Ready() || subjects(p) != "measure(d03:p1): Invented Puzzle 3" {
		t.Fatalf("measure: %s %v %v", subjects(p), p.Needs, p.Refusals)
	}
	c := p.Commits[0]
	if !c.Empty || len(c.Files) != 0 || c.Body != "recorded late" || len(p.Choices) != 0 {
		t.Fatalf("measure commit: %+v", c)
	}
	if got := strings.Join(keys(c.Trailers), " "); got != "Runtime Runtime-Method Runtime-Samples Runtime-Gate Solve-Time Wrong-Answers Solution" {
		t.Fatalf("measure trailers: %s", got)
	}
	var others []string
	for _, o := range p.Others {
		others = append(others, o.Path+" "+o.Why)
	}
	if strings.Join(others, ",") != "d03/main.go day 3,go.mod repo,lib/grid.go shared" {
		t.Fatalf("others: %v", others)
	}
	// Nothing to record: it needs something.
	f.Parts[2] = Part{Part: 2, Accepted: true}
	if p = Build(f, Request{Day: 3, Part: 2, Type: TypeMeasure}); p.Ready() || !strings.Contains(strings.Join(p.Needs, ";"), "something to record") {
		t.Fatalf("nothing to record: %v", p.Needs)
	}
}

// The fingerprint follows the commits: another file, another message.
func TestFingerprint(t *testing.T) {
	a := Build(facts("d03/main.go"), Request{Day: 3, Part: 1})
	b := Build(facts("d03/main.go"), Request{Day: 3, Part: 1})
	c := Build(facts("d03/main.go", "d03/x.go"), Request{Day: 3, Part: 1})
	d := Build(facts("d03/main.go"), Request{Day: 3, Part: 1, Note: "body"})
	if a.Fingerprint != b.Fingerprint || a.Fingerprint == c.Fingerprint || a.Fingerprint == d.Fingerprint {
		t.Fatal(a.Fingerprint, b.Fingerprint, c.Fingerprint, d.Fingerprint)
	}
}

func TestScan(t *testing.T) {
	input := Secret{Kind: "your input for day 3", Value: []byte("19,4,22,7\r\n3,3,1,90\r\n17,2,2,40\r\n33,8,6,12\r\n")}
	short := Secret{Kind: "your input for day 4", Value: []byte("yzbqklnj\n")}
	p1 := Secret{Kind: "your accepted answer to day 3 part 1", Value: []byte("1234")}
	tiny := Secret{Kind: "your accepted answer to day 3 part 2", Value: []byte("42")}
	all := []Secret{input, short, p1, tiny}
	for _, c := range []struct {
		name, content, want string
	}{
		{"a copy of the input, other line endings and no final newline", "x\n19,4,22,7\n3,3,1,90\n17,2,2,40\n33,8,6,12", "f:2 contains your input for day 3"},
		{"the input in a raw string", "const in = `19,4,22,7\n3,3,1,90\n17,2,2,40\n33,8,6,12\n`", "f:1 contains your input for day 3"},
		{"part of the input is not the input", "19,4,22,7\n3,3,1,90\n", ""},
		{"a short input as a token", `key := "yzbqklnj"`, "f:1 contains your input for day 4"},
		{"inside a longer word it is not", "xyzbqklnjx", ""},
		{"the answer as a token", "if got != 1234 {", "f:1 contains your accepted answer to day 3 part 1"},
		{"the answer at the end of a line", "want:\n\t1234\n", "f:2 contains your accepted answer to day 3 part 1"},
		{"not inside a longer number", "x := 51234 + 12345", ""},
		{"not inside an identifier", "var v1234 = x1234_", ""},
		{"a short answer is never looked for", "return 42", ""},
	} {
		var got []string
		for _, f := range ScanContent("f", []byte(c.content), all) {
			// Only a long input found as it is refuses; tokens warn.
			if f.Verbatim != (f.Kind == input.Kind) {
				t.Errorf("%s: %s verbatim %v", c.name, f.Kind, f.Verbatim)
			}
			got = append(got, f.String())
		}
		if strings.Join(got, ";") != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		for _, g := range got {
			if strings.Contains(g, "1234") || strings.Contains(g, "yzbq") || strings.Contains(g, "19,4") {
				t.Errorf("%s: the refusal prints the secret: %s", c.name, g)
			}
		}
	}
}
