package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// repoFiles lists a repo's files (relative, slash), .git and the
// contract's own build output (bin/) left out.
func repoFiles(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (rel == ".git" || rel == "bin") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			out = append(out, rel)
		}
		return nil
	})
	return strings.Join(out, " ")
}

func checkProfileRun(t *testing.T, f *fixture, res ProfileResult) {
	t.Helper()
	rec := res.Record
	if rec.Verdict == runs.Failed || res.Report == nil || !rec.Profiled() || rec.Profile == nil {
		t.Fatalf("profile run: %s %s %+v", rec.Verdict, rec.Reason, rec.Profile)
	}
	if rec.Answer != f.puzzle.Answer(f.content, 2) || rec.Code == "" || rec.Metrics.SolveNS != nil || rec.Timing != "" {
		t.Fatalf("record %+v", rec)
	}
	p := rec.Profile
	if p.Calls < 2 || p.Repeatable != profile.Consistent || p.MedianNS <= 0 || p.Target != 20 || p.Report != profile.ReportFile {
		t.Fatalf("profile info %+v", p)
	}
	for _, n := range []string{profile.CPUFile, profile.AllocsFile, profile.TraceFile, profile.SummaryFile, profile.ReportFile, profile.BaselineFile, profile.JSONFile, profile.FlameCPUFile} {
		if _, err := os.Stat(filepath.Join(res.Dir, n)); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	if rec.Files != len(res.Report.Files) || res.Dir != runs.FilesDir(f.r.DataDir, year, day, rec.ID) {
		t.Fatalf("files %d %v in %s", rec.Files, res.Report.Files, res.Dir)
	}
	solve := false
	for _, p := range res.Report.Paths {
		solve = solve || strings.HasPrefix(p.Text(), "solve")
	}
	if !solve {
		t.Fatalf("paths %+v", res.Report.Paths)
	}
}

// A profile run outside git: no committed code, so the previous profile
// run of the part is the baseline; the first one has none.
func TestProfileNative(t *testing.T) {
	needGo(t)
	f := newFixture(t)
	dir := heavyRepo(t)
	before := repoFiles(t, dir)
	out, err := f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	checkProfileRun(t, f, out.Run)
	if out.Head != nil || out.Run.Report.Diff != nil || out.Run.Report.Baseline.Kind != "" ||
		!strings.Contains(out.Run.Report.Baseline.Note, "no earlier profile run") || !strings.Contains(out.Run.Report.Baseline.Note, "not a git repository") {
		t.Fatalf("baseline %+v", out.Run.Report.Baseline)
	}
	first := out.Run.Record.ID

	out, err = f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	checkProfileRun(t, f, out.Run)
	b := out.Run.Report.Baseline
	if b.Kind != profile.BaselinePrevious || b.Run != first || out.Run.Report.Diff == nil || out.Run.Record.Profile.Baseline != first {
		t.Fatalf("baseline %+v diff %v", b, out.Run.Report.Diff)
	}
	if bl, _ := os.ReadFile(filepath.Join(out.Run.Dir, profile.BaselineFile)); !strings.Contains(string(bl), "go tool pprof -top -diff_base, CPU") {
		t.Fatalf("baseline.txt:\n%s", bl)
	}
	// Never into the repo: no profile, no default.pgo, no harness file.
	if after := repoFiles(t, dir); after != before {
		t.Fatalf("the repo changed:\n%s\n%s", before, after)
	}
	recs, _, _ := f.r.Runs.Read(year, day)
	if len(recs) != 2 || !recs[0].Profiled() || !recs[1].Profiled() {
		t.Fatalf("log: %d records", len(recs))
	}
}

// In git: the last committed code is the baseline. Without a stored
// profile of it, HEAD is profiled first, as a record of its own; the next
// profile reuses it. A tree equal to HEAD has no diff.
func TestProfileBaselineIsTheCommittedCode(t *testing.T) {
	needGo(t)
	f := newFixture(t)
	dir := heavyRepo(t)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("bin/\n"), 0o644)
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "day 4")

	out, err := f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	checkProfileRun(t, f, out.Run)
	if out.Head != nil || out.Run.Report.Diff != nil || !strings.Contains(out.Run.Report.Baseline.Note, "the working tree equals HEAD") {
		t.Fatalf("clean tree: head %v baseline %+v", out.Head, out.Run.Report.Baseline)
	}
	clean := out.Run.Record

	// Change the code: the stored profile of HEAD's code (the one above)
	// is the baseline.
	src := filepath.Join(dir, fmt.Sprintf("d%02d", day), "main.go")
	b, _ := os.ReadFile(src)
	os.WriteFile(src, []byte(strings.Replace(string(b), "\tsum := 0\n", "\tsum := 0\n\tfor range 50 {\n\t\t_ = strings.Fields(input)\n\t}\n", 1)), 0o644)
	out, err = f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	checkProfileRun(t, f, out.Run)
	if bl := out.Run.Report.Baseline; out.Head != nil || bl.Kind != profile.BaselineCommitted || bl.Run != clean.ID || out.Run.Report.Diff == nil {
		t.Fatalf("stored HEAD profile: head %v baseline %+v", out.Head, bl)
	}
	if out.Run.Record.Code == clean.Code || !out.Run.Record.Dirty {
		t.Fatal("code hash")
	}

	// A new commit of code never profiled: HEAD is profiled first. (Had
	// the change above been committed, its profile would be HEAD's.)
	os.WriteFile(src, []byte(strings.Replace(string(b), "\tsum := 0\n", "\tsum := 0\n\tfor range 20 {\n\t\t_ = strings.Fields(input)\n\t}\n", 1)), 0o644)
	git(t, dir, "commit", "-q", "-am", "faster")
	os.WriteFile(src, b, 0o644)
	out, err = f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	if out.Head == nil {
		t.Fatal("HEAD not profiled")
	}
	checkProfileRun(t, f, *out.Head)
	checkProfileRun(t, f, out.Run)
	h := out.Head.Record
	if h.Profile.Of != "head" || h.Repo != dir || h.Dirty || h.Commit != out.Run.Record.Commit {
		t.Fatalf("head record %+v", h)
	}
	if bl := out.Run.Report.Baseline; bl.Kind != profile.BaselineCommitted || bl.Run != h.ID || !strings.Contains(bl.Label, "profiled now") {
		t.Fatalf("baseline %+v", bl)
	}
	recs, _, _ := f.r.Runs.Read(year, day)
	if n := len(recs); recs[n-2].ID != h.ID || recs[n-1].ID != out.Run.Record.ID {
		t.Fatal("HEAD's record is not before the working tree's")
	}
	if strings.Contains(repoFiles(t, dir), "pgo") || strings.Contains(repoFiles(t, dir), "pprof") {
		t.Fatalf("profile files in the repo: %s", repoFiles(t, dir))
	}
}

// heavyRepo is harnessRepo with a solve that takes long enough for the
// CPU profiler to see it, in work that allocates nothing: the samples
// are solve's, not the garbage collector's (an allocating loop once gave
// a profile of only "[GC]"). An even number of XOR passes leaves the
// answer as it is.
func heavyRepo(t *testing.T) string {
	dir := harnessRepo(t, "", true)
	src := filepath.Join(dir, fmt.Sprintf("d%02d", day), "main.go")
	b, _ := os.ReadFile(src)
	heavy := strings.Replace(string(b), "\tsum := 0\n", "\tsum := 0\n\tfor range 3000 {\n\t\tfor i := range len(input) {\n\t\t\tsum ^= int(input[i])\n\t\t}\n\t}\n", 1)
	os.WriteFile(src, []byte(heavy), 0o644)
	return dir
}

// The sample target is CPU time, not wall time: a solve that spends most
// of each call asleep (as a solve on a loaded machine spends most of it
// waiting for a CPU) loops until it has used the CPU asked for. A loop
// that stopped after SAMPLES×10 ms of wall time would stop at 200 ms
// with a quarter of the samples. (The loop's wall time is the assertion:
// the sample count itself rounds down with sleeps, as the profiler only
// samples threads running Go code, and getrusage counts all of them.)
func TestProfileSamplesAreCPUTime(t *testing.T) {
	needGo(t)
	f := newFixture(t)
	dir := harnessRepo(t, "", true)
	src := filepath.Join(dir, fmt.Sprintf("d%02d", day), "main.go")
	b, _ := os.ReadFile(src)
	// At most 1 ms of work, then 3 ms asleep: at most a quarter of the
	// wall time is CPU. The work is done in pairs of passes, so it leaves
	// the answer as it is.
	busy := "\tsum := 0\n\tfor t0 := time.Now(); time.Since(t0) < time.Millisecond; {\n\t\tfor range 2 {\n\t\t\tfor i := range len(input) {\n\t\t\t\tsum ^= int(input[i])\n\t\t\t}\n\t\t}\n\t}\n\ttime.Sleep(3 * time.Millisecond)\n"
	os.WriteFile(src, []byte(strings.Replace(string(b), "\tsum := 0\n", busy, 1)), 0o644)
	out, err := f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: dir, Samples: 20})
	if err != nil {
		t.Fatal(err)
	}
	rec, rep := out.Run.Record, out.Run.Report
	if rec.Verdict == runs.Failed || rep == nil || rec.Answer != f.puzzle.Answer(f.content, 2) {
		t.Fatalf("profile run: %s %s %+v", rec.Verdict, rec.Reason, rec.Answer)
	}
	// 200 ms of CPU at a quarter of the wall time is about 800 ms.
	if loop := time.Duration(rep.Meta.LoopNS); loop < 500*time.Millisecond || rep.Meta.Stop != "samples" || rep.Samples < 1 {
		t.Fatalf("CPU loop of %v wall time for 20 samples (200 ms of CPU): stop %q, %d samples", loop, rep.Meta.Stop, rep.Samples)
	}
}

func TestProfileRefusesExecutorsWithoutProfiler(t *testing.T) {
	f := newFixture(t)
	f.r.Profilers = func(string) []string { return nil }
	_, err := f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 1, RepoDir: harnessRepo(t, "", true)})
	if !errors.Is(err, ErrNoProfiler) || err.Error() != "profiling is not supported for executor go" {
		t.Fatalf("err %v", err)
	}
	f.r.Profilers = nil
	if !f.r.supportsProfiler("go") || f.r.supportsProfiler("node") {
		t.Fatal("built-in profilers")
	}
}
