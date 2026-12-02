package commit

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// A repo without commits: the skeleton (repo-level files and shared code)
// goes first, by itself, whatever the type; lib keeps its shared code.
func TestUnbornSkeletonFirst(t *testing.T) {
	f := facts("lib/grid.go", "d03/main.go", "go.mod", "aoc.toml")
	f.Unborn = true
	p := Build(f, Request{Day: 3, Part: 1})
	if got := subjects(p); got != "repo: initial skeleton | solution(d03:p1): Invented Puzzle 3" || !p.Ready() {
		t.Fatalf("skeleton: %s %v", got, p.Needs)
	}
	if got := paths(p.Commits[0]); got != "aoc.toml go.mod lib/grid.go" {
		t.Fatalf("skeleton files: %s", got)
	}
	if len(p.Others) != 0 || len(p.Choices) != 4 || !p.Choices[2].Repo || !p.Choices[0].Shared {
		t.Fatalf("others %+v choices %+v", p.Others, p.Choices)
	}
	// Unticked, a file stays out of the skeleton too.
	p = Build(f, Request{Day: 3, Part: 1, Exclude: []string{"go.mod"}})
	if got := paths(p.Commits[0]); got != "aoc.toml lib/grid.go" || p.Others[0].Why != "excluded" {
		t.Fatalf("excluded: %s %+v", got, p.Others)
	}
	p = Build(f, Request{Day: 3, Part: 1, Type: TypeLib, Note: "grid"})
	if got := subjects(p); got != "repo: initial skeleton | lib: grid" || paths(p.Commits[1]) != "lib/grid.go" {
		t.Fatalf("lib in an unborn repo: %s", got)
	}
	// repo itself: the skeleton, named so unless -m says otherwise.
	p = Build(f, Request{Day: 3, Part: 1, Type: TypeRepo})
	if got := subjects(p); got != "repo: initial skeleton" || paths(p.Commits[0]) != "aoc.toml go.mod lib/grid.go" || !p.Ready() {
		t.Fatalf("repo in an unborn repo: %s %v", got, p.Needs)
	}
}

// repo: the repo-level files alone, with the user's summary; suggested
// when nothing else changed.
func TestRepoType(t *testing.T) {
	f := facts("lib/grid.go", "d03/main.go", "go.mod", "README.md")
	p := Build(f, Request{Day: 3, Part: 1, Type: TypeRepo, Note: "go 1.25"})
	if got := subjects(p); got != "repo: go 1.25" || paths(p.Commits[0]) != "README.md go.mod" || !p.Ready() {
		t.Fatalf("repo: %s %v", got, p.Needs)
	}
	var others []string
	for _, o := range p.Others {
		others = append(others, o.Path+" "+o.Why)
	}
	if strings.Join(others, ",") != "d03/main.go day 3,lib/grid.go shared" || len(p.Choices) != 2 {
		t.Fatalf("others %v choices %+v", others, p.Choices)
	}
	if p = Build(f, Request{Day: 3, Part: 1, Type: TypeRepo}); p.Ready() || !strings.Contains(strings.Join(p.Needs, ";"), "a summary (-m)") {
		t.Fatalf("no summary: %v", p.Needs)
	}
	if p = Build(facts("d03/main.go"), Request{Day: 3, Part: 1, Type: TypeRepo, Note: "x"}); p.Ready() || !strings.Contains(p.Needs[0], "no repo-level files") {
		t.Fatalf("nothing: %v", p.Needs)
	}
	f = facts("go.mod")
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	if typ, why := Suggest(f, 3, 1, nil); typ != TypeRepo || why != "only repo-level files changed" {
		t.Fatalf("suggested %s (%s)", typ, why)
	}
}

// The catch-up: every accepted part without a solution commit, a commit
// per day in day order (both parts at once when neither was committed),
// the skeleton first in an unborn repo; warnings name their day.
func TestCatchUp(t *testing.T) {
	f := facts("go.mod", "lib/grid.go", "d01/main.go", "d02/main.go", "d03/main.go", "d04/main.go")
	f.Unborn = true
	f.Parts = nil
	parts := func(p1, p2 bool, c1 string) map[int]Part {
		return map[int]Part{1: {Part: 1, Accepted: p1, Committed: c1}, 2: {Part: 2, Accepted: p2}}
	}
	days := []DayFacts{
		{Day: 3, Title: "Three", Parts: parts(true, false, "")},
		{Day: 1, Title: "One", Parts: parts(true, true, "")},
		{Day: 2, Title: "Two", Parts: parts(true, true, "abc1234")},
		{Day: 4, Title: "Four", Parts: parts(false, false, "")},
	}
	p := CatchUp(f, days, Request{})
	want := "repo: initial skeleton | solution(d01): One | solution(d02:p2): Two | solution(d03:p1): Three"
	if got := subjects(p); got != want || !p.All || len(p.Days) != 3 {
		t.Fatalf("catch-up: %s %+v", got, p.Days)
	}
	if paths(p.Commits[0]) != "go.mod lib/grid.go" || paths(p.Commits[1]) != "d01/main.go" || paths(p.Commits[3]) != "d03/main.go" {
		t.Fatalf("files: %+v", p.Commits)
	}
	if len(p.Others) != 1 || p.Others[0].Path != "d04/main.go" || p.Others[0].Why != "day 4" {
		t.Fatalf("others: %+v", p.Others)
	}
	if !p.Ready() || len(p.Warnings) == 0 || p.Warnings[0].Text != "day 1 part 1: no benchmark and no correct speed run of this code: no Runtime" ||
		p.Warnings[2].Text != "day 2 part 2: no benchmark and no correct speed run of this code: no Runtime" || !p.NoBenchmark || p.Bench != "aoc bench 1" || p.BenchParts != nil {
		t.Fatalf("warnings: %+v %v", p.Warnings, p.Needs)
	}

	// Born: shared code goes first in a lib commit (asked for), the
	// repo-level files stay out; a missing title names its day.
	f.Unborn = false
	days[0].Title = ""
	p = CatchUp(f, days, Request{})
	if got := subjects(p); !strings.HasPrefix(got, "lib:  | solution(d01)") || p.Ready() ||
		!strings.Contains(p.Needs[0], "-lib") || !strings.Contains(strings.Join(p.Needs, ";"), "day 3: the puzzle's title") {
		t.Fatalf("born: %s %v", got, p.Needs)
	}
	if p = CatchUp(f, days, Request{Exclude: []string{"lib/grid.go"}}); strings.Contains(subjects(p), "lib") {
		t.Fatalf("lib unticked: %s", subjects(p))
	}
	// Nothing waiting: nothing to do.
	if p = CatchUp(facts("go.mod"), nil, Request{}); p.Ready() || !strings.Contains(p.Needs[0], "every accepted part") {
		t.Fatalf("nothing: %v", p.Needs)
	}
}

// The status from git: each part's solution commit, and "changed since"
// when the day's code (shared code included, other days and the README
// not) has changes.
func TestStatuses(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "d01/main.go", "package main\n")
	write(t, dir, "d02/main.go", "package main\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "solution(d01): One")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "solution(d02:p1): Two")
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := Git{Dir: dir}
	status := func() []DayStatus {
		st, err := g.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		hist, _ := g.History(context.Background())
		return Statuses(c, hist, st.Changes, 3)
	}
	s := status()
	if s[0].Committed(1) == "" || s[0].Committed(1) != s[0].Committed(2) || s[1].Committed(2) != "" || s[1].Mark(1) != "✓" || s[1].Mark(2) != "–" || s[2].Mark(1) != "–" || s[0].Changed {
		t.Fatalf("committed: %+v", s)
	}
	write(t, dir, "d02/main.go", "package main // changed\n")
	write(t, dir, "README.md", "# changed\n")
	if s = status(); s[0].Changed || !s[1].Changed || s[1].Mark(1) != "~" {
		t.Fatalf("day 2 changed: %+v", s)
	}
	write(t, dir, "lib/grid.go", "package lib // changed\n")
	if s = status(); !s[0].Changed || s[2].Changed {
		t.Fatalf("shared changed: %+v", s)
	}
	os.Remove(dir + "/lib/grid.go")
	if s = status(); !s[0].Changed {
		t.Fatalf("a deletion is a change: %+v", s)
	}
}

func paths(c Commit) string {
	var s []string
	for _, f := range c.Files {
		s = append(s, f.Path)
	}
	return strings.Join(s, " ")
}
