package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// The year's stale re-bench against a real repo: a benchmark of the code
// now is current; a lib change makes it stale ("lib"), a config change
// says "shared code"; own code with uncommitted changes is left out only
// at commit time; an older result without own_code is decided by git.
func TestStaleBench(t *testing.T) {
	c := newCommitEnv(t)
	os.MkdirAll(filepath.Join(c.repo, "lib"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib\n"), 0o644)
	gitT(t, c.repo, "add", "-A")
	gitT(t, c.repo, "commit", "-q", "-m", "day 3")
	head := strings.TrimSpace(gitT(t, c.repo, "rev-parse", "HEAD"))
	ct, err := contract.Find(c.repo)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl")
	add := func(own string, dirty bool, code ...string) {
		h := repofiles.DayHash(c.repo, 3)
		if len(code) > 0 {
			h = code[0]
		}
		store.AppendJSON(path, bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true,
			Commit: head, Dirty: dirty, Code: h, OwnCode: own, Verdict: runs.Correct, Bench: "canonical",
			WallNS: []int64{1, 1, 1}, Protocol: bench.Protocol, Answers: []string{testAnswer}})
	}
	plan := func(o stale.Options) Stale {
		t.Helper()
		s, err := c.a.StaleBench(2026, o)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Solved, never benchmarked: not current, benchmarked only with -all.
	// Part 2 is not solved: listed (second) as such, never counted.
	s := plan(stale.Options{})
	if s.Parts != 0 || s.NotCurrent != 1 || s.AllParts != 1 || len(s.Excluded) != 2 || s.Excluded[0].Code != stale.NeverBenched || s.Excluded[1].Code != stale.NotSolved ||
		s.AllSummary != "1 part over 1 day (all benched anyway), 1 measurement" || s.AllEstimate <= 0 {
		t.Fatalf("never benched: %+v", s)
	}
	if j, err := c.a.StaleJob(s); err != nil || len(j.Mine.Only) != 0 {
		t.Fatalf("job without -all: %+v %v", j.Mine, err)
	}
	s = plan(stale.Options{All: true})
	if j, err := c.a.StaleJob(s); err != nil || !reflect.DeepEqual(j.Days, []int{3}) || !reflect.DeepEqual(j.Mine.Only, []bench.Target{{Day: 3, Part: 1, Anyway: true}}) ||
		!strings.HasPrefix(s.Confirm(), "Benchmark 1 part over 1 day (all benched anyway), 1 measurement, ~") {
		t.Fatalf("-all job: %+v %v %q", j.Mine, err, s.Confirm())
	}

	add(repofiles.ContractOwnHash(ct, 3), false)
	if s := plan(stale.Options{}); s.Parts != 0 || s.Summary != "nothing is stale" || s.NotCurrent != 0 {
		t.Fatalf("current: %+v", s)
	}
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster\n"), 0o644)
	s = plan(stale.Options{})
	if s.Parts != 1 || s.Word != "lib" || s.Summary != "1 part over 1 day, 1 measurement" || !strings.HasPrefix(s.Units[0].Why, "lib changed") || s.Estimate <= 0 {
		t.Fatalf("lib: %+v", s)
	}
	if !strings.HasPrefix(s.Confirm(), "Re-bench 1 part over 1 day, 1 measurement, ~") {
		t.Fatalf("confirm %q", s.Confirm())
	}
	j, err := c.a.StaleJob(s)
	if err != nil || !reflect.DeepEqual(j.Days, []int{3}) || !reflect.DeepEqual(j.Mine.Only, []bench.Target{{Day: 3, Part: 1, Shared: true}}) {
		t.Fatalf("job: %+v %v", j, err)
	}
	os.WriteFile(filepath.Join(c.repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\" # edited\n\n[shared]\npaths = [\"lib\"]\n"), 0o644)
	if s := plan(stale.Options{}); s.Parts != 1 || s.Word != "shared code" {
		t.Fatalf("config: %+v", s)
	}

	// Own code changed and measured dirty, then shared code: stale, but not
	// at commit time.
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // edited\n"), 0o644)
	add(repofiles.ContractOwnHash(ct, 3), true)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib // faster still\n"), 0o644)
	if s := plan(stale.Options{}); s.Parts != 1 {
		t.Fatalf("dirty own code: %+v", s)
	}
	if s := plan(stale.Options{Commit: true}); s.Parts != 0 || len(s.Excluded) != 2 || s.Excluded[0].Code != stale.Uncommitted {
		t.Fatalf("commit time: %+v", s)
	}

	// An older result without own_code from a clean commit: git decides.
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main\n"), 0o644)
	add("", false, "older-code")
	if s := plan(stale.Options{}); s.Parts != 1 || s.Unknown != 0 {
		t.Fatalf("old result, own code as committed: %+v", s)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // edited again\n"), 0o644)
	if s := plan(stale.Options{}); s.Parts != 0 || len(s.Excluded) != 2 || s.Excluded[0].Code != stale.OwnChanged {
		t.Fatalf("old result, own code changed: %+v", s)
	}
}
