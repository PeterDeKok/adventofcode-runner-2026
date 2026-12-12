package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// readmeEnv is commitEnv with a second solved day (4), shared code, the
// README stats table kept, and everything committed with the table.
func readmeEnv(t *testing.T) (*commitEnv, func(day int, code string, ns int64)) {
	t.Helper()
	c := newCommitEnv(t)
	c.a.Config.Profile.ReadmeStats = true
	e4, err := c.a.Inputs.Add(2026, 4, []byte("3,1\n4,1\n5,9\n2,6\n5,3\n5,8\n9,7\n9,3\n2,3\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.a.Inputs.Accept(e4, 1, "271828", "", calendar.Unlock(2026, 4).Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.a.Cache().Import("puzzle", 2026, 4, calendar.Unlock(2026, 4), "test.html", []byte(`<main><article class="day-desc"><h2>--- Day 4: Invented Puzzle 4 ---</h2><p>An invented story.</p></article></main>`)); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(c.repo, "d04"), 0o755)
	os.MkdirAll(filepath.Join(c.repo, "lib"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "d04", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib\n"), 0o644)
	os.WriteFile(filepath.Join(c.repo, "README.md"), []byte("# Invented 2026\n\nMy words.\n"), 0o644)
	ids := map[int]string{3: c.input.ID, 4: e4.ID}
	benchAt := func(day int, code string, ns int64) {
		store.AppendJSON(filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d0"+string(rune('0'+day))+".jsonl"),
			bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: day, Part: 1, Input: ids[day], Personal: true, Code: code,
				Verdict: runs.Correct, Bench: "canonical", WallNS: []int64{ns, ns, ns}, Protocol: bench.Protocol})
	}
	benchAt(3, repofiles.DayHash(c.repo, 3), 3_000_000)
	benchAt(4, repofiles.DayHash(c.repo, 4), 4_000_000)
	if _, err := c.a.UpdateReadme(2026); err != nil {
		t.Fatal(err)
	}
	gitT(t, c.repo, "add", "-A")
	gitT(t, c.repo, "commit", "-q", "-m", "days 3 and 4")
	return c, benchAt
}

func row(readme string, day int) string {
	for _, l := range strings.Split(readme, "\n") {
		if strings.HasPrefix(l, "| [") && strings.Contains(l, "/day/"+string(rune('0'+day))+")") {
			return l
		}
	}
	return ""
}

func part1(readme string, day int) string {
	f := strings.Split(row(readme, day), "|")
	if len(f) < 4 {
		return "?"
	}
	return strings.TrimSpace(f[3])
}

// A lib change and day 3's own change, day 4 re-benched on the lib tree:
// the lib commit's README has day 4's new time and "–" for day 3 (its old
// code with the new lib was never benchmarked); the day commit's adds day
// 3's time. No README holds a time of code its commit does not hold, the
// owner's words stay, and after the commits the working tree is clean.
func TestReadmePerCommit(t *testing.T) {
	c, benchAt := readmeEnv(t)
	if s := gitT(t, c.repo, "status", "--porcelain"); s != "" {
		t.Fatalf("not clean: %q", s)
	}
	head := gitT(t, c.repo, "show", "HEAD:README.md")
	if part1(head, 3) != "3.0 ms" || part1(head, 4) != "4.0 ms" {
		t.Fatalf("HEAD's table:\n%s", head)
	}
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster\n"), 0o644)
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	benchAt(4, repofiles.DayHash(c.repo, 4), 2_000_000)
	benchAt(3, repofiles.DayHash(c.repo, 3), 1_000_000)
	if _, err := c.a.UpdateReadme(2026); err != nil {
		t.Fatal(err)
	}

	d, err := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3, Part: 1, Lib: "a faster grid"})
	if err != nil {
		t.Fatal(err)
	}
	p := d.Plan
	if !p.Ready() || len(p.Commits) != 2 || p.Commits[0].Stats == nil || p.Commits[1].Stats == nil {
		t.Fatalf("plan: %+v", p)
	}
	for _, o := range p.Others {
		if o.Path == "README.md" {
			t.Fatalf("the stats-only README is not included: %+v", p.Others)
		}
	}
	lib, day := p.Commits[0].Stats.Content, p.Commits[1].Stats.Content
	if part1(lib, 3) != "–" || part1(lib, 4) != "2.0 ms" || !strings.Contains(lib, "My words.") {
		t.Fatalf("lib commit's README:\n%s", lib)
	}
	if part1(day, 3) != "1.0 ms" || part1(day, 4) != "2.0 ms" {
		t.Fatalf("day commit's README:\n%s", day)
	}
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, c.repo, "show", "HEAD~1:README.md"); got != lib {
		t.Fatalf("committed lib README:\n%s", got)
	}
	if got := gitT(t, c.repo, "show", "HEAD:README.md"); got != day {
		t.Fatalf("committed day README:\n%s", got)
	}
	if s := gitT(t, c.repo, "status", "--porcelain"); s != "" {
		t.Fatalf("left: %q", s)
	}
}

// The owner's own README edits outside the table are not part of a code
// commit: the commits carry HEAD's words with their own tables, and the
// edits stay in the working tree, with the last commit's table.
func TestReadmePerCommitOwnEdits(t *testing.T) {
	c, benchAt := readmeEnv(t)
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	benchAt(3, repofiles.DayHash(c.repo, 3), 1_000_000)
	c.a.UpdateReadme(2026)
	readme := filepath.Join(c.repo, "README.md")
	b, _ := os.ReadFile(readme)
	os.WriteFile(readme, []byte(strings.Replace(string(b), "My words.", "My new words.", 1)), 0o644)

	d, err := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3, Part: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Plan.Ready() || len(d.Plan.Commits) != 1 || d.Plan.Commits[0].Stats == nil {
		t.Fatalf("plan: %+v", d.Plan)
	}
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	got := gitT(t, c.repo, "show", "HEAD:README.md")
	if part1(got, 3) != "1.0 ms" || !strings.Contains(got, "My words.") || strings.Contains(got, "new words") {
		t.Fatalf("committed README:\n%s", got)
	}
	if s := gitT(t, c.repo, "status", "--porcelain"); s != " M README.md\n" {
		t.Fatalf("status %q", s)
	}
	if w, _ := os.ReadFile(readme); !strings.Contains(string(w), "My new words.") || part1(string(w), 3) != "1.0 ms" {
		t.Fatalf("working tree README:\n%s", w)
	}
}

// The commit tree's day hashes: with every change taken they are the
// working tree's; with none, HEAD's.
func TestCommitTreeHashes(t *testing.T) {
	c, _ := readmeEnv(t)
	headHash := repofiles.DayHash(c.repo, 3)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster\n"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "lib", "new.go"), []byte("package lib\n"), 0o644)
	os.Remove(filepath.Join(c.repo, "d04", "main.go"))
	rs, err := c.a.repoState(context.Background(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := newCommitTree(context.Background(), rs)
	if err != nil {
		t.Fatal(err)
	}
	if got := tree.dayHash(3); got != headHash {
		t.Fatalf("nothing taken: %s, HEAD %s", got, headHash)
	}
	var all []commit.File
	for _, ch := range rs.st.Changes {
		all = append(all, commit.File{Path: ch.Path, Status: ch.Status})
	}
	tree.take(all)
	for d := 3; d <= 4; d++ {
		if got, want := tree.dayHash(d), repofiles.DayHash(c.repo, d); got != want {
			t.Fatalf("day %d, everything taken: %s, working tree %s", d, got, want)
		}
	}
}

// The catch-up follows the same rule: each commit's README has its own
// tree's table, and a commit whose table is the one before carries none.
func TestReadmePerCommitCatchUp(t *testing.T) {
	c, benchAt := readmeEnv(t)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster\n"), 0o644)
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	benchAt(4, repofiles.DayHash(c.repo, 4), 2_000_000)
	benchAt(3, repofiles.DayHash(c.repo, 3), 1_000_000)
	c.a.UpdateReadme(2026)
	d, err := c.a.PlanCatchUp(context.Background(), 2026, commit.Request{Lib: "a faster grid"})
	if err != nil {
		t.Fatal(err)
	}
	p := d.Plan
	if !p.Ready() || len(p.Commits) != 3 || p.Commits[0].Type != commit.TypeLib {
		t.Fatalf("plan: %+v", p)
	}
	lib, d3 := p.Commits[0].Stats, p.Commits[1].Stats
	if lib == nil || d3 == nil || p.Commits[2].Stats != nil || !p.Commits[2].Empty {
		t.Fatalf("carried: %+v / %+v / %+v", lib, d3, p.Commits[2])
	}
	if part1(lib.Content, 3) != "–" || part1(lib.Content, 4) != "2.0 ms" || part1(d3.Content, 3) != "1.0 ms" {
		t.Fatalf("tables:\n%s\n%s", lib.Content, d3.Content)
	}
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if s := gitT(t, c.repo, "status", "--porcelain"); s != "" {
		t.Fatalf("left: %q", s)
	}
}

// A plan that commits shared code offers the stale re-bench first, with
// the commit-time exclusion: a day with uncommitted own code is left out.
func TestCommitPlanOffersStaleRebench(t *testing.T) {
	c, _ := readmeEnv(t)
	// The fixture's benchmarks predate own_code: give them the own code.
	ct := mustContract(t, c.repo)
	for d := 3; d <= 4; d++ {
		path := filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d0"+string(rune('0'+d))+".jsonl")
		rs, _ := bench.ReadLocal(c.a.DataDir(), 2026, d)
		os.Remove(path)
		for _, r := range rs {
			r.OwnCode = repofiles.ContractOwnHash(ct, d)
			store.AppendJSON(path, r)
		}
	}
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster\n"), 0o644)
	p := c.plan(t, commit.Request{Day: 3, Part: 1, Type: commit.TypeLib, Note: "a faster grid"})
	if p.Stale != 2 || !strings.HasPrefix(p.StaleSummary, "2 parts over 2 days, 2 measurements, ~") {
		t.Fatalf("lib alone: %d %q", p.Stale, p.StaleSummary)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	if p := c.plan(t, commit.Request{Day: 3, Part: 1, Lib: "a faster grid"}); p.Stale != 1 {
		t.Fatalf("with day 3's own change: %d", p.Stale)
	}
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib\n"), 0o644)
	if p := c.plan(t, commit.Request{Day: 3, Part: 1}); p.Stale != 0 {
		t.Fatalf("no shared code in the plan: %d", p.Stale)
	}
}

func mustContract(t *testing.T, dir string) *contract.Contract {
	t.Helper()
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
