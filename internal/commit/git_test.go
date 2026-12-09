package commit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// isolate keeps git away from the developer's own config: no global or
// system file (their signing key, hooks path), so every repo here sets its
// user and signing locally.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "no-agent.sock"))
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo is a year's repo with shared code in lib/ and one commit.
func newRepo(t *testing.T) string {
	t.Helper()
	isolate(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "Test")
	git(t, dir, "config", "user.email", "test@example.invalid")
	git(t, dir, "config", "commit.gpgsign", "false")
	write(t, dir, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\"\n\n[shared]\npaths = [\"lib\"]\n")
	write(t, dir, "README.md", "# 2026\n")
	write(t, dir, "lib/grid.go", "package lib\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "start")
	return dir
}

func plan(t *testing.T, dir string, f Facts, r Request) (Plan, Status, Git) {
	t.Helper()
	g := Git{Dir: dir}
	st, err := g.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Changes, f.Busy, f.Unmerged = st.Changes, st.Busy, st.Unmerged
	f.Areas = Classify(c, st.Changes)
	if f.Parts == nil {
		f.Parts = map[int]Part{1: {Part: 1, Accepted: true}, 2: {Part: 2, Accepted: true}}
	}
	if f.Title == "" {
		f.Title = "Invented Puzzle 3"
	}
	return Build(f, r), st, g
}

func committedFiles(t *testing.T, dir, rev string) []string {
	out := strings.Fields(git(t, dir, "show", "--name-only", "--format=", rev))
	slices.Sort(out)
	return out
}

// A part's commit takes exactly its files: the lib commit the shared ones
// first, then the day's; another day's edit, the README and a file the
// user staged in another day stay exactly as they were.
func TestMakeCommitsOnlyThePlannedFiles(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "lib/grid.go", "package lib\n\nfunc N() {}\n")
	write(t, dir, "d03/main.go", "package main\n")
	write(t, dir, "d03/fast/main.go", "package main\n")
	write(t, dir, "d04/main.go", "package main\n")
	write(t, dir, "README.md", "# 2026\nstats\n")
	write(t, dir, "d03/aoc.toml", "schema = 1\n[solution.fast]\n")
	git(t, dir, "add", "d03/main.go") // the user's own staging, inside the commit

	p, st, g := plan(t, dir, Facts{}, Request{Day: 3, Part: 1, Lib: "grid: N"})
	if !p.Ready() {
		t.Fatalf("not ready: %+v", p)
	}
	if len(p.Commits) != 2 || p.Commits[0].Subject() != "lib: grid: N" || p.Commits[1].Subject() != "solution(d03:p1): Invented Puzzle 3" {
		t.Fatalf("commits: %+v", p.Commits)
	}
	var others []string
	for _, o := range p.Others {
		others = append(others, o.Path+" "+o.Why)
	}
	if strings.Join(others, ",") != "README.md repo,d04/main.go day 4" {
		t.Fatalf("others: %v", others)
	}
	for _, c := range p.Commits {
		if _, err := g.Make(context.Background(), st, c); err != nil {
			t.Fatal(err)
		}
	}
	if got := committedFiles(t, dir, "HEAD~1"); strings.Join(got, " ") != "lib/grid.go" {
		t.Fatalf("lib commit: %v", got)
	}
	if got := committedFiles(t, dir, "HEAD"); strings.Join(got, " ") != "d03/aoc.toml d03/fast/main.go d03/main.go" {
		t.Fatalf("part commit: %v", got)
	}
	if s := git(t, dir, "status", "--porcelain"); s != " M README.md\n?? d04/\n" {
		t.Fatalf("left behind:\n%s", s)
	}
}

// When git refuses (a hook here; a signature that was not given, for the
// owner), the index is exactly as it was, including what the user had
// staged themselves, and git's own words are the error.
func TestMakeRestoresTheIndexOnFailure(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "d03/main.go", "package main\n")
	write(t, dir, "d03/util.go", "package main // staged by hand\n")
	git(t, dir, "add", "d03/util.go")
	write(t, dir, "d03/util.go", "package main // and edited since\n")
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	os.WriteFile(hook, []byte("#!/bin/sh\necho 'hook says no' >&2\nexit 1\n"), 0o755)
	idx := filepath.Join(dir, ".git", "index")
	before, _ := os.ReadFile(idx)
	cached := git(t, dir, "diff", "--cached")

	p, st, g := plan(t, dir, Facts{}, Request{Day: 3, Part: 1})
	_, err := g.Make(context.Background(), st, p.Commits[0])
	if err == nil || !strings.Contains(err.Error(), "hook says no") {
		t.Fatalf("want git's error, got %v", err)
	}
	after, _ := os.ReadFile(idx)
	if string(before) != string(after) || git(t, dir, "diff", "--cached") != cached {
		t.Fatal("the index changed")
	}
	if n := strings.TrimSpace(git(t, dir, "rev-list", "--count", "HEAD")); n != "1" {
		t.Fatalf("%s commits", n)
	}
}

// A merge in progress or a change the user staged elsewhere refuses the
// commit, saying why.
func TestRefusesMergeStateAndForeignStagedChanges(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "d03/main.go", "package main\n")
	write(t, dir, "d04/main.go", "package main\n")
	git(t, dir, "add", "d04/main.go")
	p, _, _ := plan(t, dir, Facts{}, Request{Day: 3, Part: 1})
	if p.Ready() || len(p.Refusals) != 1 || !strings.Contains(p.Refusals[0], "you staged changes that are not part of this commit: d04/main.go") {
		t.Fatalf("foreign staged: %v", p.Refusals)
	}
	// Excluding a staged file of the day makes it foreign too.
	git(t, dir, "reset", "-q")
	git(t, dir, "add", "d03/main.go")
	if p, _, _ = plan(t, dir, Facts{}, Request{Day: 3, Part: 1, Exclude: []string{"d03/main.go"}}); len(p.Refusals) != 1 {
		t.Fatalf("excluded but staged: %v", p.Refusals)
	}
	git(t, dir, "reset", "-q")

	git(t, dir, "checkout", "-q", "-b", "other")
	write(t, dir, "lib/grid.go", "package lib // other\n")
	git(t, dir, "commit", "-qam", "other")
	git(t, dir, "checkout", "-q", "main")
	write(t, dir, "lib/grid.go", "package lib // main\n")
	git(t, dir, "commit", "-qam", "main")
	exec.Command("git", "-C", dir, "merge", "-q", "other").Run() // conflicts
	p, _, _ = plan(t, dir, Facts{}, Request{Day: 3, Part: 1})
	if p.Ready() || !strings.Contains(strings.Join(p.Refusals, "\n"), "a merge is in progress") || !strings.Contains(strings.Join(p.Refusals, "\n"), "unresolved conflicts: lib/grid.go") {
		t.Fatalf("merge: %v", p.Refusals)
	}
}

// Git history is the source of truth: a part's solution commit, and the
// Runtime of its newest commit that has one, per solution.
func TestHistoryFromGit(t *testing.T) {
	dir := newRepo(t)
	ctx := context.Background()
	g := Git{Dir: dir}
	commitMsg := func(file string, c Commit) {
		write(t, dir, file, file+"\n"+c.Summary)
		st, err := g.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		c.Files = []File{{Path: file, Status: "added"}}
		if _, err := g.Make(ctx, st, c); err != nil {
			t.Fatal(err)
		}
	}
	p := full()
	commitMsg("d03/main.go", Commit{Type: TypeSolution, Scope: "d03:p1", Summary: "Invented Puzzle 3", Trailers: Trailers(TypeSolution, p, "aoc x")})
	p.Runtime.NS = 900_000
	commitMsg("d03/a.go", Commit{Type: TypePerf, Scope: "d03:p1", Summary: "a map instead", Trailers: Trailers(TypePerf, p, "aoc x")})
	commitMsg("d03/b.go", Commit{Type: TypeDraw, Scope: "d03:p1", Summary: "draw the grid"})
	fast := full()
	fast.Solution, fast.Runtime.NS = "fast", 5000
	commitMsg("d03/fast/main.go", Commit{Type: TypeFix, Scope: "d03:p1", Summary: "fast: off by one", Trailers: Trailers(TypeFix, fast, "")})

	hist, err := g.History(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Committed(hist, 3, 1); !ok {
		t.Fatal("part 1 has a solution commit")
	}
	if _, ok := Committed(hist, 3, 2); ok {
		t.Fatal("part 2 was never committed")
	}
	// Newest with a Runtime, the draw commit skipped; main's, not fast's.
	if d, l, ok := LastRuntime(hist, 3, 1, "", ""); !ok || d.Nanoseconds() != 900_000 || !strings.HasPrefix(l.Subject, "perf(") {
		t.Fatalf("main's last runtime: %v %+v %v", d, l, ok)
	}
	if d, _, ok := LastRuntime(hist, 3, 1, "fast", ""); !ok || d.Nanoseconds() != 5000 {
		t.Fatalf("fast's last runtime: %v %v", d, ok)
	}
	if _, _, ok := LastRuntime(hist, 3, 2, "", ""); ok {
		t.Fatal("part 2 has no runtime")
	}
	if _, _, ok := LastRuntime(hist, 3, 1, "", TimingHarness); ok {
		t.Fatal("a process time was taken as a solve time")
	}

	// A solve time (the timing harness) is compared with solve times only.
	solve := full()
	solve.Runtime.NS, solve.Runtime.Timing = 4200, TimingHarness
	c := Commit{Type: TypePerf, Scope: "d03:p1", Summary: "harness-timed", Trailers: Trailers(TypePerf, solve, "")}
	if v := value(c.Trailers, KeyRuntimeMethod); v != MethodBenchmarkSolve {
		t.Fatalf("Runtime-Method %q", v)
	}
	commitMsg("d03/c.go", c)
	if hist, err = g.History(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _, ok := LastRuntime(hist, 3, 1, "", TimingHarness); !ok || d.Nanoseconds() != 4200 {
		t.Fatalf("last solve time: %v %v", d, ok)
	}
	if d, _, ok := LastRuntime(hist, 3, 1, "", ""); !ok || d.Nanoseconds() != 900_000 {
		t.Fatalf("last process time, past the solve time: %v %v", d, ok)
	}
}

// RuntimeMethod reads the Runtime-Method that goes with the Runtime
// LastRuntime took: plain on a part's commit, prefixed on a day commit.
func TestRuntimeMethod(t *testing.T) {
	for _, tc := range []struct {
		l    Logged
		part int
		want string
	}{
		{Logged{Subject: "perf(d03:p1): x", Trailers: []Trailer{{KeyRuntime, "1ms"}, {KeyRuntimeMethod, MethodBenchmark}}}, 1, MethodBenchmark},
		{Logged{Subject: "solution(d03): x", Trailers: []Trailer{{"P1-Runtime-Method", MethodBenchmark}, {"P2-Runtime-Method", MethodFastestSolve}}}, 2, MethodFastestSolve},
		{Logged{Subject: "solution(d03): x", Trailers: []Trailer{{"P1-Runtime-Method", MethodBenchmark}}}, 2, ""},
		{Logged{Subject: "perf(d03:p1): x"}, 1, ""},
		{Logged{Subject: "perf(d04:p1): x", Trailers: []Trailer{{KeyRuntimeMethod, MethodBenchmark}}}, 1, ""},
	} {
		if got := RuntimeMethod(tc.l, 3, tc.part); got != tc.want {
			t.Errorf("%s part %d: %q, want %q", tc.l.Subject, tc.part, got, tc.want)
		}
	}
}

// LastRuntime reads a part's newest Runtime from every form git history
// holds it in: plain Runtime on a commit scoped to the part (solution,
// perf, an empty measure commit), P1-/P2-Runtime on a day commit; other
// days, other solutions and trailer-less commits are skipped. Each commit
// is made with git and read back from git log.
func TestLastRuntimeReadsEveryForm(t *testing.T) {
	dir := newRepo(t)
	ctx := context.Background()
	g := Git{Dir: dir}
	n := 0
	mk := func(c Commit) {
		t.Helper()
		if !c.Empty {
			n++
			file := fmt.Sprintf("d%s/f%d.go", c.Scope[1:3], n)
			write(t, dir, file, "package main\n")
			c.Files = []File{{Path: file, Status: "added"}}
		}
		st, err := g.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Make(ctx, st, c); err != nil {
			t.Fatal(err)
		}
	}
	part := func(n int, ns int64, sol string) Part {
		return Part{Part: n, Accepted: true, Solution: sol, Runtime: &Runtime{NS: ns, Method: MethodBenchmark}}
	}
	last := func(day, p int, sol string) string {
		t.Helper()
		hist, err := g.History(ctx)
		if err != nil {
			t.Fatal(err)
		}
		d, l, ok := LastRuntime(hist, day, p, sol, "")
		if !ok {
			return "none"
		}
		return d.String() + " " + strings.SplitN(l.Subject, "): ", 2)[0] + ")"
	}
	committed := func(day, p int) string {
		hist, _ := g.History(ctx)
		l, ok := Committed(hist, day, p)
		if !ok {
			return "none"
		}
		return strings.SplitN(l.Subject, "): ", 2)[0] + ")"
	}

	mk(Commit{Type: TypeSolution, Scope: DayScope(3), Summary: "Invented Puzzle 3", Trailers: DayTrailers([]Part{part(1, 3e6, ""), part(2, 8e6, "")}, "aoc x")})
	if last(3, 1, "") != "3ms solution(d03)" || last(3, 2, "") != "8ms solution(d03)" || committed(3, 1) != "solution(d03)" || committed(3, 2) != "solution(d03)" {
		t.Fatalf("day commit: %s / %s / %s", last(3, 1, ""), last(3, 2, ""), committed(3, 2))
	}
	mk(Commit{Type: TypePerf, Scope: PartScope(3, 2), Summary: "faster", Trailers: Trailers(TypePerf, part(2, 6e6, ""), "")})
	mk(Commit{Type: TypeRefactor, Scope: DaysScope([]int{3}), Summary: "use grid"}) // scope d03, no trailers
	mk(Commit{Type: TypeSolution, Scope: PartScope(4, 1), Summary: "Invented Puzzle 4", Trailers: Trailers(TypeSolution, part(1, 1e6, ""), "")})
	mk(Commit{Type: TypeMeasure, Scope: PartScope(3, 1), Summary: "Invented Puzzle 3", Empty: true, Trailers: Trailers(TypeMeasure, part(1, 2e6, ""), "")})
	mk(Commit{Type: TypeMeasure, Scope: PartScope(3, 1), Summary: "Invented Puzzle 3", Empty: true, Trailers: Trailers(TypeMeasure, part(1, 1e3, "fast"), "")})
	mk(Commit{Type: TypeSolution, Scope: DayScope(3), Summary: "Invented Puzzle 3", Trailers: DayTrailers([]Part{part(1, 9e3, "fast"), part(2, 7e3, "fast")}, "")})
	for _, c := range []struct {
		day, part int
		sol, want string
	}{
		{3, 1, "", "2ms measure(d03:p1)"},
		{3, 2, "", "6ms perf(d03:p2)"},
		{3, 1, "main", "2ms measure(d03:p1)"},
		{3, 1, "fast", "9µs solution(d03)"},
		{3, 2, "fast", "7µs solution(d03)"},
		{4, 1, "", "1ms solution(d04:p1)"},
		{4, 2, "", "none"},
	} {
		if got := last(c.day, c.part, c.sol); got != c.want {
			t.Errorf("day %d part %d %q: %s, want %s", c.day, c.part, c.sol, got, c.want)
		}
	}
	// A measure commit is not a solution commit, and it took no files.
	if committed(3, 1) != "solution(d03)" {
		t.Fatalf("committed: %s", committed(3, 1))
	}
	if files := strings.TrimSpace(git(t, dir, "show", "--name-only", "--format=", "HEAD~1")); files != "" {
		t.Fatalf("measure took files: %s", files)
	}
	if v := strings.TrimSpace(git(t, dir, "log", "-1", "--skip=2", "--format=%(trailers:key=Runtime,valueonly)")); v != "2ms" {
		t.Fatalf("git reads the measure's Runtime: %q", v)
	}
}
