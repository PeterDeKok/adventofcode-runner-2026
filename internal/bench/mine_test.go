package bench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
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
		if !sameRepo(same[0], u) {
			t.Errorf("%s != %s (%s vs %s)", same[0], u, repoID(same[0]), repoID(u))
		}
	}
	if sameRepo("git@github.com:peter/aoc.git", "git@github.com:peter/aoc-2025.git") || sameRepo("/tmp/a", "/tmp/b") {
		t.Error("different repos match")
	}
}
