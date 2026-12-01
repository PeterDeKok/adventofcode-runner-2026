package commit

import (
	"context"
	"strings"
	"testing"
)

// An invented stats section: the markers around a made-up table.
func section(rows string) string {
	return StatsStart + "\n| Day | Stars |\n" + rows + StatsEnd
}

// What counts as a change of the stats section alone, and what does not.
func TestStatsOnly(t *testing.T) {
	old, now := section("| 1 | ★☆ |\n"), section("| 1 | ★★ |\n")
	intro := "# Invented 2026\n\nSome words of my own.\n"
	withOld, err := SpliceStats(intro, old)
	if err != nil {
		t.Fatal(err)
	}
	withNow, err := SpliceStats(withOld, now)
	if err != nil || withNow != strings.Replace(withOld, old, now, 1) {
		t.Fatalf("splice: %q %v", withNow, err)
	}
	if withOld != intro+"\n"+StatsHeading+"\n\n"+old+"\n" {
		t.Fatalf("first splice appends under the heading: %q", withOld)
	}
	for _, c := range []struct {
		name       string
		head, work string
		want       bool
	}{
		{"the table changed", withOld, withNow, true},
		{"the section appended the first time", intro, withOld, true},
		{"the section appended to a README without a final newline", "# Invented", "# Invented\n\n" + StatsHeading + "\n\n" + now + "\n", true},
		{"nothing changed", withNow, withNow, false},
		{"own words changed above", withOld, strings.Replace(withNow, "my own", "mine", 1), false},
		{"own words added below", withOld, withNow + "More.\n", false},
		{"appended with own words too", intro, strings.Replace(withOld, "Some", "A few", 1), false},
		{"appended under another heading", intro, intro + "\n## Times\n\n" + now + "\n", false},
		{"appended somewhere else", intro, now + "\n" + intro, false},
		{"the section removed", withOld, intro, false},
		{"no end marker", withOld, strings.Replace(withNow, StatsEnd, "", 1), false},
		{"HEAD's section has no end marker", strings.Replace(withOld, StatsEnd, "", 1), withNow, false},
		{"no markers at all", intro, intro + "more\n", false},
	} {
		if got := StatsOnly(c.head, c.work); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if _, err := SpliceStats(strings.Replace(withOld, StatsEnd, "", 1), now); err == nil {
		t.Error("splice into a section without its end marker")
	}
}

// statsFacts are facts with the README changed in its stats section only.
func statsFacts(paths ...string) Facts {
	f := facts(append(paths, "README.md")...)
	f.Stats = "README.md"
	return f
}

func others(p Plan) string {
	var s []string
	for _, o := range p.Others {
		s = append(s, o.Path+" "+o.Why)
	}
	return strings.Join(s, ",")
}

// A README whose only change is the stats table rides along in a
// solution commit: after the day's files, ticked, in the fingerprint.
func TestStatsRideSolution(t *testing.T) {
	f := statsFacts("d03/main.go", "go.mod")
	p := Build(f, Request{Day: 3, Part: 1})
	if !p.Ready() || subjects(p) != "solution(d03:p1): Invented Puzzle 3" || paths(p.Commits[0]) != "d03/main.go README.md" {
		t.Fatalf("solution: %s %s %v", subjects(p), paths(p.Commits[0]), p.Needs)
	}
	if others(p) != "go.mod repo" {
		t.Fatalf("others: %s", others(p))
	}
	var ch *Choice
	for i := range p.Choices {
		if p.Choices[i].Path == "README.md" {
			ch = &p.Choices[i]
		}
	}
	if len(p.Choices) != 2 || ch == nil || !ch.Stats || !ch.Repo || ch.Excluded {
		t.Fatalf("choices: %+v", p.Choices)
	}
	// Both parts in one day commit: the README too.
	if p = Build(f, Request{Day: 3, Part: 2}); subjects(p) != "solution(d03): Invented Puzzle 3" || paths(p.Commits[0]) != "d03/main.go README.md" {
		t.Fatalf("day commit: %s %s", subjects(p), paths(p.Commits[0]))
	}
	// Only the README changed: the solution is not empty, it has the table.
	if p = Build(statsFacts(), Request{Day: 3, Part: 1}); paths(p.Commits[0]) != "README.md" || p.Commits[0].Empty {
		t.Fatalf("README alone: %+v", p.Commits[0])
	}

	// Unticked: it stays out, as excluded, still offered, and the plan is
	// another plan.
	q := Build(f, Request{Day: 3, Part: 1, Exclude: []string{"README.md"}})
	if paths(q.Commits[0]) != "d03/main.go" || others(q) != "README.md excluded,go.mod repo" || q.Fingerprint == p.Fingerprint {
		t.Fatalf("excluded: %s %s", paths(q.Commits[0]), others(q))
	}
	if all := Build(f, Request{Day: 3, Part: 1}); all.Fingerprint == q.Fingerprint {
		t.Fatal("the fingerprint does not see the README")
	}
	found := false
	for _, c := range q.Choices {
		found = found || c.Path == "README.md" && c.Excluded && c.Stats
	}
	if !found {
		t.Fatalf("excluded choice: %+v", q.Choices)
	}
}

// measure takes the README too: its one file, so not empty, and the only
// tick; the day's code still stays out.
func TestStatsRideMeasure(t *testing.T) {
	f := statsFacts("d03/main.go")
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: &Runtime{NS: 2_500_000, Method: MethodBenchmark, Samples: 10, Gate: GateNon}}
	p := Build(f, Request{Day: 3, Part: 1, Type: TypeMeasure})
	c := p.Commits[0]
	if !p.Ready() || paths(c) != "README.md" || c.Empty || len(p.Choices) != 1 || !p.Choices[0].Stats || others(p) != "d03/main.go day 3" {
		t.Fatalf("measure: %+v choices %+v others %s", c, p.Choices, others(p))
	}
	p = Build(f, Request{Day: 3, Part: 1, Type: TypeMeasure, Exclude: []string{"README.md"}})
	if c = p.Commits[0]; len(c.Files) != 0 || !c.Empty || !p.Choices[0].Excluded || others(p) != "README.md excluded,d03/main.go day 3" {
		t.Fatalf("measure, README unticked: %+v %s", c, others(p))
	}
}

// The types that record numbers take it (fix and perf as well); the ones
// that do not leave it for a repo commit, which takes it as ever.
func TestStatsRideTypes(t *testing.T) {
	f := statsFacts("lib/grid.go", "d03/main.go", "d04/main.go")
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	for _, c := range []struct {
		typ  string
		want bool
	}{{TypeFix, true}, {TypePerf, true}, {TypeRefactor, false}, {TypeLib, false}, {TypeDraw, false}} {
		p := Build(f, Request{Day: 3, Part: 1, Type: c.typ, Note: "x", Lib: "y"})
		last := p.Commits[len(p.Commits)-1]
		if got := strings.Contains(paths(last), "README.md"); got != c.want {
			t.Errorf("%s: README taken %v (%s)", c.typ, got, paths(last))
		}
		if !c.want && !strings.Contains(others(p), "README.md repo") {
			t.Errorf("%s: others %s", c.typ, others(p))
		}
	}
	p := Build(f, Request{Day: 3, Part: 1, Type: TypeRepo, Note: "z"})
	if paths(p.Commits[0]) != "README.md" {
		t.Fatalf("repo: %s", paths(p.Commits[0]))
	}
}

// The owner's own edits outside the markers (no Stats): the README stays
// out of a solution commit, exactly as before, and is not offered.
func TestStatsOwnEditsStayOut(t *testing.T) {
	f := facts("d03/main.go", "README.md")
	for _, typ := range []string{TypeSolution, TypeMeasure} {
		ff := f
		ff.Parts = map[int]Part{1: {Part: 1, Accepted: true, Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}, 2: {Part: 2}}
		p := Build(ff, Request{Day: 3, Part: 1, Type: typ})
		if strings.Contains(paths(p.Commits[0]), "README.md") || !strings.Contains(others(p), "README.md repo") {
			t.Fatalf("%s: %s %s", typ, paths(p.Commits[0]), others(p))
		}
		for _, c := range p.Choices {
			if c.Path == "README.md" {
				t.Fatalf("%s: offered %+v", typ, c)
			}
		}
	}
}

// The catch-up: the README goes with the newest day's commit, the last
// one made, and only there; unticked, it stays out.
func TestStatsCatchUp(t *testing.T) {
	f := statsFacts("d01/main.go", "d03/main.go", "go.mod")
	f.Parts = nil
	parts := map[int]Part{1: {Part: 1, Accepted: true}, 2: {Part: 2, Accepted: true}}
	days := []DayFacts{{Day: 3, Title: "Three", Parts: parts}, {Day: 1, Title: "One", Parts: parts}, {Day: 4, Title: "Four", Parts: map[int]Part{}}}
	p := CatchUp(f, days, Request{})
	if subjects(p) != "solution(d01): One | solution(d03): Three" || paths(p.Commits[0]) != "d01/main.go" || paths(p.Commits[1]) != "d03/main.go README.md" {
		t.Fatalf("catch-up: %s / %s / %s", subjects(p), paths(p.Commits[0]), paths(p.Commits[1]))
	}
	if others(p) != "go.mod repo" || !p.Choices[len(p.Choices)-1].Stats {
		t.Fatalf("others %s choices %+v", others(p), p.Choices)
	}
	q := CatchUp(f, days, Request{Exclude: []string{"README.md"}})
	if paths(q.Commits[1]) != "d03/main.go" || others(q) != "README.md excluded,go.mod repo" || q.Fingerprint == p.Fingerprint {
		t.Fatalf("catch-up, unticked: %s %s", paths(q.Commits[1]), others(q))
	}
}

// git: StatsReadme compares the working tree's README with HEAD's.
func TestStatsReadme(t *testing.T) {
	dir := newRepo(t) // README.md is "# 2026\n" in HEAD
	g := Git{Dir: dir}
	ctx := context.Background()
	check := func(name, want string) {
		t.Helper()
		st, err := g.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := g.StatsReadme(ctx, st, "README.md"); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	check("unchanged", "")
	first, _ := SpliceStats("# 2026\n", section("| 1 | ★☆ |\n"))
	write(t, dir, "README.md", first)
	check("first section", "README.md")
	git(t, dir, "commit", "-q", "-am", "readme")
	next, _ := SpliceStats(first, section("| 1 | ★★ |\n"))
	write(t, dir, "README.md", next)
	check("table changed", "README.md")
	write(t, dir, "README.md", "# Mine\n"+next)
	check("own edit too", "")
	// A README that HEAD does not have is never stats only.
	git(t, dir, "rm", "-q", "--cached", "README.md")
	git(t, dir, "commit", "-q", "-m", "drop readme")
	write(t, dir, "README.md", first)
	check("new file", "")
}
