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

// Build alone no longer lets the working tree's README ride along in a
// commit that changes code: its table may be of code the commit does not
// hold. It stays "not included" until AttachStats gives the commit the
// table of its own tree.
func TestStatsNoLongerRide(t *testing.T) {
	f := statsFacts("lib/grid.go", "d03/main.go", "d04/main.go")
	p := Build(f, Request{Day: 3, Part: 1, Lib: "y"})
	if subjects(p) != "lib: y | solution(d03:p1): Invented Puzzle 3" || strings.Contains(paths(p.Commits[1]), "README.md") || !strings.Contains(others(p), "README.md repo") {
		t.Fatalf("solution: %s %s %s", subjects(p), paths(p.Commits[1]), others(p))
	}
	f.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234"}
	for _, typ := range []string{TypeFix, TypePerf, TypeRefactor, TypeLib, TypeDraw} {
		p := Build(f, Request{Day: 3, Part: 1, Type: typ, Note: "x", Lib: "y"})
		for _, c := range p.Commits {
			if strings.Contains(paths(c), "README.md") {
				t.Errorf("%s: README taken (%s)", typ, paths(c))
			}
		}
	}
	if p := Build(f, Request{Day: 3, Part: 1, Type: TypeRepo, Note: "z"}); paths(p.Commits[0]) != "README.md" {
		t.Fatalf("repo: %s", paths(p.Commits[0]))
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

// The catch-up's own plan takes no README either (AttachStats does).
func TestStatsCatchUp(t *testing.T) {
	f := statsFacts("d01/main.go", "d03/main.go", "go.mod")
	f.Parts = nil
	parts := map[int]Part{1: {Part: 1, Accepted: true}, 2: {Part: 2, Accepted: true}}
	days := []DayFacts{{Day: 3, Title: "Three", Parts: parts}, {Day: 1, Title: "One", Parts: parts}, {Day: 4, Title: "Four", Parts: map[int]Part{}}}
	p := CatchUp(f, days, Request{})
	if subjects(p) != "solution(d01): One | solution(d03): Three" || paths(p.Commits[0]) != "d01/main.go" || paths(p.Commits[1]) != "d03/main.go" {
		t.Fatalf("catch-up: %s / %s / %s", subjects(p), paths(p.Commits[0]), paths(p.Commits[1]))
	}
	if others(p) != "README.md repo,go.mod repo" {
		t.Fatalf("others %s", others(p))
	}
}

// Each commit carries the README with the table of its own tree, when it
// differs from the README before it: the lib commit's table, then the day
// commit's; HEAD's README outside the table is kept; the working tree's
// stats-only README is no longer "not included"; unticked, no commit
// carries it but the tick stays; a table equal to the one before is not
// committed again; measure keeps riding the working tree's.
func TestAttachStats(t *testing.T) {
	head, _ := SpliceStats("# Mine\n\nMy words.\n", section("| 3 | – |\n"))
	work, _ := SpliceStats(head, section("| 3 | 1 ms |\n| 4 | 2 ms |\n"))
	rd := Readme{Path: "README.md", Head: head, HeadOK: true, Work: work, WorkOK: true}
	libT, dayT := section("| 3 | – |\n| 4 | 2 ms |\n"), section("| 3 | 1 ms |\n| 4 | 2 ms |\n")
	f := statsFacts("lib/grid.go", "d03/main.go")
	p := Build(f, Request{Day: 3, Part: 1, Lib: "y"})
	fp := p.Fingerprint
	AttachStats(&p, f, rd, []string{libT, dayT}, nil)
	if !p.Ready() || paths(p.Commits[0]) != "lib/grid.go README.md" || paths(p.Commits[1]) != "d03/main.go README.md" {
		t.Fatalf("files: %s / %s %v", paths(p.Commits[0]), paths(p.Commits[1]), p.Refusals)
	}
	if c := p.Commits[0].Stats; c == nil || c.Content != strings.Replace(head, section("| 3 | – |\n"), libT, 1) || c.Table != libT {
		t.Fatalf("lib README: %+v", c)
	}
	if c := p.Commits[1].Stats; c == nil || c.Content != work || LastTable(p) != dayT {
		t.Fatalf("day README: %+v", c)
	}
	if others(p) != "" || p.Fingerprint == fp {
		t.Fatalf("others %q, fingerprint %s (was %s)", others(p), p.Fingerprint, fp)
	}
	if ch := p.Choices[len(p.Choices)-1]; ch.Path != "README.md" || !ch.Stats || ch.Excluded {
		t.Fatalf("choices: %+v", p.Choices)
	}

	// The lib commit leaves the table as HEAD has it: only the day's carries it.
	p = Build(f, Request{Day: 3, Part: 1, Lib: "y"})
	AttachStats(&p, f, rd, []string{section("| 3 | – |\n"), dayT}, nil)
	if paths(p.Commits[0]) != "lib/grid.go" || paths(p.Commits[1]) != "d03/main.go README.md" {
		t.Fatalf("unchanged lib table: %s / %s", paths(p.Commits[0]), paths(p.Commits[1]))
	}

	// Unticked.
	ex := []string{"README.md"}
	p = Build(f, Request{Day: 3, Part: 1, Lib: "y", Exclude: ex})
	AttachStats(&p, f, rd, []string{libT, dayT}, ex)
	if paths(p.Commits[0]) != "lib/grid.go" || paths(p.Commits[1]) != "d03/main.go" || LastTable(p) != "" {
		t.Fatalf("unticked: %s / %s", paths(p.Commits[0]), paths(p.Commits[1]))
	}
	if ch := p.Choices[len(p.Choices)-1]; ch.Path != "README.md" || !ch.Excluded || others(p) != "README.md excluded" {
		t.Fatalf("unticked choice %+v, others %s", p.Choices, others(p))
	}

	// The owner's own edits outside the table: they stay uncommitted (and
	// "not included"), the commits carry HEAD's words with their tables.
	own := facts("d03/main.go", "README.md")
	edited := strings.Replace(work, "My words.", "My new words.", 1)
	p = Build(own, Request{Day: 3, Part: 1})
	AttachStats(&p, own, Readme{Path: "README.md", Head: head, HeadOK: true, Work: edited, WorkOK: true}, []string{dayT}, nil)
	if c := p.Commits[0].Stats; c == nil || c.Content != work || others(p) != "README.md repo" {
		t.Fatalf("own edits: %+v %s", c, others(p))
	}
	// ... unless a repo commit takes them: then its README is the working
	// tree's with its own table.
	p = Build(own, Request{Type: TypeRepo, Note: "words"})
	AttachStats(&p, own, Readme{Path: "README.md", Head: head, HeadOK: true, Work: edited, WorkOK: true}, []string{libT}, nil)
	if c := p.Commits[0].Stats; c == nil || c.Content != strings.Replace(edited, dayT, libT, 1) || paths(p.Commits[0]) != "README.md" {
		t.Fatalf("repo commit: %+v %s", c, paths(p.Commits[0]))
	}

	// No README in HEAD: none is created.
	p = Build(f, Request{Day: 3, Part: 1, Lib: "y"})
	AttachStats(&p, f, Readme{Path: "README.md", Work: work, WorkOK: true}, []string{libT, dayT}, nil)
	if LastTable(p) != "" {
		t.Fatal("a README HEAD does not have was created")
	}

	// measure rides as before and carries no table of its own.
	m := statsFacts("d03/main.go")
	m.Parts[1] = Part{Part: 1, Accepted: true, Committed: "abc1234", Runtime: &Runtime{NS: 5, Method: MethodBenchmark}}
	p = Build(m, Request{Day: 3, Part: 1, Type: TypeMeasure})
	AttachStats(&p, m, rd, []string{""}, nil)
	if paths(p.Commits[0]) != "README.md" || p.Commits[0].Stats != nil {
		t.Fatalf("measure: %s %+v", paths(p.Commits[0]), p.Commits[0].Stats)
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
