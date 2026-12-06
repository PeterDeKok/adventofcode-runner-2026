package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// A sample run gets AOC_INPUT_KIND=sample and its part's params, and
// records them; the run on your input gets AOC_INPUT_KIND=input and none;
// the build gets neither. After a params change the sample's earlier run
// is stale and keeps its verdict.
func TestSampleParamsReachTheRun(t *testing.T) {
	f := newFixture(t)
	if err := f.store.SetParams(f.sample, 1, map[string]string{"steps": "6"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(`schema = 1
executor = "go"
build = "echo \"build[$AOC_INPUT_KIND][$AOC_PARAM_STEPS]\" >> builds.log"
run = "echo \"$AOC_INPUT_KIND-$AOC_PARAM_STEPS\""
`), 0o644)
	var progress []string
	f.r.Progress = func(format string, args ...any) { progress = append(progress, fmt.Sprintf(format, args...)) }
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: dir})
	if err != nil || len(out.Samples) != 1 || len(out.Main) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	s, m := out.Samples[0], out.Main[0]
	if s.Answer != "sample-6" || s.Params["steps"] != "6" || len(s.Params) != 1 {
		t.Fatalf("sample run: answer %q params %v", s.Answer, s.Params)
	}
	if p := strings.Join(progress, ""); !strings.Contains(p, "sample "+f.sample.Short()+" · steps=6 part 1: wrong") {
		t.Fatalf("progress does not show the params:\n%s", p)
	}
	if m.Answer != "input-" || m.Params != nil {
		t.Fatalf("input run: answer %q params %v", m.Answer, m.Params)
	}
	// Two builds (the sample's debug, the input's speed), neither with them.
	if b, _ := os.ReadFile(filepath.Join(dir, "builds.log")); strings.ReplaceAll(strings.TrimSpace(string(b)), "build[][]\n", "") != "build[][]" {
		t.Fatalf("the build saw %q", b)
	}
	// Recorded in the log as it ran.
	recs, _, _ := f.r.Runs.Read(year, day)
	if len(recs) != 2 || recs[0].Params["steps"] != "6" || recs[1].Params != nil {
		t.Fatalf("log: %+v", recs)
	}
	// Part 2 of the same sample has no params of its own.
	out2, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 2, RepoDir: dir, SamplesOnly: true})
	if err != nil || len(out2.Samples) != 1 || out2.Samples[0].Answer != "sample-" || out2.Samples[0].Params != nil {
		t.Fatalf("part 2: %+v %v", out2.Samples, err)
	}
	// New params: the earlier run answered another question.
	e, _ := f.store.Find(year, day, f.sample.ID)
	if runs.ParamsStale(s, e.Answers) {
		t.Fatal("stale with the params it ran with")
	}
	f.store.SetParams(e, 1, map[string]string{"steps": "10"})
	e, _ = f.store.Find(year, day, f.sample.ID)
	if !runs.ParamsStale(s, e.Answers) {
		t.Fatal("not stale after a params change")
	}
	f.store.Confirm(e, 1, "sample-6", f.r.Clock.Now())
	e, _ = f.store.Find(year, day, f.sample.ID)
	if got := runs.Rejudge(s, e.Answers); got.Verdict != s.Verdict || got.Expected != s.Expected {
		t.Fatalf("a run with other params was re-judged: %+v", got)
	}
	if runs.ParamsStale(m, e.Answers) {
		t.Fatal("a run on your input is never params-stale")
	}
}
