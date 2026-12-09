package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
)

const year, day = 2026, 4

type fixture struct {
	r       *Runner
	store   inputs.Store
	sample  inputs.Entry
	input   inputs.Entry
	puzzle  fakeaoc.Puzzle
	content string
}

// newFixture stores an invented personal input and the invented sample (as a
// suggestion) for day 4.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	st := inputs.Store{Root: dir}
	fp := fakeaoc.Invented(day)
	content := fp.Input("test-session")
	in, err := st.Add(year, day, []byte(content), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	page := `<article class="day-desc"><h2>--- Day 4: x ---</h2>` + fp.Part1HTML + `</article><article class="day-desc"><h2>--- Part Two ---</h2>` + fp.Part2HTML + `</article>`
	sm, err := st.Suggest(year, day, puzzle.Parse([]byte(page)).Samples(), "", time.Now())
	if err != nil || len(sm) != 2 {
		t.Fatalf("samples: %v %v", sm, err)
	}
	return &fixture{
		r: &Runner{
			Inputs: st, Runs: runs.Log{Root: dir}, Exec: executor.Native{}, Clock: clock.Real{},
			DataDir: dir, Timeout: 2 * time.Minute,
		},
		store: st, sample: sm[0], input: in, puzzle: fp, content: content,
	}
}

func examples(t *testing.T) map[string]string {
	t.Helper()
	root, _ := filepath.Abs(filepath.Join("..", "..", "examples"))
	out := map[string]string{}
	for _, name := range []string{"go-toml", "go-make", "node-toml", "node-make"} {
		tool := strings.Split(name, "-")[0]
		if _, err := exec.LookPath(tool); err != nil {
			t.Logf("skipping %s: %s not installed", name, tool)
			continue
		}
		out[name] = filepath.Join(root, name)
	}
	if len(out) == 0 {
		t.Skip("neither go nor node available")
	}
	return out
}

// Milestone 2 "done when" (part): a Go and a Node example repo run in both
// contract forms.
func TestExampleReposRunInBothForms(t *testing.T) {
	for name, repo := range examples(t) {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if err := f.store.Confirm(f.sample, 1, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			for part := 1; part <= 2; part++ {
				out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: part, RepoDir: repo})
				if err != nil {
					t.Fatal(err)
				}
				if out.Blocked || len(out.Samples) != 1 || out.Samples[0].Verdict != runs.Correct {
					t.Fatalf("part %d samples: %+v", part, out.Samples)
				}
				if len(out.Main) != 1 {
					t.Fatalf("part %d: no personal run", part)
				}
				m := out.Main[0]
				want := f.puzzle.Answer(f.content, part)
				if m.Answer != want || m.Verdict != runs.Unverified {
					t.Fatalf("part %d: %+v (want answer %s, unverified)", part, m, want)
				}
				if m.Metrics.WallNS == nil || m.Metrics.UserNS == nil || m.Metrics.PeakRSS == nil || m.Metrics.SelfNS == nil {
					t.Fatalf("part %d metrics missing: %+v", part, m.Metrics)
				}
				if m.At.IsZero() || time.Since(m.At) > time.Minute {
					t.Fatalf("part %d: run not timestamped: %v", part, m.At)
				}
				if m.Executor == "" || m.Form == "" || m.MeasurementVersion != runs.MeasurementVersion {
					t.Fatalf("part %d provenance missing: %+v", part, m)
				}
			}
			// Once AoC accepted the answer, a new run is judged correct and the
			// earlier unverified run re-judges as correct too.
			want := f.puzzle.Answer(f.content, 1)
			if err := f.store.Accept(f.input, 1, want, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo})
			if err != nil || out.Main[0].Verdict != runs.Correct {
				t.Fatalf("after accept: %+v %v", out.Main, err)
			}
			all, _, _ := f.r.Runs.Read(year, day)
			in, _ := f.store.Find(year, day, f.input.ID)
			for _, rec := range all {
				if rec.Personal && rec.Part == 1 && runs.Rejudge(rec, in.Answers).Verdict != runs.Correct {
					t.Fatalf("rejudge: %+v", rec)
				}
			}
		})
	}
}

// Milestone 2 "done when" (part): a failing confirmed sample blocks the
// personal run; a failing unconfirmed one only warns.
func TestSampleGate(t *testing.T) {
	repo := examples(t)["go-toml"]
	if repo == "" {
		t.Skip("go not available")
	}
	f := newFixture(t)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo})
	if err != nil || out.Blocked || len(out.Main) != 1 {
		t.Fatalf("suggested sample must not gate: %+v %v", out, err)
	}
	if err := f.store.Confirm(f.sample, 1, "999", time.Now()); err != nil {
		t.Fatal(err)
	}
	out, err = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Blocked || len(out.Main) != 0 || out.Samples[0].Verdict != runs.Wrong || !out.Samples[0].Gate {
		t.Fatalf("confirmed failing sample did not block: %+v", out)
	}
	// Part 2's suggestion is unconfirmed and wrong: warns, runs anyway.
	in, _ := f.store.Find(year, day, f.sample.ID)
	if err := f.store.Update(in, func(a *inputs.Answers, _ bool) error {
		a.P2.Value = "1"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 2, RepoDir: repo})
	if out.Blocked || out.Unconfirmed != 1 || len(out.Main) != 1 {
		t.Fatalf("unconfirmed sample should warn only: %+v", out)
	}
}

func TestFailedVerdicts(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nrun = \"echo 1\"\n"), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if err != nil || out.Main[0].Verdict != runs.Failed || !strings.Contains(out.Main[0].Reason, "no executor declared") {
		t.Fatalf("%+v %v", out.Main, err)
	}
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nbuild = \"exit 1\"\nrun = \"echo 1\"\n"), 0o644)
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, SamplesOnly: true})
	if len(out.Samples) != 1 || out.Samples[0].Verdict != runs.Failed || !strings.Contains(out.Samples[0].Reason, "build error") {
		t.Fatalf("%+v", out.Samples)
	}
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"sleep 5\"\n"), 0o644)
	f.r.Timeout = 100 * time.Millisecond
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if out.Main[0].Verdict != runs.TimedOut {
		t.Fatalf("%+v", out.Main)
	}
}

func TestLintFindsCommittedInputs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	f := newFixture(t)
	repo := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(repo, "data.txt"), []byte(f.content), 0o644)
	os.WriteFile(filepath.Join(repo, "input.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(repo, "ok.go"), []byte("package x"), 0o644)
	os.MkdirAll(filepath.Join(repo, "fixtures"), 0o755)
	os.WriteFile(filepath.Join(repo, "fixtures", "input.txt"), nil, 0o644) // empty test fixture: fine
	git("add", ".")
	w := LintRepo(repo, f.r.DataDir)
	if len(w) != 2 || !strings.Contains(strings.Join(w, "\n"), "data.txt: identical to a stored puzzle input") {
		t.Fatalf("%q", w)
	}
}

// What a run prints is recorded next to the runs log, per stream in order,
// with the build's output in the run that built (here the sample, which
// runs first, in the same mode), and passed live; the record says it is there.
func TestRunOutputIsRecordedAndLive(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(`schema = 1
executor = "go"
build = "echo compiling"
run = "printf 'step 1\n' >&2; printf 'frame\n'; printf '{\"level\":\"info\",\"msg\":\"done\"}\n' >&2; echo 42"
`), 0o644)
	var live []string
	f.r.Live = func(rec runs.Record) executor.OutputFunc {
		return func(s executor.Stream, _ time.Duration, p []byte) { live = append(live, fmt.Sprintf("%d:%s", s, p)) }
	}
	// One mode for both: one build (each mode builds for itself).
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}, Mode: "speed"})
	if err != nil || len(out.Samples) != 1 || len(out.Main) != 1 || !out.Main[0].Output || !out.Samples[0].Output {
		t.Fatalf("%+v %+v %v", out.Samples, out.Main, err)
	}
	streams := func(id string) map[string]string {
		cs, err := runs.ReadOutput(f.r.DataDir, year, day, id)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, c := range cs {
			m[c.Stream] += c.Data
		}
		return m
	}
	want := map[string]string{"err": "step 1\n{\"level\":\"info\",\"msg\":\"done\"}\n", "out": "frame\n42\n"}
	if got := streams(out.Main[0].ID); !reflect.DeepEqual(got, want) {
		t.Fatalf("main recorded %q, want %q", got, want)
	}
	want["build"] = "compiling\n"
	if got := streams(out.Samples[0].ID); !reflect.DeepEqual(got, want) {
		t.Fatalf("sample recorded %q, want %q", got, want)
	}
	if len(live) < 3 || live[0] != "0:compiling\n" {
		t.Fatalf("live %q", live)
	}
	// A run that prints nothing leaves no recording.
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"true\"\n"), 0o644)
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if out.Main[0].Output {
		t.Fatalf("silent run marked: %+v", out.Main[0])
	}
}

// AOC_OUT: a folder per run, kept next to the runs log; links are dropped
// and flagged; a run that writes nothing leaves nothing.
func TestRunFilesAreKept(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "mkdir -p $AOC_OUT/d && printf 'P' > $AOC_OUT/frame.png && printf '<p>hi</p>' > $AOC_OUT/d/page.html && ln -s /etc/passwd $AOC_OUT/link && echo 42"
`), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if err != nil || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out.Main, err)
	}
	rec := out.Main[0]
	if rec.Files != 2 || !rec.FilesCut {
		t.Fatalf("record: files %d cut %v", rec.Files, rec.FilesCut)
	}
	fd := runs.FilesDir(f.r.DataDir, year, day, rec.ID)
	if b, err := os.ReadFile(filepath.Join(fd, "d", "page.html")); err != nil || string(b) != "<p>hi</p>" {
		t.Fatalf("page: %q %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(fd, "link")); err == nil {
		t.Fatal("a link was kept")
	}
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 42\"\n"), 0o644)
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if _, err := os.Stat(runs.FilesDir(f.r.DataDir, year, day, out.Main[0].ID)); err == nil || out.Main[0].Files != 0 {
		t.Fatal("an empty AOC_OUT left a folder")
	}
}

// Every run records the hash of the day's code it saw and what started it;
// an edit gives the next run another hash.
func TestRunsRecordCodeAndTrigger(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 42\"\n"), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}, Trigger: runs.TriggerWatch})
	if err != nil || len(out.Main) != 1 || len(out.Samples) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	m := out.Main[0]
	if m.Trigger != runs.TriggerWatch || out.Samples[0].Trigger != runs.TriggerWatch || m.Code == "" || out.Samples[0].Code != m.Code {
		t.Fatalf("record: trigger %q code %q (sample %q)", m.Trigger, m.Code, out.Samples[0].Code)
	}
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo  42\"\n"), 0o644)
	out, _ = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if n := out.Main[0]; n.Trigger != "" || n.Code == "" || n.Code == m.Code {
		t.Fatalf("after an edit: trigger %q code %q (was %q)", n.Trigger, n.Code, m.Code)
	}
}

// Any run of a day starts it (solve times), whatever triggered it, at the
// run; one before unlock does not start it at all.
func TestARunStartsTheDay(t *testing.T) {
	repo := examples(t)["go-toml"]
	if repo == "" {
		t.Skip("go not available")
	}
	unlock := calendar.Unlock(year, day)
	for _, at := range []time.Time{unlock.Add(5 * time.Minute), unlock, unlock.Add(-time.Minute)} {
		f := newFixture(t)
		f.r.Clock = clock.NewFake(at)
		if _, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo, SamplesOnly: true, Trigger: runs.TriggerWatch}); err != nil {
			t.Fatal(err)
		}
		rec, ok, err := solvetime.Read(f.r.DataDir, year, day)
		if err != nil {
			t.Fatal(err)
		}
		if at.Before(unlock) {
			if ok {
				t.Fatalf("run before unlock started the day: %+v", rec)
			}
			continue
		}
		if !ok || rec.Trigger != solvetime.Run || !rec.At.Equal(at) {
			t.Fatalf("run at %v: %+v %v", at, rec, ok)
		}
	}
}

// The mode reaches build and run as AOC_MODE and {tags}; by default the
// samples run in debug and the input in speed, each with its own build, and
// an explicit mode applies to all of them. Every run records its mode.
func TestRunModes(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(`schema = 1
executor = "go"
build = "echo \"build $AOC_MODE {tags}\" >> builds.log"
run = "echo \"run $AOC_MODE {mode}\" >&2; echo 42"
`), 0o644)
	builds := func() []string {
		b, _ := os.ReadFile(filepath.Join(dir, "builds.log"))
		os.Remove(filepath.Join(dir, "builds.log"))
		return strings.Fields(strings.ReplaceAll(string(b), "\n", " | "))
	}
	stderr := func(rec runs.Record) string {
		cs, _ := runs.ReadOutput(f.r.DataDir, year, day, rec.ID)
		s := ""
		for _, c := range cs {
			if c.Stream == runs.StreamErr {
				s += c.Data
			}
		}
		return strings.TrimSpace(s)
	}
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir})
	if err != nil || len(out.Samples) != 1 || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if s, m := out.Samples[0], out.Main[0]; s.Variant != "debug" || m.Variant != "speed" || stderr(s) != "run debug debug" || stderr(m) != "run speed speed" {
		t.Fatalf("auto: sample %q %q, input %q %q", s.Variant, stderr(s), m.Variant, stderr(m))
	}
	if got := strings.Join(builds(), " "); got != "build debug DEBUG | build speed |" {
		t.Fatalf("auto builds: %q", got)
	}
	out, err = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Mode: "draw"})
	if err != nil || out.Samples[0].Variant != "draw" || out.Main[0].Variant != "draw" || stderr(out.Main[0]) != "run draw draw" {
		t.Fatalf("draw: %+v %v", out, err)
	}
	if got := strings.Join(builds(), " "); got != "build draw DEBUG,DRAW |" {
		t.Fatalf("draw builds once: %q", got)
	}
	recs, _, _ := f.r.Runs.Read(year, day)
	var got []string
	for _, r := range recs {
		got = append(got, r.Variant)
	}
	if strings.Join(got, ",") != "debug,speed,draw,draw" {
		t.Fatalf("recorded variants %v", got)
	}
	if _, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Mode: "fast"}); err == nil {
		t.Fatal("an unknown mode must be refused")
	}
}

// A run records what it printed past the recording cap (counted, not
// stored) and when the cap was reached, and what AOC_OUT lost.
func TestRunRecordsOutputAndFilesCost(t *testing.T) {
	f := newFixture(t)
	f.r.OutputMax = 1 << 20
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(`schema = 1
executor = "go"
run = "head -c 3145728 /dev/zero | tr '\\\\0' x >&2; i=0; while [ $i -lt 1002 ]; do : > $AOC_OUT/f$i; i=$((i+1)); done; echo 42"
`), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
	if err != nil || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out.Main, err)
	}
	rec := out.Main[0]
	if p := rec.Printed; p == nil || p.Err != 3<<20 || p.Out != 3 || p.CutAtNS == nil || p.Cap != 1<<20 {
		t.Fatalf("printed %+v", rec.Printed)
	}
	if !strings.HasPrefix(rec.OutputNote(), "output cut at 1 MiB after ") || !strings.HasSuffix(rec.OutputNote(), " · 3 MiB printed") {
		t.Fatalf("note %q", rec.OutputNote())
	}
	if d := rec.FilesDropped; rec.Files != 1000 || !rec.FilesCut || d == nil || d.Files != 2 || rec.FilesNote() != "2 files dropped (1000-file limit)" {
		t.Fatalf("files %d %+v %q", rec.Files, d, rec.FilesNote())
	}
	recs, _, _ := f.r.Runs.Read(year, day)
	if last := recs[len(recs)-1]; last.Printed == nil || last.FilesDropped == nil {
		t.Fatalf("not in the log: %+v", last)
	}
}

// harnessRepo writes an invented Go solutions repo for the fake puzzle,
// shaped like the scaffolded template (solve plus a main around it), with
// aoc.toml's timing set to timing ("" leaves it out). Without solve, main
// does the work itself.
func harnessRepo(t *testing.T, timing string, withSolve bool) string {
	t.Helper()
	dir := t.TempDir()
	toml := "schema = 1\nexecutor = \"go\"\nbuild = 'go build -tags \"{tags}\" -o bin/{bin} ./{dir}'\nrun = \"bin/{bin} {part} {input}\"\n"
	if timing != "" {
		toml += "timing = \"" + timing + "\"\n"
	}
	src := `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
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
	if part == 2 {
		sum *= DAY
	}
	return sum, nil
}

func main() {
	part, _ := strconv.Atoi(os.Args[1])
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	answer, err := solve(part, string(input))
	fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	fmt.Println(answer)
}
`
	src = strings.Replace(src, "DAY", fmt.Sprint(day), 1)
	if !withSolve {
		src = strings.Replace(src, "func solve(part int, input string) (int, error) {", "func compute(part int, input string) (int, error) {", 1)
		src = strings.Replace(src, ":= solve(", ":= compute(", 1)
	}
	for name, s := range map[string]string{"aoc.toml": toml, "go.mod": "module example.com/invented\n\ngo 1.27\n", fmt.Sprintf("d%02d/main.go", day): src} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// checkHarnessRun: the personal run of a harness repo has the right answer,
// a solve time far below its process time, and says how it was timed;
// its samples (debug mode) are timed as a process, as before.
func checkHarnessRun(t *testing.T, f *fixture, out Outcome, part int) {
	t.Helper()
	if len(out.Main) != 1 {
		t.Fatalf("part %d: no personal run: %+v", part, out)
	}
	m := out.Main[0]
	if want := f.puzzle.Answer(f.content, part); m.Answer != want {
		t.Fatalf("part %d: answer %q, want %q (%s %s)", part, m.Answer, want, m.Verdict, m.Reason)
	}
	if m.Timing != runs.TimingHarness || m.TimingNote != "" || m.Metrics.SolveNS == nil || m.Metrics.WallNS == nil ||
		m.MeasurementVersion != runs.MeasurementHarness {
		t.Fatalf("part %d: timing %q %q solve %v measurement %d", part, m.Timing, m.TimingNote, deref(m.Metrics.SolveNS), m.MeasurementVersion)
	}
	// A sum of 20 numbers against a process start: far below.
	if solve, wall := *m.Metrics.SolveNS, *m.Metrics.WallNS; solve <= 0 || solve*20 > wall {
		t.Fatalf("part %d: solve %v not far below wall %v", part, time.Duration(solve), time.Duration(wall))
	}
	if ns, how, _ := m.Metrics.Headline(); ns != *m.Metrics.SolveNS || how != runs.TimingHarness {
		t.Fatalf("headline %d %s", ns, how)
	}
	for _, s := range out.Samples {
		// Labelled as the expected fallback of a debug run (quiet in the views).
		if s.Variant != "debug" || s.Timing != runs.TimingProcess || s.TimingNote != "debug"+runs.DebugTimingNote || !runs.DebugTiming(s) ||
			s.Metrics.SolveNS != nil || s.Verdict != runs.Correct {
			t.Fatalf("sample: %+v", s)
		}
	}
}

func TestHarnessTimingNative(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	f := newFixture(t)
	if err := f.store.Confirm(f.sample, 1, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	dir := harnessRepo(t, "harness", true)
	for part := 1; part <= 2; part++ {
		out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: part, RepoDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		checkHarnessRun(t, f, out, part)
	}

	// Process timing (no timing key) is as before: no solve time, no label.
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: harnessRepo(t, "", true)})
	if err != nil || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if m := out.Main[0]; m.Timing != "" || m.TimingNote != "" || m.Metrics.SolveNS != nil || m.Metrics.SelfNS == nil ||
		m.MeasurementVersion != runs.MeasurementVersion || m.Answer != f.puzzle.Answer(f.content, 1) {
		t.Fatalf("process run: %+v", m)
	}

	// Harness asked for, but no solve: process timing, labelled.
	out, err = f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: harnessRepo(t, "harness", false)})
	if err != nil || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if m := out.Main[0]; m.Timing != runs.TimingProcess || !strings.Contains(m.TimingNote, "no func solve") || m.Metrics.SolveNS != nil ||
		m.Answer != f.puzzle.Answer(f.content, 1) || m.MeasurementVersion != runs.MeasurementVersion {
		t.Fatalf("no-solve run: %+v", m)
	}

	// An unknown timing is refused when the contract loads.
	bad := harnessRepo(t, "stopwatch", true)
	if _, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: bad}); err == nil || !strings.Contains(err.Error(), `timing "stopwatch"`) {
		t.Fatalf("bad timing: %v", err)
	}
}

// oldAgent is an executor whose (VM guest) agent predates the report
// capability: it drops the report token and says so, as the VM executors
// do from the agent's hello.
type oldAgent struct{ executor.Native }

func (o oldAgent) Run(ctx context.Context, s executor.Spec) executor.Result {
	asked := s.Report != ""
	s.Report = ""
	r := o.Native.Run(ctx, s)
	if asked {
		r.SolveNote = "timing harness: the VM's guest agent (from an older aoc) does not report solve times; timed as a process"
	}
	return r
}

// A harness run on an agent without the report capability is labelled
// with the executor's explicit reason, not a guess.
func TestHarnessTimingOldAgent(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	f := newFixture(t)
	f.r.Exec = oldAgent{}
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: harnessRepo(t, "harness", true)})
	if err != nil || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if m := out.Main[0]; m.Timing != runs.TimingProcess || !strings.Contains(m.TimingNote, "does not report solve times") || m.Metrics.SolveNS != nil ||
		m.Answer != f.puzzle.Answer(f.content, 1) || m.MeasurementVersion != runs.MeasurementVersion {
		t.Fatalf("old-agent run: %+v", m)
	}
}

// timedExec is a native executor whose result carries fixed wall times, as
// a VM executor's does: Wall is the host-side round trip, ProcWall the
// process's own wall time measured by the guest agent (0: not measured).
type timedExec struct {
	executor.Native
	wall, procWall time.Duration
}

func (x timedExec) Run(ctx context.Context, s executor.Spec) executor.Result {
	r := x.Native.Run(ctx, s)
	r.Wall, r.ProcWall = x.wall, x.procWall
	return r
}

// A run records the process's own wall time when the executor measured it
// (VM runs, like benchmarks), and the host's wall time otherwise (native).
func TestRunWallIsTheProcessWall(t *testing.T) {
	for _, tc := range []struct {
		name           string
		wall, procWall time.Duration
		want           int64
	}{
		{"vm: process wall, not the round trip", 9 * time.Millisecond, 4 * time.Millisecond, int64(4 * time.Millisecond)},
		{"native: no process wall", 7 * time.Millisecond, 0, int64(7 * time.Millisecond)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.r.Exec = timedExec{wall: tc.wall, procWall: tc.procWall}
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"echo 1\"\n"), 0o644)
			out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir, Inputs: []string{f.input.ID[:8]}})
			if err != nil || len(out.Main) != 1 {
				t.Fatalf("%+v %v", out, err)
			}
			if m := out.Main[0].Metrics; m.WallNS == nil || *m.WallNS != tc.want {
				t.Fatalf("wall_ns %v, want %d", deref(m.WallNS), tc.want)
			}
		})
	}
}
