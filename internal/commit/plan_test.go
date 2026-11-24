package commit

import (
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
	p.Runtime, p.Before = &Runtime{NS: 1000, Method: MethodBenchmark}, dur(3200)
	f.Parts[1] = p
	if typ, why := Suggest(f, 3, 1, nil); typ != TypePerf || why != "faster than the last committed Runtime (3.2µs → 1µs)" {
		t.Fatalf("faster: %s %s", typ, why)
	}
	p.Runtime.NS = 3200 // as fast, not faster
	f.Parts[1] = p
	if typ, _ := Suggest(f, 3, 1, nil); typ != TypeFix {
		t.Fatalf("not faster: %s", typ)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go", "d03/main.go", "d05/main.go")), 3, 1, nil); typ != TypeRefactor {
		t.Fatalf("shared and other days: %s", typ)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go")), 3, 1, nil); typ != TypeLib {
		t.Fatalf("shared only: %s", typ)
	}
	if typ, _ := Suggest(committed(facts("lib/grid.go", "d03/main.go")), 3, 1, nil); typ != TypeFix {
		t.Fatalf("shared and the day: %s", typ)
	}
}

// lib first, then part 1, then part 2: committing part 2 of a day whose
// part 1 was never committed makes both, back to back, the second without
// files of its own (they are in the first).
func TestOrderLibPart1Part2(t *testing.T) {
	f := facts("lib/grid.go", "d03/main.go", "d04/main.go", "go.mod")
	p := Build(f, Request{Day: 3, Part: 2, Lib: "grid: N", Note: "a note"})
	if got := subjects(p); got != "lib: grid: N | solution(d03:p1): Invented Puzzle 3 | solution(d03:p2): Invented Puzzle 3" {
		t.Fatalf("order: %s", got)
	}
	c := p.Commits
	if len(c[0].Files) != 1 || c[0].Files[0].Path != "lib/grid.go" || len(c[1].Files) != 1 || c[1].Files[0].Path != "d03/main.go" || !c[2].Empty {
		t.Fatalf("files: %+v", c)
	}
	// The note is the body of the part asked for.
	if c[1].Body != "" || c[2].Body != "a note" {
		t.Fatalf("bodies: %q %q", c[1].Body, c[2].Body)
	}
	if !p.Ready() {
		t.Fatalf("needs %v refusals %v", p.Needs, p.Refusals)
	}
	if len(p.Others) != 2 || p.Others[0].Why != "day 4" || p.Others[1].Why != "repo" {
		t.Fatalf("others: %+v", p.Others)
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
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeSolution}); codes(p.Warnings) != "already_committed,no_benchmark" {
		t.Fatalf("solution again: %s", codes(p.Warnings))
	}
	// Back to back: each part's warnings, named by part.
	f.Parts[1] = Part{Part: 1, Accepted: true, Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}
	f.Parts[2] = Part{Part: 2, Accepted: false, Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}
	p = Build(f, Request{Day: 3, Part: 2})
	if len(p.Warnings) != 1 || p.Warnings[0].Text != "part 2: part 2 is not accepted yet" {
		t.Fatalf("back to back: %+v", p.Warnings)
	}
	if got := p.Unacknowledged([]string{WarnNotAccepted}); len(got) != 0 {
		t.Fatalf("acknowledged: %+v", got)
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
