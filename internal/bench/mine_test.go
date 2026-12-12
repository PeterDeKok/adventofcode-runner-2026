package bench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

// Benchmarking your own code: the working tree is measured and every result
// is kept locally; only a clean, pushed commit of a member's repo also goes
// to the team.
func TestMineBenchmark(t *testing.T) {
	r := newRig(t)
	r.e.LocalRoot = t.TempDir()
	f, err := teamRead(t, r)
	if err != nil {
		t.Fatal(err)
	}
	adaRepo := f.Members[0].Repo
	teamtest.Git(t, adaRepo, "config", "receive.denyCurrentBranch", "updateInstead")
	mine := filepath.Join(t.TempDir(), "mine")
	teamtest.Git(t, filepath.Dir(mine), "clone", "-q", adaRepo, mine)
	// An input without a proven answer: measured, judged unverified.
	other, err := r.inputs.Add(2026, 1, []byte(fakeaoc.Invented(1).Input("stranger")+"\n"), inputs.Answers{Kind: inputs.KindInput})
	if err != nil {
		t.Fatal(err)
	}

	job := func() Summary {
		t.Helper()
		sum, err := r.e.Do(context.Background(), Job{ID: "j", Trigger: TriggerManual, Year: 2026, Days: []int{1}, Mine: &Mine{Repo: mine}})
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	local := func() []LocalResult {
		t.Helper()
		rs, err := ReadLocal(r.e.LocalRoot, 2026, 1)
		if err != nil {
			t.Fatal(err)
		}
		return rs
	}

	// Uncommitted edit: measured, kept local, tagged dirty.
	os.WriteFile(filepath.Join(mine, "NOTES.md"), []byte("trying something\n"), 0o644)
	sum := job()
	rs := local()
	if sum.Ran != 6 || len(rs) != 6 || !strings.Contains(strings.Join(sum.Skipped, ";"), "team: uncommitted changes") {
		t.Fatalf("dirty: %+v, %d local results", sum, len(rs))
	}
	for _, x := range rs {
		want := runs.Correct
		if x.Input == other.ID {
			want = runs.Unverified
		}
		if x.Verdict != want || len(x.WallNS) != 3 || !x.Dirty || x.Tree == "" || x.Commit == "" || x.Team != "" {
			t.Fatalf("dirty result: %+v", x)
		}
	}
	if inRepo(r.stats, "bench/m1-abcd/2026/ada/d01.json") {
		t.Fatal("a dirty tree's result reached the team")
	}
	// Benchmarks build and run in speed, whatever mode runs use.
	for _, m := range r.m.modes {
		if !strings.HasSuffix(m, ":speed") {
			t.Fatalf("a benchmark phase not in speed: %v", r.m.modes)
		}
	}
	if len(r.m.modes) == 0 {
		t.Fatal("no phases seen")
	}
	// The same code again: nothing to run.
	if sum := job(); sum.Ran != 0 || sum.Cached != 6 {
		t.Fatalf("again: %+v", sum)
	}

	// Committed and pushed: also the team's, under the matching member.
	teamtest.Git(t, mine, "add", ".")
	teamtest.Git(t, mine, "commit", "-q", "-m", "notes")
	teamtest.Git(t, mine, "push", "-q", "origin", "HEAD")
	head := strings.TrimSpace(teamtest.Git(t, mine, "rev-parse", "HEAD"))
	sum = job()
	if sum.Ran != 6 || sum.Commit == "" || len(sum.Skipped) != 0 {
		t.Fatalf("pushed: %+v", sum)
	}
	if bd := r.result("ada", 1); bd.Commit != head || bd.Member != "ada" {
		t.Fatalf("team result: %+v", bd)
	}
	if rs := local(); len(rs) != 12 || rs[11].Dirty || rs[11].Team == "" || rs[11].Commit != head {
		t.Fatalf("pushed local: %+v", rs[11])
	}

	// Committed, not pushed: local only.
	os.WriteFile(filepath.Join(mine, "NOTES.md"), []byte("more\n"), 0o644)
	teamtest.Git(t, mine, "commit", "-q", "-am", "more")
	if sum := job(); !strings.Contains(strings.Join(sum.Skipped, ";"), "not pushed") || sum.Commit != "" {
		t.Fatalf("unpushed: %+v", sum)
	}
}

// inRepo reports whether the bare repo's HEAD has the file.
func inRepo(bare, name string) bool {
	return exec.Command("git", "-C", bare, "cat-file", "-e", "HEAD:"+name).Run() == nil
}

func teamRead(t *testing.T, r *rig) (team.File, error) {
	t.Helper()
	if _, err := r.e.Stats.Sync(context.Background()); err != nil {
		return team.File{}, err
	}
	return team.ReadFile(r.e.Stats.Dir())
}

func TestRepoID(t *testing.T) {
	same := []string{"git@github.com:Peter/aoc.git", "https://github.com/peter/aoc", "ssh://git@github.com:22/peter/aoc.git", "https://github.com/peter/aoc/"}
	for _, u := range same[1:] {
		if !SameRepo(same[0], u) {
			t.Errorf("%s != %s (%s vs %s)", same[0], u, repoID(same[0]), repoID(u))
		}
	}
	if SameRepo("git@github.com:peter/aoc.git", "git@github.com:peter/aoc-2025.git") || SameRepo("/tmp/a", "/tmp/b") {
		t.Error("different repos match")
	}
}

// A benchmark runs the code a dozen times, so it sees code whose answer
// changes between runs: every run's answer is kept, the result is marked
// nondeterministic, and its code hash is the one runs of that code record,
// so the check can set it beside them.
func TestMineNondeterministic(t *testing.T) {
	r := newRig(t)
	r.e.LocalRoot = t.TempDir()
	mine := memberRepo(t)
	other, err := r.inputs.Add(2026, 1, []byte(fakeaoc.Invented(1).Input("stranger")+"\n"), inputs.Answers{Kind: inputs.KindInput})
	if err != nil {
		t.Fatal(err)
	}
	personal, _, _ := r.inputs.Personal(2026, 1)
	// The stranger's input (no proven answer) and yours: every second run
	// prints 7290 instead.
	seen := map[string]int{}
	r.m.alter = func(input string, out []byte) []byte {
		if input != other.InputPath() && input != personal.InputPath() {
			return out
		}
		if seen[input]++; seen[input]%2 == 0 {
			return []byte("7290\n")
		}
		return out
	}
	if _, err := r.e.Do(context.Background(), Job{ID: "j", Trigger: TriggerManual, Year: 2026, Days: []int{1}, Mine: &Mine{Repo: mine, Parts: []int{1}}}); err != nil {
		t.Fatal(err)
	}
	rs, err := ReadLocal(r.e.LocalRoot, 2026, 1)
	if err != nil || len(rs) != 3 {
		t.Fatalf("%v %+v", err, rs)
	}
	code := repofiles.DayHash(mine, 1)
	if code == "" {
		t.Fatal("no day hash")
	}
	c, err := contract.Find(mine)
	if err != nil {
		t.Fatal(err)
	}
	own := repofiles.ContractOwnHash(c, 1)
	for _, x := range rs {
		if x.Code != code {
			t.Fatalf("bench code %q, runs would record %q", x.Code, code)
		}
		if x.OwnCode != own || own == "" || own == code {
			t.Fatalf("own code %q, the day's own directories hash to %q", x.OwnCode, own)
		}
		switch x.Input {
		case other.ID:
			// No proven answer: measured to the end, every answer kept
			// (1 qualifying, then 3 measured runs after 1 warmup each).
			if x.Verdict != runs.Unverified || len(x.Answers) != 7 || len(x.WallNS) != 3 || !x.Nondeterministic() || !strings.HasSuffix(x.Differs(), " · 7290 ×3") {
				t.Fatalf("unverified: %+v %q", x, x.Differs())
			}
		case personal.ID:
			// A proven answer: the first different answer is wrong and stops it.
			if x.Verdict != runs.Wrong || len(x.Answers) != 2 || !x.Nondeterministic() {
				t.Fatalf("proven: %+v", x)
			}
		default:
			if x.Nondeterministic() || len(x.Answers) != 7 || x.Differs() != "" {
				t.Fatalf("steady: %+v", x)
			}
		}
	}
	// History shows the version from your own input's result, marked.
	if h := History(rs, 5); len(h) != 1 || !h[0].Nondeterministic || !h[0].Personal || h[0].Differs == "" {
		t.Fatalf("%+v", h)
	}
	// The sightings carry each distinct answer with its count.
	ds := runs.Disagreements(Sightings(rs))
	d, ok := ds[runs.Group{Code: code, Input: other.ID, Part: 1}]
	if len(ds) != 2 || !ok || !strings.HasSuffix(d.Text(" · "), " · bench×3 7290") {
		t.Fatalf("%+v", ds)
	}
}

// Older results have no code hash: they are never compared.
func TestOlderBenchResultsAreNotCompared(t *testing.T) {
	rs := []LocalResult{{Input: "in", Part: 1, Answers: []string{"1", "2"}}}
	if ss := Sightings(rs); len(ss) != 0 {
		t.Fatalf("%+v", ss)
	}
	if !rs[0].Nondeterministic() || rs[0].Differs() != "1 ×1 · 2 ×1" {
		t.Fatalf("%q", rs[0].Differs())
	}
	if (LocalResult{Answers: []string{"7", "7"}}).Nondeterministic() || (LocalResult{}).Nondeterministic() {
		t.Fatal("agreeing runs are not nondeterministic")
	}
}

// The same code again is cached (Reused says when it was measured); Force
// measures it again. Both results are kept, and the history shows the
// version once, with the newest result.
func TestMineCachedAndForce(t *testing.T) {
	r := newRig(t)
	r.e.LocalRoot = t.TempDir()
	mine := memberRepo(t)
	job := func(force bool) Summary {
		t.Helper()
		sum, err := r.e.Do(context.Background(), Job{ID: "j", Trigger: TriggerManual, Year: 2026, Days: []int{1}, Force: force, Mine: &Mine{Repo: mine, Parts: []int{1}}})
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	if sum := job(false); sum.Ran != 2 || sum.Cached != 0 || !sum.Reused.IsZero() {
		t.Fatalf("first: %+v", sum)
	}
	first, _ := ReadLocal(r.e.LocalRoot, 2026, 1)
	r.e.Clock.(*clock.Fake).Advance(time.Hour)
	if sum := job(false); sum.Ran != 0 || sum.Cached != 2 || !sum.Reused.Equal(first[0].At) {
		t.Fatalf("again: %+v (first at %s)", sum, first[0].At)
	}
	if sum := job(true); sum.Ran != 2 || sum.Cached != 0 {
		t.Fatalf("forced: %+v", sum)
	}
	rs, _ := ReadLocal(r.e.LocalRoot, 2026, 1)
	if len(rs) != 4 || rs[0].Key != rs[2].Key && rs[0].Key != rs[3].Key || !rs[3].At.After(rs[0].At) {
		t.Fatalf("both kept: %+v", rs)
	}
	if h := History(rs, 5); len(h) != 1 || !h[0].At.Equal(rs[3].At) {
		t.Fatalf("history: %+v", h)
	}
	// The next cached job reuses the newest.
	if sum := job(false); sum.Cached != 2 || !sum.Reused.Equal(rs[3].At) {
		t.Fatalf("after force: %+v", sum)
	}
}

// TestHistoryCodeHash: a version carries the hash of the day's code it
// measured, so a benchmark taken before the commit (dirty, at the previous
// HEAD) and the clean one after it both say which code they are of.
func TestHistoryCodeHash(t *testing.T) {
	rs := []LocalResult{
		{Part: 1, Commit: "aaaa1111", Dirty: true, Tree: "tree0001", Code: "day-hash-1", Personal: true},
		{Part: 1, Commit: "bbbb2222", Tree: "tree0001", Code: "day-hash-1", Personal: true},
		{Part: 1, Commit: "cccc3333", Tree: "tree0002"}, // older result: no code hash
	}
	h := History(rs, 5)
	if len(h) != 3 {
		t.Fatalf("versions: %+v", h)
	}
	got := map[string]string{}
	for _, v := range h {
		got[v.Code] = v.CodeHash
	}
	if got["aaaa1111 +edits tree0001"] != "day-hash-1" || got["bbbb2222"] != "day-hash-1" || got["cccc3333"] != "" {
		t.Fatalf("code hashes: %v", got)
	}
}

// A benchmark from before protocol 2 (no protocol recorded) keeps its
// numbers and is marked as an older method; a current one is not.
func TestHistoryOlderMethod(t *testing.T) {
	rs := []LocalResult{
		{Part: 1, Commit: "aaaa1111", Tree: "t1", Verdict: runs.Correct, WallNS: []int64{300, 100, 200}, Personal: true},
		{Part: 1, Commit: "bbbb2222", Tree: "t2", Verdict: runs.Correct, WallNS: []int64{30, 10, 20}, Personal: true, Protocol: Protocol},
	}
	if !rs[0].OlderMethod() || rs[1].OlderMethod() {
		t.Fatal("older method misjudged")
	}
	got := map[string]Version{}
	for _, v := range History(rs, 5) {
		got[v.Code] = v
	}
	if old := got["aaaa1111"]; !old.OlderMethod || old.MedianNS != 200 {
		t.Fatalf("older: %+v", old)
	}
	if cur := got["bbbb2222"]; cur.OlderMethod || cur.MedianNS != 20 {
		t.Fatalf("current: %+v", cur)
	}
}

// A benchmark of a repo with timing = "harness": every measured run has a
// solve time next to its wall time, the result says so, and the history
// shows the solve times; another measurement version, so the key differs
// from a process-timed benchmark of the same code.
func TestMineBenchmarkHarness(t *testing.T) {
	r := newRig(t)
	r.e.LocalRoot = t.TempDir()
	repo := t.TempDir()
	files := map[string]string{
		"aoc.toml": "schema = 1\nexecutor = \"go\"\ntiming = \"harness\"\nbuild = 'go build -tags \"{tags}\" -o bin/{bin} ./{dir}'\nrun = \"bin/{bin} {part} {input}\"\n",
		"go.mod":   "module example.com/invented\n\ngo 1.27\n",
		"d01/main.go": `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func solve(part int, input string) (int, error) {
	sum := 0
	for _, f := range strings.Fields(input) {
		n, err := strconv.Atoi(f)
		if err != nil {
			return 0, err
		}
		sum += n
	}
	return sum, nil // day 1: part 2 multiplies by 1
}

func main() {
	part, _ := strconv.Atoi(os.Args[1])
	b, _ := os.ReadFile(os.Args[2])
	answer, err := solve(part, string(b))
	if err != nil {
		os.Exit(3)
	}
	fmt.Println(answer)
}
`,
	}
	for n, s := range files {
		p := filepath.Join(repo, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	sum, err := r.e.Do(context.Background(), Job{ID: "h", Trigger: TriggerManual, Year: 2026, Days: []int{1}, Mine: &Mine{Repo: repo, NoTeam: true}})
	if err != nil {
		t.Fatal(err)
	}
	rs, err := ReadLocal(r.e.LocalRoot, 2026, 1)
	if err != nil || len(rs) == 0 || sum.Ran != len(rs) {
		t.Fatalf("%+v: %d results %v", sum, len(rs), err)
	}
	for _, x := range rs {
		if x.Verdict != runs.Correct || x.Timing != runs.TimingHarness || x.Measurement != runs.MeasurementHarness ||
			len(x.SolveNS) == 0 || len(x.SolveNS) != len(x.WallNS) {
			t.Fatalf("result: %+v", x)
		}
		for i := range x.SolveNS {
			if x.SolveNS[i] <= 0 || x.SolveNS[i] >= x.WallNS[i] {
				t.Fatalf("solve %v, wall %v", x.SolveNS, x.WallNS)
			}
		}
		if ns, timing := x.Headline(); timing != runs.TimingHarness || &ns[0] != &x.SolveNS[0] {
			t.Fatalf("headline %v %s", ns, timing)
		}
	}
	for _, v := range History(rs, 5) {
		if v.Timing != runs.TimingHarness || v.MedianNS <= 0 || v.MedianNS >= v.WallMedianNS {
			t.Fatalf("history: %+v", v)
		}
	}
	// The process-timed key of the same code is another key.
	if k := rs[0].Key; k == Key("tree:"+rs[0].Tree, rs[0].ExecutorVersion, rs[0].Input, rs[0].Part, r.e.Profile, runs.MeasurementVersion, "") {
		t.Fatal("harness and process benchmarks share a key")
	}
}

// A stale re-bench is one job over several days with exactly the parts it
// names (Only): inputs measured for the code already are skipped, Redo
// measures named entries again, and a failure of a part that went stale
// through shared code is listed apart (Broken).
func TestMineOnlyAndRedo(t *testing.T) {
	r := newRig(t)
	r.e.LocalRoot = t.TempDir()
	mine := memberRepo(t)
	personal, _, _ := r.inputs.Personal(2026, 1)
	only := []Target{{Day: 1, Part: 1, Shared: true}, {Day: 2, Part: 2}}
	job := func(force bool, redo ...Redo) Summary {
		t.Helper()
		sum, err := r.e.Do(context.Background(), Job{ID: "j", Trigger: TriggerManual, Year: 2026, Days: []int{1, 2}, Force: force,
			Mine: &Mine{Repo: mine, Only: only, Redo: redo}})
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	if sum := job(false); sum.Ran != 4 || sum.Cached != 0 || len(sum.Broken) != 0 {
		t.Fatalf("first: %+v", sum)
	}
	for d, part := range map[int]int{1: 1, 2: 2} {
		rs, _ := ReadLocal(r.e.LocalRoot, 2026, d)
		if len(rs) != 2 || rs[0].Part != part || rs[1].Part != part {
			t.Fatalf("day %d: %+v", d, rs)
		}
	}
	if sum := job(false); sum.Ran != 0 || sum.Cached != 4 {
		t.Fatalf("again: %+v", sum)
	}
	if sum := job(false, Redo{Day: 1, Part: 1, Input: personal.ID}); sum.Ran != 1 || sum.Cached != 3 {
		t.Fatalf("redo: %+v", sum)
	}
	r.m.alter = func(string, []byte) []byte { return []byte("0\n") }
	sum := job(true)
	if len(sum.Broken) != 1 || sum.Broken[0] != "d01 p1: wrong answer after a shared-code change" {
		t.Fatalf("broken: %+v", sum.Broken)
	}
}

// A job over several days is told apart by every day's code and by its
// parts: the same stale re-bench again is a duplicate, another one is not.
func TestRequestDedupeSeveralDays(t *testing.T) {
	q := Queue{Root: t.TempDir()}
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	stale := func(only []Target, redo ...Redo) Job {
		return Job{Created: now, Trigger: TriggerManual, Year: 2026, Days: []int{2, 4}, Mine: &Mine{Repo: "/repo", Only: only, Redo: redo}}
	}
	first, err := q.Request(stale([]Target{{Day: 2, Part: 1}, {Day: 4, Part: 2, Shared: true}}))
	if err != nil || first.Duplicate || first.Job.Mine.Code == "" {
		t.Fatalf("first: %+v %v", first, err)
	}
	if r, _ := q.Request(stale([]Target{{Day: 4, Part: 2, Shared: true}, {Day: 2, Part: 1}})); !r.Duplicate || r.Job.ID != first.Job.ID {
		t.Fatalf("again: %+v", r)
	}
	if r, _ := q.Request(stale([]Target{{Day: 2, Part: 1}})); r.Duplicate {
		t.Fatalf("other parts: %+v", r)
	}
	if r, _ := q.Request(stale([]Target{{Day: 2, Part: 1}, {Day: 4, Part: 2, Shared: true}}, Redo{Day: 2, Part: 1, Input: "x"})); r.Duplicate {
		t.Fatalf("with redo: %+v", r)
	}
}
