package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// testMachine stands in for the VMs in these tests: it runs our own example
// code natively. Production benchmarks only ever use VMMachine.
type testMachine struct {
	gateOK bool
	runs   int
	// alter, when set, rewrites what a run on an input (its path)
	// printed: code whose answer changes between runs.
	alter func(input string, stdout []byte) []byte
	// modes are the modes builds and run VMs were given.
	modes []string
	// sessions is the calls each run VM got, in boot order.
	sessions []int
}

const testInput = "/aoc-test-input"

func (m *testMachine) Supports(name string) bool  { return name == "go" }
func (m *testMachine) GuestInput() string         { return testInput }
func (m *testMachine) Version(name string) string { return "test-" + name }
func (m *testMachine) Gate() (bool, string) {
	if m.gateOK {
		return true, ""
	}
	return false, "governor: powersave"
}
func (m *testMachine) Build(ctx context.Context, s executor.Spec) executor.Result {
	m.modes = append(m.modes, "build:"+s.Mode)
	return executor.Native{}.Run(ctx, s)
}
func (m *testMachine) StartRun(_ context.Context, s executor.Spec) (Session, error) {
	m.modes = append(m.modes, "run:"+s.Mode)
	m.sessions = append(m.sessions, 0)
	return &testSession{m: m, dir: s.Dir, n: len(m.sessions) - 1}, nil
}

type testSession struct {
	m   *testMachine
	dir string
	n   int // index in m.sessions
}

func (s *testSession) Run(ctx context.Context, o vm.RunOptions) (executor.Result, error) {
	s.m.runs++
	s.m.sessions[s.n]++
	if !o.Fresh {
		return executor.Result{}, errors.New("a benchmark call without a fresh workspace")
	}
	cmd := strings.ReplaceAll(o.Command, testInput, o.Input)
	r := executor.Native{}.Run(ctx, executor.Spec{Executor: "go", Dir: s.dir, Command: cmd, Timeout: o.Timeout, Phase: "run", Report: o.Report})
	r.ProcWall = r.Wall
	if s.m.alter != nil && r.Err == nil {
		r.Stdout = s.m.alter(o.Input, r.Stdout)
	}
	return r, nil
}
func (s *testSession) Close() error { return nil }

// memberRepo makes a git repo from the go-toml example, with edits to main.go.
func memberRepo(t *testing.T, edits ...[2]string) string {
	t.Helper()
	src, _ := filepath.Abs(filepath.Join("..", "..", "examples", "go-toml"))
	dir := filepath.Join(t.TempDir(), "member")
	os.MkdirAll(dir, 0o755)
	for _, f := range []string{"aoc.toml", "go.mod", "main.go"} {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, e := range edits {
			if f == "main.go" {
				s = strings.Replace(s, e[0], e[1], 1)
			}
		}
		os.WriteFile(filepath.Join(dir, f), []byte(s), 0o644)
	}
	teamtest.Git(t, dir, "init", "-q", "-b", "main")
	teamtest.Git(t, dir, "add", ".")
	teamtest.Git(t, dir, "commit", "-q", "-m", "solutions")
	return dir
}

const leak = "SECRET-INPUT-MARKER"

type rig struct {
	t      *testing.T
	e      *Engine
	m      *testMachine
	stats  string
	bob    string
	inputs inputs.Store
}

func newRig(t *testing.T) *rig {
	teamtest.Isolate(t)
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	ada := memberRepo(t)
	// bob: part 2 is off by one day; on day 2 he prints the input to stderr
	// and exits 3 (that output must never reach the stats repo).
	bob := memberRepo(t,
		[2]string{"sum *= day", "sum *= day + 1"},
		[2]string{"start := time.Now()", "if day == 2 {\n\t\tfmt.Fprintln(os.Stderr, string(data))\n\t\tos.Exit(3)\n\t}\n\tstart := time.Now()"})
	stats := teamtest.NewRepo(t, map[string]string{"team.toml": `schema = 1
name = "Invented"
time_limit = "30s"
[[members]]
handle = "ada"
repo = "` + ada + `"
[[members]]
handle = "bob"
repo = "` + bob + `"
[[members]]
handle = "cy"
`})
	data := t.TempDir()
	st := inputs.Store{Root: data}
	now := calendar.Unlock(2026, 2).Add(time.Hour)
	for d := 1; d <= 2; d++ {
		p := fakeaoc.Invented(d)
		for i, who := range []string{"me", "friend"} {
			in := p.Input(who) + "\n" // + a marker that must not leak
			_ = leak
			a := inputs.Answers{Kind: inputs.KindInput, Personal: i == 0}
			if i == 1 {
				a.Owner = "friend"
			}
			e, err := st.Add(2026, d, []byte(in), a)
			if err != nil {
				t.Fatal(err)
			}
			for part := 1; part <= 2; part++ {
				prov := inputs.Accepted
				if i == 1 {
					prov = inputs.Attested
				}
				st.Update(e, func(x *inputs.Answers, _ bool) error {
					x.SetPart(part, &inputs.Answer{Value: p.Answer(in, part), Provenance: prov})
					return nil
				})
			}
		}
	}
	m := &testMachine{gateOK: true}
	e := &Engine{
		Stats: &team.Repo{URL: stats, Root: filepath.Join(t.TempDir(), "team")}, Inputs: st, Machine: m,
		MachineID: "m1-abcd", Profile: "cpus=2,mem=2048", ReposRoot: filepath.Join(t.TempDir(), "repos"),
		Clock: clock.NewFake(now), Warmups: 1, Reps: 3, Rand: rand.New(rand.NewPCG(1, 2)),
	}
	return &rig{t: t, e: e, m: m, stats: stats, bob: bob, inputs: st}
}

func (r *rig) result(member string, day int) team.BenchDay {
	r.t.Helper()
	var bd team.BenchDay
	b := teamtest.Read(r.t, r.stats, "bench/m1-abcd/2026/"+member+"/d0"+string(rune('0'+day))+".json")
	if err := json.Unmarshal([]byte(b), &bd); err != nil {
		r.t.Fatal(err)
	}
	return bd
}

// Milestone 7 acceptance: a scheduled job re-runs only changed entries, and
// the results appear in every teammate's Team view.
func TestScheduledJobRerunsOnlyChangedEntries(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	sum, err := r.e.Do(ctx, Job{ID: "j1", Trigger: TriggerManual, Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	// 2 members with repos × 2 days × 2 parts × 2 inputs.
	if sum.Entries != 16 || sum.Ran != 16 || sum.Cached != 0 || !sum.Pushed || len(sum.Skipped) != 1 || !strings.Contains(sum.Skipped[0], "cy") {
		t.Fatalf("first job: %+v", sum)
	}
	if sum.Verdicts[runs.Correct] != 10 || sum.Verdicts[runs.Wrong] != 2 || sum.Verdicts[runs.Failed] != 4 {
		t.Fatalf("verdicts: %+v", sum.Verdicts)
	}
	// Each correct entry: 1 qualifying + 1 warmup + 3 measured runs.
	ada := r.result("ada", 1)
	if ada.Commit == "" || ada.Bench != "canonical" || len(ada.Results) != 4 {
		t.Fatalf("ada day 1: %+v", ada)
	}
	for _, res := range ada.Results {
		if res.Verdict != runs.Correct || len(res.WallNS) != 3 || res.Key == "" || res.Warmups != 1 || res.Measurement != runs.MeasurementVersion {
			t.Fatalf("ada result: %+v", res)
		}
	}
	bob2 := r.result("bob", 2)
	for _, res := range bob2.Results {
		if res.Verdict != runs.Failed || res.Reason != "exited with status 3" || len(res.WallNS) != 0 {
			t.Fatalf("bob day 2: %+v", res)
		}
	}
	if bob1 := r.result("bob", 1); bob1.Results[2].Verdict != runs.Wrong || bob1.Results[2].Reason != "wrong answer" {
		t.Fatalf("bob day 1: %+v", bob1.Results)
	}
	// Nothing from inputs, answers or solution output reached the stats repo.
	pushed := teamtest.Git(t, r.stats, "show", "main", "--", "bench")
	for d := 1; d <= 2; d++ {
		p := fakeaoc.Invented(d)
		in := strings.TrimSpace(p.Input("me"))
		if strings.Contains(pushed, in) || strings.Contains(pushed, `"`+p.Answer(p.Input("me")+"\n", 1)+`"`) {
			t.Fatalf("input or answer of day %d in the stats repo", d)
		}
	}
	if sig := teamtest.Git(t, r.stats, "log", "-1", "--format=%G?", "main"); sig != "N" {
		t.Fatalf("results commit signature %q, want unsigned", sig)
	}

	// Every teammate's Team view (their own clone) shows the results.
	mate := &team.Repo{URL: r.stats, Root: filepath.Join(t.TempDir(), "mate")}
	if _, err := mate.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	v := team.Build(mate, 2026, 12, calendar.Unlock(2026, 2).Add(time.Hour), "")
	if v.Bench == nil || v.Bench.Machine != "m1-abcd" {
		t.Fatalf("team view bench: %+v", v.Bench)
	}
	for _, m := range v.Members {
		want := map[string]int{"ada": 2, "bob": 2, "cy": 0}[m.Handle]
		if len(m.Bench) != want {
			t.Fatalf("%s: %d bench days, want %d", m.Handle, len(m.Bench), want)
		}
	}

	// bob fixes day 2. The scheduled job re-runs only bob's day 2.
	os.WriteFile(filepath.Join(r.bob, "main.go"), []byte(strings.Replace(mustRead(t, filepath.Join(r.bob, "main.go")), "if day == 2 {", "if day == -1 {", 1)), 0o644)
	teamtest.Git(t, r.bob, "commit", "-q", "-am", "fix day 2")
	runsBefore := r.m.runs
	sum, err = r.e.Do(ctx, Job{ID: "j2", Trigger: TriggerTimer, Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	// bob's commit changed, so all 8 of his entries have new keys; ada's 8
	// are cached.
	if sum.Cached != 8 || sum.Ran != 8 || !sum.Pushed {
		t.Fatalf("scheduled job: %+v", sum)
	}
	if got := r.m.runs - runsBefore; got > 8*5 {
		t.Fatalf("%d runs for 8 entries", got)
	}
	if bob2 := r.result("bob", 2); bob2.Results[0].Verdict != runs.Correct {
		t.Fatalf("bob day 2 after the fix: %+v", bob2.Results[0])
	}

	// Nothing changed: nothing runs, nothing is committed.
	head := teamtest.Git(t, r.stats, "rev-parse", "main")
	sum, err = r.e.Do(ctx, Job{ID: "j3", Trigger: TriggerTimer, Year: 2026})
	if err != nil || sum.Ran != 0 || sum.Cached != 16 || teamtest.Git(t, r.stats, "rev-parse", "main") != head {
		t.Fatalf("idle job: %+v %v", sum, err)
	}

	// A failing gate defers scheduled jobs; manual ones run, labelled.
	r.m.gateOK = false
	if _, err := r.e.Do(ctx, Job{ID: "j4", Trigger: TriggerTimer, Year: 2026}); !errors.Is(err, ErrDeferred) {
		t.Fatalf("scheduled job with a failing gate: %v", err)
	}
	sum, err = r.e.Do(ctx, Job{ID: "j5", Trigger: TriggerManual, Year: 2026, Members: []string{"ada"}, Days: []int{1}, Force: true})
	if err != nil || sum.Ran != 4 || !strings.HasPrefix(sum.Bench, "non-canonical") {
		t.Fatalf("forced manual job: %+v %v", sum, err)
	}
	if ada := r.result("ada", 1); !strings.HasPrefix(ada.Bench, "non-canonical") || len(ada.Results) != 4 {
		t.Fatalf("labelled result: %+v", ada)
	}
}

func mustRead(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUntrustedRepoContractLinksAreRefused(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(t.TempDir(), "cookie")
	os.WriteFile(secret, []byte("schema = 1\nrun = \"cat\"\n"), 0o600)
	os.Symlink(secret, filepath.Join(dir, "aoc.toml"))
	if _, err := loadContract(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("symlinked aoc.toml: %v", err)
	}
}

// Requests queue behind a running job instead of being refused, and a
// request equal to a queued or running job (year, day, parts, code, force)
// reports that job instead of queueing it again; so does a part a queued
// both-parts job covers.
func TestRequestDedupe(t *testing.T) {
	q := Queue{Root: t.TempDir()}
	now := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	mine := func(code string, force bool, parts ...int) Job {
		return Job{Created: now, Trigger: TriggerManual, Year: 2026, Days: []int{4}, Force: force,
			Mine: &Mine{Repo: "/repo", Parts: parts, Code: code}}
	}
	req := func(j Job) Requested {
		t.Helper()
		r, err := q.Request(j)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	p2 := req(mine("c1", false, 2))
	if p2.Duplicate || p2.Position != 1 || p2.Note() != "queued (#1)" {
		t.Fatalf("first: %+v %q", p2, p2.Note())
	}
	// p2 runs; p1 queues behind it, and asking again for p2 reports it.
	w, err := q.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Unlock()
	if j, ok, _ := w.Next(now, nil); !ok || j.ID != p2.Job.ID {
		t.Fatalf("next: %+v", j)
	}
	if r := req(mine("c1", false, 2)); !r.Duplicate || r.Job.ID != p2.Job.ID || r.Position != 0 || r.Note() != "already running" {
		t.Fatalf("p2 again: %+v %q", r, r.Note())
	}
	p1 := req(mine("c1", false, 1))
	if p1.Duplicate || p1.Position != 1 {
		t.Fatalf("p1 behind p2: %+v", p1)
	}
	if r := req(mine("c1", false, 1)); !r.Duplicate || r.Job.ID != p1.Job.ID || r.Note() != "already queued (#1)" {
		t.Fatalf("p1 again: %+v %q", r, r.Note())
	}
	// Other code, or force, is another request.
	if r := req(mine("c2", false, 1)); r.Duplicate || r.Position != 2 || r.Note() != "queued (#2)" {
		t.Fatalf("other code: %+v", r)
	}
	if r := req(mine("c1", true, 1)); r.Duplicate || r.Position != 3 {
		t.Fatalf("forced: %+v", r)
	}
	// Both parts of new code queue; a part of it is covered.
	both := req(mine("c3", false))
	if both.Duplicate || both.Position != 4 {
		t.Fatalf("both: %+v", both)
	}
	if r := req(mine("c3", false, 2)); !r.Duplicate || r.Job.ID != both.Job.ID || r.Note() != "already queued (#4)" {
		t.Fatalf("covered part: %+v", r)
	}
	if r := req(mine("c3", false, 1, 2)); !r.Duplicate || r.Job.ID != both.Job.ID {
		t.Fatalf("both parts spelled out: %+v", r)
	}
	// Team jobs: the same members and days are a duplicate.
	team := Job{Created: now, Trigger: TriggerManual, Year: 2026, Members: []string{"bo", "al"}, Days: []int{2, 1}}
	first := req(team)
	team.Members, team.Days = []string{"al", "bo"}, []int{1, 2}
	if r := req(team); !r.Duplicate || r.Job.ID != first.Job.ID {
		t.Fatalf("team again: %+v", r)
	}
	if qs, _ := q.List(Queued); len(qs) != 5 {
		t.Fatalf("%d queued, want 5", len(qs))
	}
}

func TestQueue(t *testing.T) {
	q := Queue{Root: t.TempDir()}
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	a, _ := q.Add(Job{Created: now, Trigger: TriggerManual, Year: 2026})
	b, _ := q.Add(Job{Created: now.Add(time.Second), Trigger: TriggerTimer, Year: 2026})
	w, err := q.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Lock(); !errors.Is(err, ErrBusy) {
		t.Fatalf("second worker: %v", err)
	}
	j, ok, err := w.Next(now, nil)
	if err != nil || !ok || j.ID != a.ID {
		t.Fatalf("next: %+v %v %v", j, ok, err)
	}
	if err := w.Defer(j, "gate"); err != nil {
		t.Fatal(err)
	}
	j, ok, _ = w.Next(now, map[string]bool{a.ID: true})
	if !ok || j.ID != b.ID {
		t.Fatalf("next after defer: %+v", j)
	}
	w.Finish(j, now)
	// A crashed worker's running job goes back to the queue on the next lock.
	j, _, _ = w.Next(now, nil)
	w.Unlock()
	w, _ = q.Lock()
	defer w.Unlock()
	qs, _ := q.List(Queued)
	ds, _ := q.List(Done)
	if len(qs) != 1 || qs[0].ID != a.ID || !strings.Contains(qs[0].Deferred, "requeued") || len(ds) != 1 {
		t.Fatalf("queued %+v done %+v", qs, ds)
	}
}

func TestPollCommits(t *testing.T) {
	teamtest.Isolate(t)
	a, b := memberRepo(t), memberRepo(t)
	ms := []team.Member{{Handle: "a", Repo: a}, {Handle: "b", Repo: b}, {Handle: "c"}, {Handle: "d", Repo: filepath.Join(t.TempDir(), "gone")}}
	seen := LoadSeen(t.TempDir())
	ctx := context.Background()
	changed, problems := PollCommits(ctx, ms, &seen, nil)
	if strings.Join(changed, ",") != "a,b" || len(problems) != 1 || !strings.Contains(problems[0], "d: cannot reach") {
		t.Fatalf("first poll: %v %v", changed, problems)
	}
	if changed, _ = PollCommits(ctx, ms, &seen, nil); len(changed) != 0 {
		t.Fatalf("second poll: %v", changed)
	}
	os.WriteFile(filepath.Join(b, "NOTES"), []byte("x"), 0o644)
	teamtest.Git(t, b, "add", ".")
	teamtest.Git(t, b, "commit", "-q", "-m", "more")
	if changed, _ = PollCommits(ctx, ms, &seen, nil); strings.Join(changed, ",") != "b" {
		t.Fatalf("after a commit: %v", changed)
	}
}

// fakeMode makes the test machine pass the gate while benchmark mode is on.
type fakeMode struct {
	m       *testMachine
	on, off int
}

func (f *fakeMode) On(context.Context) error  { f.on++; f.m.gateOK = true; return nil }
func (f *fakeMode) Off(context.Context) error { f.off++; f.m.gateOK = false; return nil }

// With benchmark mode, a scheduled job passes the gate on a machine that
// fails it otherwise, and the mode is switched back afterwards.
func TestBenchModeAroundScheduledJobs(t *testing.T) {
	r := newRig(t)
	r.m.gateOK = false
	q := Queue{Root: t.TempDir()}
	q.Add(Job{Created: r.e.Clock.Now(), Trigger: TriggerTimer, Year: 2026, Members: []string{"ada"}, Days: []int{1}})
	mode := &fakeMode{m: r.m}
	r.e.Mode = mode
	var got []Job
	if err := r.e.Work(context.Background(), q, func(j Job) { got = append(got, j) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Deferred != "" || got[0].Summary == nil || got[0].Summary.Ran != 4 || got[0].Summary.Bench != "canonical" {
		t.Fatalf("job: %+v", got)
	}
	if mode.on != 1 || mode.off != 1 || r.m.gateOK {
		t.Fatalf("mode on %d off %d, gate %v", mode.on, mode.off, r.m.gateOK)
	}
	// An empty queue does not touch the machine.
	r.e.Work(context.Background(), q, nil)
	if mode.on != 1 {
		t.Fatal("benchmark mode switched on for an empty queue")
	}
}

// testScript is a copy of aoc-bench-mode with its two fixed paths pointed
// into dir. The installed script reads no environment at all.
func testScript(t *testing.T, dir string) string {
	t.Helper()
	src, _ := filepath.Abs(filepath.Join("..", "..", "scripts", "aoc-bench-mode"))
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, line := range []string{"cpu=/sys/devices/system/cpu\n", "state=/run/aoc-bench-mode.state\n"} {
		if !strings.Contains(s, line) {
			t.Fatalf("script lacks the fixed line %q", line)
		}
	}
	s = strings.Replace(s, "cpu=/sys/devices/system/cpu\n", "cpu="+filepath.Join(dir, "cpu")+"\n", 1)
	s = strings.Replace(s, "state=/run/aoc-bench-mode.state\n", "state="+filepath.Join(dir, "state")+"\n", 1)
	p := filepath.Join(dir, "aoc-bench-mode")
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// The root script must not be steerable through its environment, whatever
// sudo is configured to pass (a privilege escalation otherwise).
func TestBenchModeScriptReadsNoEnvironment(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "aoc-bench-mode"))
	if err != nil {
		t.Fatal(err)
	}
	// Defaults like ${VAR:-...} are how environment overrides creep in; the
	// only one allowed is the command-line argument ${1:-}.
	src := strings.ReplaceAll(string(b), "${1:-}", "")
	for _, bad := range []string{"${AOC", "$AOC", ":-", "$HOME", "$TMPDIR", "$USER", "$PWD"} {
		if strings.Contains(src, bad) {
			t.Fatalf("aoc-bench-mode uses %q: it runs as root and must read no environment", bad)
		}
	}
}

func TestBenchModeScript(t *testing.T) {
	dir := t.TempDir()
	script := testScript(t, dir)
	cpu := filepath.Join(dir, "cpu")
	for _, c := range []string{"cpu0", "cpu1"} {
		os.MkdirAll(filepath.Join(cpu, c, "cpufreq"), 0o755)
		os.WriteFile(filepath.Join(cpu, c, "cpufreq", "scaling_governor"), []byte("powersave\n"), 0o644)
		os.WriteFile(filepath.Join(cpu, c, "cpufreq", "energy_performance_preference"), []byte("balance_power\n"), 0o644)
	}
	os.MkdirAll(filepath.Join(cpu, "intel_pstate"), 0o755)
	os.WriteFile(filepath.Join(cpu, "intel_pstate", "no_turbo"), []byte("0\n"), 0o644)
	run := func(arg string) string {
		out, err := exec.Command(script, arg).CombinedOutput()
		if err != nil && arg != "bad" {
			t.Fatalf("%s: %v %s", arg, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	read := func(p ...string) string {
		b, _ := os.ReadFile(filepath.Join(append([]string{cpu}, p...)...))
		return strings.TrimSpace(string(b))
	}
	if run("status") != "off" || run("on") != "on" || run("on") != "on" {
		t.Fatal("on/status")
	}
	if read("cpu1", "cpufreq", "scaling_governor") != "performance" || read("intel_pstate", "no_turbo") != "1" {
		t.Fatal("not switched")
	}
	if run("off") != "off" || run("status") != "off" {
		t.Fatal("off")
	}
	if read("cpu1", "cpufreq", "scaling_governor") != "powersave" || read("cpu0", "cpufreq", "energy_performance_preference") != "balance_power" || read("intel_pstate", "no_turbo") != "0" {
		t.Fatal("not restored")
	}
	if !strings.Contains(run("bad"), "usage") {
		t.Fatal("bad argument accepted")
	}

	// A setting that refuses the write (root passes [ -w ] even on read-only
	// sysfs files; a directory stands in here) is reported, and the rest
	// still switches.
	gov := filepath.Join(cpu, "cpu1", "cpufreq", "scaling_governor")
	os.Remove(gov)
	os.Mkdir(gov, 0o755)
	if out := run("on"); !strings.Contains(out, "could not set "+gov) || !strings.HasSuffix(out, "on") || read("intel_pstate", "no_turbo") != "1" {
		t.Fatalf("on with a refusing setting: %q, no_turbo %s", out, read("intel_pstate", "no_turbo"))
	}
	run("off")
	os.Remove(gov)
	os.WriteFile(gov, []byte("powersave\n"), 0o644)

	// A tampered state file can only restore the settings "on" touches,
	// with sysfs-shaped values: nothing else is written.
	victim := filepath.Join(dir, "victim")
	os.WriteFile(victim, []byte("safe\n"), 0o644)
	os.WriteFile(filepath.Join(cpu, "cpu0", "cpufreq", "other"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "state"), []byte(strings.Join([]string{
		victim + " pwned",
		filepath.Join(cpu, "cpu0", "cpufreq", "other") + " pwned",
		filepath.Join(cpu, "cpu0", "cpufreq", "..", "..", "cpu1", "cpufreq", "scaling_governor") + " pwned",
		filepath.Join(cpu, "cpu1", "cpufreq", "scaling_governor") + " bad;value",
		filepath.Join(cpu, "cpu1", "cpufreq", "scaling_governor") + " schedutil",
	}, "\n")+"\n"), 0o600)
	run("off")
	if read("..", "victim") != "safe" || read("cpu0", "cpufreq", "other") != "x" || read("cpu1", "cpufreq", "scaling_governor") != "schedutil" {
		t.Fatalf("tampered state: victim %q, other %q, governor %q", read("..", "victim"), read("cpu0", "cpufreq", "other"), read("cpu1", "cpufreq", "scaling_governor"))
	}
	// A symlinked state file is refused.
	os.Symlink(victim, filepath.Join(dir, "state"))
	if out, err := exec.Command(script, "off").CombinedOutput(); err == nil || !strings.Contains(string(out), "symlink") {
		t.Fatalf("symlinked state: %v %s", err, out)
	}
}

// A member can pin another solution for the board; it is benchmarked and
// recorded, under its own cache keys. Main keeps the keys it had before
// solutions existed.
func TestBenchPinnedSolution(t *testing.T) {
	if Key("c", "v", "i", 1, "p", 3, "") != Key("c", "v", "i", 1, "p", 3, "main") {
		t.Fatal("main changed its cache key")
	}
	r := newRig(t)
	ctx := context.Background()
	os.MkdirAll(filepath.Join(r.bob, "d01"), 0o755)
	os.WriteFile(filepath.Join(r.bob, "d01", "aoc.toml"), []byte(`schema = 1
bench = "fast"
[solution.fast]
build = "go build -o bin/fast ."
run = "bin/fast {day} {part} {input}"
`), 0o644)
	teamtest.Git(t, r.bob, "add", ".")
	teamtest.Git(t, r.bob, "commit", "-q", "-m", "pin fast")
	if _, err := r.e.Do(ctx, Job{ID: "p1", Trigger: TriggerManual, Year: 2026, Members: []string{"bob"}, Days: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	b1 := r.result("bob", 1)
	if b1.Solution != "fast" || len(b1.Results) != 4 || b1.Results[0].Verdict != runs.Correct {
		t.Fatalf("pinned day: %+v", b1)
	}
	want := Key(b1.Commit, "test-go", b1.Results[0].Input, b1.Results[0].Part, "cpus=2,mem=2048", runs.MeasurementVersion, "fast")
	if b1.Results[0].Key != want {
		t.Fatal("the cache key does not include the solution")
	}
	if b2 := r.result("bob", 2); b2.Solution != "" {
		t.Fatalf("day 2 has no pin: %+v", b2.Solution)
	}
	// A pin naming no declared solution fails its entries with a fixed reason.
	os.WriteFile(filepath.Join(r.bob, "d01", "aoc.toml"), []byte("schema = 1\nbench = \"ghost\"\n"), 0o644)
	teamtest.Git(t, r.bob, "commit", "-q", "-am", "bad pin")
	if _, err := r.e.Do(ctx, Job{ID: "p2", Trigger: TriggerManual, Year: 2026, Members: []string{"bob"}, Days: []int{1}}); err != nil {
		t.Fatal(err)
	}
	if b1 := r.result("bob", 1); b1.Results[0].Reason != "bench pin is not a declared solution" {
		t.Fatalf("bad pin: %+v", b1.Results[0])
	}
}

// Warmups warm the VM that measures (protocol 2): each measured round boots
// one fresh run VM per entry, makes the warmup calls in it and then the
// measured call, each in a fresh workspace. The qualifying round still runs
// every entry of a build once in one VM.
func TestWarmupsShareTheMeasuredVM(t *testing.T) {
	r := newRig(t)
	r.e.Warmups, r.e.Reps = 2, 3
	if _, err := r.e.Do(context.Background(), Job{ID: "w", Trigger: TriggerManual, Year: 2026, Members: []string{"ada"}, Days: []int{1}}); err != nil {
		t.Fatal(err)
	}
	// ada day 1: 4 entries (2 parts × 2 inputs) of one build.
	want := []int{4}
	for i := 0; i < 3*4; i++ {
		want = append(want, 1+2)
	}
	if fmt.Sprint(r.m.sessions) != fmt.Sprint(want) {
		t.Fatalf("calls per run VM %v, want %v", r.m.sessions, want)
	}
	for _, res := range r.result("ada", 1).Results {
		if res.Verdict != runs.Correct || len(res.WallNS) != 3 || res.Warmups != 2 || res.Protocol != Protocol {
			t.Fatalf("result: %+v", res)
		}
	}
}

// The protocol is part of every cache key, so results measured by the
// older protocol (a VM per warmup) are measured again.
func TestProtocolInCacheKey(t *testing.T) {
	legacy := func(parts ...string) string {
		h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
		return hex.EncodeToString(h[:12])
	}
	if Key("c", "v", "i", 1, "p", 1, "") == legacy("c", "v", "i", "1", "p", "1") {
		t.Fatal("a key of the older protocol is still valid")
	}
	if Key("c", "v", "i", 1, "p", 1, "") == Key("c", "v", "i", 1, "p", 2, "") {
		t.Fatal("the measurement is not in the key")
	}
}

// A queue tells the stale re-bench's parts from the ones benchmarked
// anyway (aoc bench -stale -all).
func TestWhatStaleAndAnyway(t *testing.T) {
	j := Job{Year: 2026, Days: []int{2, 8}, Mine: &Mine{Only: []Target{{Day: 2, Part: 1, Shared: true}, {Day: 8, Part: 1, Anyway: true}, {Day: 8, Part: 2, Anyway: true}}}}
	if got := j.What(); got != "2026 days 2,8 · 1 stale part · 2 benched anyway" {
		t.Fatalf("%q", got)
	}
	j.Mine.Only = j.Mine.Only[1:]
	if got := j.What(); got != "2026 days 2,8 · 2 benched anyway" {
		t.Fatalf("%q", got)
	}
}
