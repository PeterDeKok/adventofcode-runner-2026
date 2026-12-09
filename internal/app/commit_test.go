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

// Invented data only: a made-up input (long enough to be looked for
// verbatim) and answers.
const (
	testInput   = "7,1,9\n4,4,2\n8,0,3\n6,6,5\n3,9,1\n2,2,8\n"
	testAnswer  = "918273"
	testAnswer2 = "4455"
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

	// Made, then edited and faster in a dev run: a benchmark before and a
	// dev run now do not compare, so no perf suggestion, no Speedup, and
	// the plan says to bench first.
	d, _ := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3})
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	c.run(400_000, "speed", c.hash, testAnswer)
	p = c.plan(t, commit.Request{Day: 3, Part: 1, Note: "a map instead of a slice"})
	if p.Suggested == commit.TypePerf || !strings.Contains(p.SpeedupHint, "bench first to get a Speedup (aoc bench 3 -p 1)") {
		t.Fatalf("dev run vs benchmark: %s %q", p.Suggested, p.SpeedupHint)
	}
	p = c.plan(t, commit.Request{Day: 3, Part: 1, Type: commit.TypePerf, Note: "a map instead of a slice"})
	if trailer(p.Commits[0], "Runtime-Before") != "1.320412ms" || trailer(p.Commits[0], "Speedup") != "" || trailer(p.Commits[0], "Runtime") != "400µs" {
		t.Fatalf("perf of a dev run: %+v", p.Commits[0].Trailers)
	}

	// Benchmarked: perf, Runtime-Before from git, and the Speedup.
	b.Code, b.WallNS = c.hash, []int64{390_000, 400_000, 410_000}
	store.AppendJSON(filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl"), b)
	p = c.plan(t, commit.Request{Day: 3, Part: 1, Note: "a map instead of a slice"})
	if p.Type != commit.TypePerf || p.Commits[0].Subject() != "perf(d03:p1): a map instead of a slice" {
		t.Fatalf("perf: %s %s", p.Type, p.Commits[0].Subject())
	}
	if trailer(p.Commits[0], "Runtime-Before") != "1.320412ms" || trailer(p.Commits[0], "Speedup") != "3.3" || trailer(p.Commits[0], "Runtime") != "400µs" {
		t.Fatalf("perf trailers: %+v", p.Commits[0].Trailers)
	}
}

// Harness-timed runs and benchmarks (aoc.toml timing = "harness") give the
// Runtime their solve time, and say so in Runtime-Method; a solve time
// beats any process time as the fastest run, and is never the
// Runtime-Before of a process time.
func TestCommitRuntimeSolveTime(t *testing.T) {
	c := newCommitEnv(t)
	c.run(1_000_000, "speed", c.hash, testAnswer) // process-timed, and faster as a process
	c.a.Runs.Append(runs.Record{Year: 2026, Day: 3, Part: 1, Input: c.input.ID, InputKind: inputs.KindInput, Personal: true,
		Answer: testAnswer, Verdict: runs.Correct, Code: c.hash, Variant: "speed", Mode: "vm-dev", Timing: runs.TimingHarness,
		Metrics: runs.Metrics{WallNS: runs.I64(1_200_000), SolveNS: runs.I64(1_500)}})
	s := c.plan(t, commit.Request{Day: 3}).Commits[0]
	if trailer(s, "Runtime") != "1.5µs" || trailer(s, "Runtime-Method") != commit.MethodFastestSolve {
		t.Fatalf("fastest: %+v", s.Trailers)
	}

	b := bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true, Code: c.hash, Verdict: runs.Correct,
		Bench: "canonical", WallNS: []int64{1_300_000, 1_320_412, 1_400_000}, SolveNS: []int64{1_700, 1_600, 1_650}, Timing: runs.TimingHarness,
		Measurement: runs.MeasurementHarness, Answers: []string{testAnswer}}
	store.AppendJSON(filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl"), b)
	s = c.plan(t, commit.Request{Day: 3}).Commits[0]
	if trailer(s, "Runtime") != "1.65µs" || trailer(s, "Runtime-Method") != commit.MethodBenchmarkSolve || trailer(s, "Runtime-Samples") != "3" {
		t.Fatalf("benchmarked: %+v", s.Trailers)
	}
	d, _ := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3})
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	// New code timed as a process only: no Runtime-Before (the last one
	// is a solve time), so no perf.
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // other\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	c.run(400_000, "speed", c.hash, testAnswer)
	p := c.plan(t, commit.Request{Day: 3, Part: 1, Note: "rewritten"})
	if p.Type == commit.TypePerf || (len(p.Commits) > 0 && trailer(p.Commits[0], "Runtime-Before") != "") {
		t.Fatalf("process vs solve: %+v", p)
	}
}

// The Runtime follows the rule every view does (besttime.Part): a
// nondeterministic benchmark of the code never counts, an older one of the
// same code takes its place, else the fastest run; a non-canonical one
// counts with its gate.
func TestCommitRuntimeWhichBenchmarks(t *testing.T) {
	path := func(c *commitEnv) string { return filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl") }
	bn := func(c *commitEnv, wall int64, gate string, answers ...string) {
		store.AppendJSON(path(c), bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 3, Part: 1, Input: c.input.ID, Personal: true,
			Code: c.hash, Verdict: runs.Correct, Bench: gate, WallNS: []int64{wall, wall, wall}, Answers: answers})
	}
	for _, tc := range []struct {
		name               string
		setup              func(c *commitEnv)
		runtime, method    string
		gate, samples, run string
	}{
		{"nondeterministic only: the fastest run", func(c *commitEnv) {
			bn(c, 900_000, "canonical", testAnswer, "1", testAnswer)
		}, "1.5ms", commit.MethodFastest, "", "", "vm-dev"},
		{"nondeterministic newest: the older benchmark of the code", func(c *commitEnv) {
			bn(c, 2_000_000, "canonical", testAnswer, testAnswer)
			bn(c, 900_000, "canonical", testAnswer, "1", testAnswer)
		}, "2ms", commit.MethodBenchmark, commit.GateCanonical, "3", ""},
		{"non-canonical counts, with its gate", func(c *commitEnv) {
			bn(c, 2_500_000, "non-canonical: turbo on", testAnswer, testAnswer)
		}, "2.5ms", commit.MethodBenchmark, commit.GateNon, "3", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCommitEnv(t)
			c.run(1_500_000, "speed", c.hash, testAnswer)
			tc.setup(c)
			s := c.plan(t, commit.Request{Day: 3}).Commits[0]
			for k, want := range map[string]string{"Runtime": tc.runtime, "Runtime-Method": tc.method, "Runtime-Gate": tc.gate,
				"Runtime-Samples": tc.samples, "Runtime-Executor": tc.run} {
				if got := trailer(s, k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
		})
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

// Your input in a file to be committed is refused; an accepted answer as
// a token is the contains_answer warning, which can be acknowledged (a
// constant can equal it by chance). Both name the file and what it holds,
// never the value.
func TestCommitInputsRefusedAnswersWarned(t *testing.T) {
	c := newCommitEnv(t)
	os.WriteFile(filepath.Join(c.repo, "d03", "input.txt"), []byte(testInput), 0o644)
	os.WriteFile(filepath.Join(c.repo, "d03", "main_test.go"), []byte("package main\n\n// want "+testAnswer+"\n"), 0o644)
	os.MkdirAll(filepath.Join(c.repo, "lib"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "lib", "x.go"), []byte("package lib // "+testAnswer+"\n"), 0o644)
	p := c.plan(t, commit.Request{Day: 3, Lib: "x"})
	if len(p.Refusals) != 1 || p.Refusals[0] != "d03/input.txt:1 contains your input for day 3: inputs never go into a commit" {
		t.Fatalf("refusals: %v", p.Refusals)
	}
	var warned []string
	for _, w := range p.Warnings {
		if w.Code == commit.WarnContainsAnswer {
			warned = append(warned, w.Text)
		}
	}
	all := strings.Join(warned, "\n")
	for _, want := range []string{
		"d03/main_test.go:3 contains your accepted answer to day 3 part 1",
		"lib/x.go:1 contains your accepted answer to day 3 part 1",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if s := all + strings.Join(p.Refusals, ""); strings.Contains(s, testAnswer) || strings.Contains(s, "7,1,9") {
		t.Fatalf("the secret is printed:\n%s", s)
	}
	d, _ := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3, Lib: "x"})
	if _, err := c.a.MakeCommits(context.Background(), d); err == nil {
		t.Fatal("a refused plan was committed")
	}
	// The input unticked: only warnings are left, so it can go.
	p = c.plan(t, commit.Request{Day: 3, Lib: "x", Exclude: []string{"d03/input.txt"}})
	if len(p.Refusals) != 0 || !p.Ready() || !strings.Contains(warningCodes(p), "contains_answer") {
		t.Fatalf("input excluded: %v %v %s", p.Refusals, p.Needs, warningCodes(p))
	}
}

// Part 2 of a day never committed: one solution(d03) commit with every
// file of the day and each accepted part's trailers under its prefix. A
// perf of part 2 then reads its Runtime-Before from P2-Runtime; a measure
// commit records part 1 later, empty, and is read back the same way.
func TestCommitDayThenPerfThenMeasure(t *testing.T) {
	c := newCommitEnv(t)
	unlock := calendar.Unlock(2026, 3)
	if err := c.a.Inputs.Accept(c.input, 2, testAnswer2, "", unlock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	c.a.Submissions.Append(submissions.Record{Year: 2026, Day: 3, Part: 2, Answer: testAnswer2, Outcome: submissions.Accepted, At: unlock.Add(26 * time.Hour)})
	benchOf := func(part int, ns ...int64) {
		b := bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 3, Part: part, Input: c.input.ID, Personal: true, Code: c.hash, Verdict: runs.Correct,
			Bench: "non-canonical", WallNS: ns, PeakRSS: 8192}
		store.AppendJSON(filepath.Join(c.a.DataDir(), "bench", "mine", "2026", "d03.jsonl"), b)
	}
	benchOf(1, 1_000_000, 1_100_000, 1_200_000)
	benchOf(2, 5_000_000, 5_000_000, 5_000_000)
	os.WriteFile(filepath.Join(c.repo, "d03", "util.go"), []byte("package main\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	benchOf(1, 1_000_000, 1_100_000, 1_200_000)
	benchOf(2, 5_000_000, 5_000_000, 5_000_000)

	d, err := c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3})
	if err != nil {
		t.Fatal(err)
	}
	if p := d.Plan; p.Part != 2 || p.Type != commit.TypeSolution || len(p.Commits) != 1 || p.Commits[0].Subject() != "solution(d03): Invented Puzzle 3" || len(p.Commits[0].Files) != 2 {
		t.Fatalf("day plan: %+v", p)
	}
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	msg := gitT(t, c.repo, "log", "-1", "--format=%B")
	for _, want := range []string{"\nP1-Runtime: 1.1ms\n", "\nP1-Wrong-Answers: 2\n", "\nP2-Runtime: 5ms\n", "\nP2-Solve-Time: 26h0m0s\n", "\nLanguage: go\n"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "\nRuntime:") || strings.Count(msg, "Language:") != 1 {
		t.Fatalf("plain part keys in a day commit:\n%s", msg)
	}
	if v := strings.TrimSpace(gitT(t, c.repo, "log", "-1", "--format=%(trailers:key=P2-Runtime,valueonly)")); v != "5ms" {
		t.Fatalf("git reads P2-Runtime: %q", v)
	}

	// Both parts committed: nothing suggests solution again, and a faster
	// part 2 is perf against P2-Runtime.
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	benchOf(2, 2_000_000, 2_000_000, 2_000_000)
	p := c.plan(t, commit.Request{Day: 3, Part: 2, Note: "a map"})
	if p.Type != commit.TypePerf || p.Commits[0].Subject() != "perf(d03:p2): a map" || trailer(p.Commits[0], "Runtime-Before") != "5ms" || trailer(p.Commits[0], "Speedup") != "2.5" {
		t.Fatalf("perf: %s %+v", p.Type, p.Commits)
	}
	if p := c.plan(t, commit.Request{Day: 3, Part: 1}); p.Type != "" || p.Suggested != "" || len(p.Commits) != 0 {
		t.Fatalf("part 1, no rule: %s", p.Type)
	}

	// measure part 1: empty, its own trailers, read back as part 1's.
	benchOf(1, 700_000, 700_000, 700_000)
	d, err = c.a.PlanCommit(context.Background(), 2026, commit.Request{Day: 3, Part: 1, Type: commit.TypeMeasure})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Plan.Ready() || len(d.Plan.Others) != 1 || d.Plan.Others[0].Path != "d03/main.go" {
		t.Fatalf("measure: %+v", d.Plan)
	}
	if _, err := c.a.MakeCommits(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if s := gitT(t, c.repo, "status", "--porcelain"); s != " M d03/main.go\n" {
		t.Fatalf("measure took files: %q", s)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster still\n"), 0o644)
	c.hash = repofiles.DayHash(c.repo, 3)
	benchOf(1, 100_000, 100_000, 100_000)
	if p := c.plan(t, commit.Request{Day: 3, Part: 1, Note: "x"}); p.Type != commit.TypePerf || trailer(p.Commits[0], "Runtime-Before") != "700µs" {
		t.Fatalf("perf after measure: %s %+v", p.Type, p.Commits)
	}
}

// The catch-up in a repo without commits (the index has a file staged
// already): the skeleton first, then each waiting day with the trailers
// the single flow gives it, made by plain git commits; the status then
// reads it all back from git, and sees a change since.
func TestCatchUpUnbornRepo(t *testing.T) {
	c := newCommitEnv(t)
	gitT(t, c.repo, "update-ref", "-d", "HEAD")
	os.WriteFile(filepath.Join(c.repo, "go.mod"), []byte("module example.invalid/aoc\n"), 0o644)
	os.MkdirAll(filepath.Join(c.repo, "lib"), 0o755)
	os.WriteFile(filepath.Join(c.repo, "lib", "grid.go"), []byte("package lib\n"), 0o644)

	d, err := c.a.PlanCatchUp(context.Background(), 2026, commit.Request{})
	if err != nil {
		t.Fatal(err)
	}
	p := d.Plan
	var subjects []string
	for _, cm := range p.Commits {
		subjects = append(subjects, cm.Subject())
	}
	if got := strings.Join(subjects, " | "); got != "repo: initial skeleton | solution(d03:p1): Invented Puzzle 3" || len(p.Refusals) != 0 || len(p.Needs) != 0 {
		t.Fatalf("plan: %s %v %v", got, p.Refusals, p.Needs)
	}
	if trailer(p.Commits[1], "Wrong-Answers") != "2" || trailer(p.Commits[1], "Solve-Time") != "25h0m3s" {
		t.Fatalf("trailers: %+v", p.Commits[1].Trailers)
	}
	if days, unborn, err := c.a.CommitStatus(context.Background(), 2026); err != nil || !unborn || days[2].Committed(1) != "" {
		t.Fatalf("before: %+v %v %v", days, unborn, err)
	}
	made, err := c.a.MakeCommits(context.Background(), d)
	if err != nil || len(made) != 2 {
		t.Fatalf("made %+v: %v", made, err)
	}
	if s := gitT(t, c.repo, "status", "--porcelain"); s != "" {
		t.Fatalf("left: %q", s)
	}
	if got := gitT(t, c.repo, "log", "--format=%s", "--name-only", "--reverse"); got != "repo: initial skeleton\n\naoc.toml\ngo.mod\nlib/grid.go\nsolution(d03:p1): Invented Puzzle 3\n\nd03/main.go\n" {
		t.Fatalf("log:\n%s", got)
	}
	days, unborn, err := c.a.CommitStatus(context.Background(), 2026)
	if err != nil || unborn || days[2].Committed(1) != made[1].Hash || days[2].Mark(1) != "✓" || days[2].Mark(2) != "–" {
		t.Fatalf("after: %+v %v %v", days[2], unborn, err)
	}
	os.WriteFile(filepath.Join(c.repo, "d03", "main.go"), []byte("package main // faster\n"), 0o644)
	if days, _, _ := c.a.CommitStatus(context.Background(), 2026); days[2].Mark(1) != "~" {
		t.Fatalf("changed since: %+v", days[2])
	}
	// Nothing waiting any more.
	if d, err := c.a.PlanCatchUp(context.Background(), 2026, commit.Request{}); err != nil || d.Plan.Ready() {
		t.Fatalf("again: %+v %v", d.Plan, err)
	}
}

// The daemon's SSH_AUTH_SOCK (systemd's) may be an agent without the signing
// key: commits use the profile's agent, as the cookie does.
func TestGitEnvUsesTheProfilesAgent(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "/elsewhere/agent")
	a := &App{}
	if env := a.gitEnv(); env != nil {
		t.Fatalf("no agent in the profile: git's environment as is, got %d vars", len(env))
	}
	a.Config.Profile.Secret.AgentSocket = "/vault/agent.sock"
	var socks []string
	for _, kv := range a.gitEnv() {
		if strings.HasPrefix(kv, "SSH_AUTH_SOCK=") {
			socks = append(socks, kv)
		}
	}
	if len(socks) != 1 || socks[0] != "SSH_AUTH_SOCK=/vault/agent.sock" {
		t.Fatalf("SSH_AUTH_SOCK = %v, want only the profile's", socks)
	}
}
