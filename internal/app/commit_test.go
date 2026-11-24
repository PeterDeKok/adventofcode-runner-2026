package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Invented data only: a made-up input and answers.
const (
	testInput  = "7,1,9\n4,4,2\n8,0,3\n6,6,5\n"
	testAnswer = "918273"
)

type commitEnv struct {
	a     *App
	repo  string
	input inputs.Entry
	hash  string
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func newCommitEnv(t *testing.T) *commitEnv {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "no-agent.sock"))
	dir := t.TempDir()
	env := map[string]string{"AOC_DATA_DIR": dir + "/d", "AOC_CONFIG_DIR": dir + "/c", "AOC_CACHE_DIR": dir + "/x", "HOME": dir}
	unlock := calendar.Unlock(2026, 3)
	a, err := Open(Options{Getenv: func(k string) string { return env[k] }, Clock: clock.NewFake(unlock.Add(48 * time.Hour))})
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "adventofcode-2026")
	a.Config.Profile.Repo = repo
	os.MkdirAll(filepath.Join(repo, "d03"), 0o755)
	gitT(t, repo, "init", "-q", "-b", "main")
	gitT(t, repo, "config", "user.name", "Test")
	gitT(t, repo, "config", "user.email", "test@example.invalid")
	gitT(t, repo, "config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\"\n\n[shared]\npaths = [\"lib\"]\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "d03", "main.go"), []byte("package main\n"), 0o644)
	gitT(t, repo, "add", "aoc.toml")
	gitT(t, repo, "commit", "-q", "-m", "start")

	if _, err := a.Cache().Import("puzzle", 2026, 3, unlock, "test.html", []byte(`<main><article class="day-desc"><h2>--- Day 3: Invented Puzzle 3 ---</h2><p>An invented story.</p></article></main>`)); err != nil {
		t.Fatal(err)
	}
	e, err := a.Inputs.Add(2026, 3, []byte(testInput), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := solvetime.Start(a.DataDir(), 2026, 3, solvetime.Run, "", unlock.Add(25*time.Hour-12*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := a.Inputs.Accept(e, 1, testAnswer, "", unlock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, s := range []submissions.Record{
		{Year: 2026, Day: 3, Part: 1, Answer: "1", Outcome: submissions.Wrong, At: unlock.Add(30 * time.Minute)},
		{Year: 2026, Day: 3, Part: 1, Answer: "2", Outcome: submissions.Wrong, At: unlock.Add(40 * time.Minute)},
		{Year: 2026, Day: 3, Part: 1, Answer: testAnswer, Outcome: submissions.Accepted, At: unlock.Add(25*time.Hour + 3*time.Second)},
	} {
		a.Submissions.Append(s)
	}
	return &commitEnv{a: a, repo: repo, input: e, hash: repofiles.DayHash(repo, 3)}
}

func (c *commitEnv) run(wall int64, variant, code string, answer string) {
	c.a.Runs.Append(runs.Record{Year: 2026, Day: 3, Part: 1, Input: c.input.ID, InputKind: inputs.KindInput, Personal: true,
		Answer: answer, Verdict: verdict(answer), Code: code, Variant: variant, Mode: "vm-dev",
		Metrics: runs.Metrics{WallNS: runs.I64(wall), PeakRSS: runs.I64(4096)}})
}

func verdict(answer string) string {
	if answer == testAnswer {
		return runs.Correct
	}
	return runs.Wrong
}

func (c *commitEnv) plan(t *testing.T, r commit.Request) commit.Plan {
	t.Helper()
	d, err := c.a.PlanCommit(context.Background(), 2026, r)
	if err != nil {
		t.Fatal(err)
	}
	return d.Plan
}

func trailer(c commit.Commit, k string) string {
	for _, t := range c.Trailers {
		if t.Key == k {
			return t.Value
		}
	}
	return ""
}

// The Runtime is exactly this code's: its fastest correct speed run (not
// a debug run, not another code's), until a benchmark of it exists, whose
// median then wins. The other trailers come from the data dir.
func TestCommitRuntimeAndTrailers(t *testing.T) {
	c := newCommitEnv(t)
	c.run(2_000_000, "", c.hash, testAnswer)
	c.run(1_500_000, "speed", c.hash, testAnswer)
	c.run(900_000, "debug", c.hash, testAnswer)
	c.run(100_000, "speed", "othercode", testAnswer)

	p := c.plan(t, commit.Request{Day: 3})
	if p.Part != 1 || len(p.Commits) != 1 {
		t.Fatalf("plan: %+v", p)
	}
	s := p.Commits[0]
	if s.Subject() != "solution(d03:p1): Invented Puzzle 3" {
		t.Fatalf("subject %q", s.Subject())
	}
	for k, want := range map[string]string{
		"Runtime": "1.5ms", "Runtime-Method": "fastest-run", "Runtime-Executor": "vm-dev", "Peak-Memory": "4096",
		"Solve-Time": "25h0m3s", "Solve-Time-Mine": "12m3s", "Wrong-Answers": "2", "Language": "go", "Runtime-Samples": "",
	} {
		if got := trailer(s, k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if !strings.HasPrefix(trailer(s, "Runner"), "aoc ") {
		t.Errorf("Runner %q", trailer(s, "Runner"))
	}
	if codes := warningCodes(p); codes != "no_benchmark" {
		t.Fatalf("warnings: %s", codes)
	}

	b := bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true, Code: c.hash, Verdict: runs.Correct,
		Bench: "canonical", WallNS: []int64{1_300_000, 1_320_412, 1_400_000}, PeakRSS: 8192, Answers: []string{testAnswer}}
	store.AppendJSON(filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl"), b)
	p = c.plan(t, commit.Request{Day: 3})
	s = p.Commits[0]
	for k, want := range map[string]string{
		"Runtime": "1.320412ms", "Runtime-Method": "benchmark-median", "Runtime-Samples": "3", "Runtime-Gate": "canonical", "Peak-Memory": "8192", "Runtime-Executor": "",
	} {
		if got := trailer(s, k); got != want {
			t.Errorf("benchmarked: %s = %q, want %q", k, got, want)
		}
	}
	if len(p.Warnings) != 0 || p.NoBenchmark {
		t.Fatalf("benchmarked: %+v", p.Warnings)
	}

	// Made, then edited and faster: perf, Runtime-Before from git.
	d, _ := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3})
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	c.run(400_000, "speed", c.hash, testAnswer)
	p = c.plan(t, commit.Request{Day: 3, Part: 1, Note: "a map instead of a slice"})
	if p.Type != commit.TypePerf || p.Commits[0].Subject() != "perf(d03:p1): a map instead of a slice" {
		t.Fatalf("perf: %s %s", p.Type, p.Commits[0].Subject())
	}
	if trailer(p.Commits[0], "Runtime-Before") != "1.320412ms" || trailer(p.Commits[0], "Speedup") != "3.3" || trailer(p.Commits[0], "Runtime") != "400µs" {
		t.Fatalf("perf trailers: %+v", p.Commits[0].Trailers)
	}
}

func warningCodes(p commit.Plan) string {
	var s []string
	for _, w := range p.Warnings {
		s = append(s, w.Code)
	}
	return strings.Join(s, ",")
}

// A run of another code gave the accepted answer: the code changed since;
// the same code giving two answers is the determinism warning.
func TestCommitWarningsFromRuns(t *testing.T) {
	c := newCommitEnv(t)
	c.run(2_000_000, "", "oldcode", testAnswer)
	p := c.plan(t, commit.Request{Day: 3, Part: 1})
	if got := warningCodes(p); got != "code_changed,no_benchmark" || !strings.Contains(p.Warnings[0].Text, "since run #1") {
		t.Fatalf("changed: %s %+v", got, p.Warnings)
	}
	c.run(2_000_000, "", c.hash, testAnswer)
	c.run(2_000_000, "", c.hash, "111111")
	p = c.plan(t, commit.Request{Day: 3, Part: 1})
	if got := warningCodes(p); got != "no_benchmark,nondeterministic" {
		t.Fatalf("differs: %s", got)
	}
	if p := c.plan(t, commit.Request{Day: 3, Part: 2}); !strings.Contains(warningCodes(p), "not_accepted") {
		t.Fatalf("part 2: %s", warningCodes(p))
	}
}

// Your input or an accepted answer in a file to be committed is refused,
// naming the file and what it holds, never the value.
func TestCommitRefusesInputsAndAnswers(t *testing.T) {
	c := newCommitEnv(t)
	os.WriteFile(filepath.Join(c.repo, "d03", "input.txt"), []byte(testInput), 0o644)
	os.WriteFile(filepath.Join(c.repo, "d03", "main_test.go"), []byte("package main\n\n// want "+testAnswer+"\n"), 0o644)
	os.MkdirAll(filepath.Join(c.repo, "lib"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "lib", "x.go"), []byte("package lib // "+testAnswer+"\n"), 0o644)
	p := c.plan(t, commit.Request{Day: 3, Lib: "x"})
	all := strings.Join(p.Refusals, "\n")
	for _, want := range []string{
		"d03/input.txt:1 contains your input for day 3",
		"d03/main_test.go:3 contains your accepted answer to day 3 part 1",
		"lib/x.go:1 contains your accepted answer to day 3 part 1",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, testAnswer) || strings.Contains(all, "7,1,9") {
		t.Fatalf("a refusal prints the secret:\n%s", all)
	}
	d, _ := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3, Lib: "x"})
	if _, err := c.a.MakeCommits(context.Background(), d); err == nil {
		t.Fatal("a refused plan was committed")
	}
	// Unticked, they stay out, and the rest can go.
	p = c.plan(t, commit.Request{Day: 3, Exclude: []string{"d03/input.txt", "d03/main_test.go", "lib/x.go"}})
	if len(p.Refusals) != 0 || !p.Ready() {
		t.Fatalf("excluded: %v %v", p.Refusals, p.Needs)
	}
}
