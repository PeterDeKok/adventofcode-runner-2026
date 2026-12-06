package executor

import (
	"context"
	"strings"
	"testing"
)

// The input kind reaches every run phase as AOC_INPUT_KIND (input when the
// spec names none), and a sample's params as AOC_PARAM_<NAME>; a real input
// never gets params, builds and tests get neither, and the contract's Env
// cannot set either.
func TestNativeInputEnv(t *testing.T) {
	run := func(s Spec) Result {
		t.Helper()
		s.Executor, s.Dir = "go", t.TempDir()
		s.Command = `env | grep -E '^AOC_(INPUT_KIND|PARAM_)' | sort`
		return Native{}.Run(context.Background(), s)
	}
	params := map[string]string{"steps": "6", "size": "11,7", "word": "$(echo x) 'q'"}
	for _, tc := range []struct {
		phase, kind string
		params      map[string]string
		want        string
	}{
		{"run", "sample", params, "AOC_INPUT_KIND=sample\nAOC_PARAM_SIZE=11,7\nAOC_PARAM_STEPS=6\nAOC_PARAM_WORD=$(echo x) 'q'"},
		{"run", "sample", nil, "AOC_INPUT_KIND=sample"},
		{"run", "input", nil, "AOC_INPUT_KIND=input"},
		{"run", "input", params, "AOC_INPUT_KIND=input"}, // never params on a real input
		{"run", "", params, "AOC_INPUT_KIND=input"},
		{"build", "sample", params, ""},
		{"test", "sample", params, ""},
		{"", "sample", params, ""},
	} {
		r := run(Spec{Phase: tc.phase, InputKind: tc.kind, Params: tc.params})
		if got := strings.TrimSpace(string(r.Stdout)); got != tc.want {
			t.Errorf("%s %q %v:\n got %q\nwant %q (%v)", tc.phase, tc.kind, tc.params, got, tc.want, r.Err)
		}
	}
	// The contract's Env cannot set them, in any phase.
	for _, kv := range []string{"AOC_INPUT_KIND=sample", "AOC_PARAM_STEPS=6"} {
		for _, phase := range []string{"run", "build"} {
			if r := run(Spec{Phase: phase, InputKind: "input", Env: []string{kv}}); r.Err == nil {
				t.Errorf("Env set %s in a %s", kv, phase)
			}
		}
	}
	// Names and values the store would refuse are refused here too.
	for _, p := range []map[string]string{{"Steps": "1"}, {"a=b": "1"}, {"x": "a\nAOC_MODE=draw"}} {
		if r := run(Spec{Phase: "run", InputKind: "sample", Params: p}); r.Err == nil {
			t.Errorf("params %q passed", p)
		}
	}
	if r := run(Spec{Phase: "run", InputKind: "shared"}); r.Err == nil {
		t.Error("an unknown input kind passed")
	}
}

func TestInputEnv(t *testing.T) {
	env, err := InputEnv("run", "sample", map[string]string{"b": "2", "a": "1"})
	if err != nil || strings.Join(env, " ") != "AOC_INPUT_KIND=sample AOC_PARAM_A=1 AOC_PARAM_B=2" {
		t.Fatalf("%q %v", env, err)
	}
	if env, err := InputEnv("build", "sample", map[string]string{"a": "1"}); err != nil || env != nil {
		t.Fatalf("build: %q %v", env, err)
	}
	if err := CheckEnv([]string{"PUZZLE_SAMPLES=/x"}); err != nil {
		t.Fatal(err)
	}
	for _, kv := range []string{"AOC_PARAM_X=1", "AOC_INPUT_KIND=sample", "NOEQUALS"} {
		if CheckEnv([]string{kv}) == nil {
			t.Errorf("CheckEnv took %q", kv)
		}
	}
}
