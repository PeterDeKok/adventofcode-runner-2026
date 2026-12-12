package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

func TestPrefixResolution(t *testing.T) {
	cases := []struct {
		args []string
		want string // the resolved line; "" when it errors
		err  string
	}{
		{[]string{"vers"}, "version", ""},                                           // unique prefix
		{[]string{"run", "5"}, "run 5", ""},                                         // exact wins over the longer runs
		{[]string{"runs", "5"}, "runs 5", ""},                                       // exact
		{[]string{"ru", "5"}, "", `"ru" is ambiguous: run, runs`},                   // ambiguous
		{[]string{"sam", "conf", "-day", "2", "x"}, "samples confirm -day 2 x", ""}, // subcommand prefixes
		{[]string{"samples", "s"}, "", `"samples s" is ambiguous: show, suggest`},
		{[]string{"samples", "5"}, "samples 5", ""}, // a positional is no command word
		{[]string{"prof", "-p", "1"}, "profile -p 1", ""},
		{[]string{"run", "-n"}, "run -n", ""},            // flags are never prefix-matched
		{[]string{"vm", "p"}, "vm perf-helper", ""},      // hidden commands (pack, proxy-pipe) only by full name
		{[]string{"de"}, "de", ""},                       // hidden: dev is never a prefix (nothing resolves) ...
		{[]string{"dev", "fake"}, "dev fake-server", ""}, // ... but its full name works
		// Full-name-only commands refuse a prefix.
		{[]string{"sub", "5"}, "", `could be submit, which needs its full name`},
		{[]string{"submi"}, "", `type the full name`},
		{[]string{"submit", "5"}, "submit 5", ""},
		{[]string{"samples", "del"}, "", `could be samples delete`},
		{[]string{"samples", "rej"}, "", `could be samples reject`},
		{[]string{"runs", "pr"}, "", `could be runs prune`},
		{[]string{"cookie", "d"}, "", `could be cookie delete`},
		{[]string{"team", "po"}, "", `could be team poll`},
		{[]string{"runs", "prune"}, "runs prune", ""},
	}
	for _, c := range cases {
		got, err := Resolve(c.args)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%v: err %v, want %q", c.args, err, c.err)
			}
			continue
		}
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%v: %v %v, want %q", c.args, got, err, c.want)
		}
	}
}

func TestEveryFullNameOnlyCommandExists(t *testing.T) {
	for _, p := range FullNameOnly() {
		if cmd, rest, path := find(commands, strings.Fields(p)); cmd == nil || len(rest) != 0 || path != p {
			t.Errorf("%q is no command", p)
		}
	}
}

func TestPrefixFromTheCLI(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	if out, e, code := h.run("vers"); code != 0 || out == "" {
		t.Fatalf("vers: %d %q %q", code, out, e)
	}
	if _, e, code := h.run("ru"); code != 2 || !strings.Contains(e, "ambiguous: run, runs") {
		t.Fatalf("ru: %d %q", code, e)
	}
	if _, e, code := h.run("sub", "1"); code != 2 || !strings.Contains(e, "type the full name") {
		t.Fatalf("sub: %d %q", code, e)
	}
}

func TestCompletionsSayWhetherTheyRun(t *testing.T) {
	byText := map[string]bool{}
	for _, c := range Complete("", CompleteCtx{}) {
		byText[c.Text] = c.Complete
	}
	if !byText["version "] || byText["cookie "] {
		t.Fatalf("version runs, cookie is a group: %v", byText)
	}
	for _, c := range Complete("run -", CompleteCtx{}) {
		if c.Text == "run -p " && c.Complete {
			t.Fatal("-p wants its value")
		}
	}
}
