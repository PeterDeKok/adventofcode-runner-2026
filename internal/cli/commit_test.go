package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

func (h *harness) runConfirm(answers []bool, args ...string) (string, string, []string, int) {
	var out, errb bytes.Buffer
	var prompts []string
	code := Run(context.Background(), Env{
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] },
		Confirm: func(p string) (bool, error) {
			prompts = append(prompts, p)
			if len(answers) == 0 {
				return false, nil
			}
			a := answers[0]
			answers = answers[1:]
			return a, nil
		},
	}, args)
	return out.String(), errb.String(), prompts, code
}

// aoc commit end to end, in a repo of its own (never a real one): the
// plan, the warnings' extra question, the commit with the puzzle's title,
// and what stays behind.
func TestCommitCommand(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	prof := filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml")
	os.WriteFile(prof, []byte("schema = 1\nyear = 2026\nrepo = \"~/adventofcode-2026\"\n[gateway]\nmin_interval = \"10ms\"\n"), 0o600)
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	os.MkdirAll(filepath.Join(repo, "d03"), 0o755)
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\"\n"), 0o644)
	git("add", "aoc.toml")
	git("commit", "-q", "-m", "start")
	os.WriteFile(filepath.Join(repo, "d03", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("mine\n"), 0o644)

	if _, e, code := h.run("commit", "3"); code == 0 || !strings.Contains(e, "puzzle's title") {
		t.Fatalf("without the page: %d %s", code, e)
	}
	if _, e, code := h.run("fetch", "3"); code != 0 {
		t.Fatal(e)
	}
	out, e, prompts, code := h.runConfirm([]bool{true, false}, "commit", "3")
	if code != 0 || len(prompts) != 2 || !strings.HasPrefix(prompts[0], "⚠ 2 warnings above") || !strings.HasPrefix(prompts[1], "Commit 1 commit in ") {
		t.Fatalf("declined: %d %q\n%s\n%s", code, prompts, out, e)
	}
	for _, want := range []string{
		"day 3 part 1 · solution (suggested: part 1 has no solution commit yet)",
		"1/1 solution(d03:p1): Invented Puzzle 3", "    A d03/main.go", "    Language: go", "    Runner: aoc ",
		"not included: notes.txt (repo)",
		"⚠ not_accepted: part 1 is not accepted yet",
		"no benchmark of part 1's code: run `aoc bench 3 -p 1` first for a real Runtime, or commit with the fastest run",
		"not committed",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if n := strings.TrimSpace(git("rev-list", "--count", "HEAD")); n != "1" {
		t.Fatal("declined, but committed")
	}

	// The dashboard's way: acknowledged warnings, the fingerprint it showed, -yes.
	if _, e, code := h.run("commit", "3", "-ack", "not_accepted,no_benchmark", "-plan", "000000000000", "-yes"); code == 0 || !strings.Contains(e, "the plan changed since it was shown") {
		t.Fatalf("stale plan: %d %s", code, e)
	}
	fp := strings.TrimSpace(strings.Split(strings.Split(out, " · plan ")[1], "\n")[0])
	out, e, code = h.run("commit", "3", "-ack", "not_accepted,no_benchmark", "-plan", fp, "-yes", "-m", "first try")
	if code == 0 {
		t.Fatalf("the note changes the message, so the fingerprint: %s", out)
	}
	out, e, code = h.run("commit", "3", "-ack", "not_accepted,no_benchmark", "-plan", fp, "-yes")
	if code != 0 || !strings.Contains(out, "committed ") {
		t.Fatalf("commit: %d\n%s\n%s", code, out, e)
	}
	msg := git("log", "-1", "--format=%B")
	if !strings.HasPrefix(msg, "solution(d03:p1): Invented Puzzle 3\n\nLanguage: go\nRunner: aoc ") {
		t.Fatalf("message:\n%s", msg)
	}
	if s := git("status", "--porcelain"); s != "?? notes.txt\n" {
		t.Fatalf("left: %q", s)
	}
	// Nothing left in the day: a fix has nothing to commit.
	if _, e, code := h.run("commit", "3", "-type", "fix", "-m", "x", "-yes"); code == 0 || !strings.Contains(e, "nothing changed in day 3") {
		t.Fatalf("nothing: %d %s", code, e)
	}

	// Committed, and changed with nothing to say what it is: no type is
	// suggested, and -type is needed, the types listed with what they are.
	os.WriteFile(filepath.Join(repo, "d03", "main.go"), []byte("package main // changed\n"), 0o644)
	out, e, code = h.run("commit", "3")
	if code == 0 || !strings.Contains(e, "needs a type (-type)") || !strings.Contains(out, "no type suggested (part 1 is committed (") ||
		!strings.Contains(out, "    measure   a part's numbers recorded after the fact") || !strings.Contains(out, "    fix       a bug fix") {
		t.Fatalf("no type: %d\n%s\n%s", code, out, e)
	}

	// An accepted answer as a token in a file: a warning, asked like the
	// others, naming the file and line, never the value.
	if _, e, code := h.run("import", "3", "-p1", "918273"); code != 0 {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(repo, "d03", "main_test.go"), []byte("package main\n\n// want 918273\n"), 0o644)
	out, e, prompts, code = h.runConfirm([]bool{false}, "commit", "3", "-type", "fix", "-m", "x")
	if code != 0 || len(prompts) != 1 || !strings.HasPrefix(prompts[0], "⚠ ") || !strings.Contains(out, "not committed") ||
		!strings.Contains(out, "⚠ contains_answer: d03/main_test.go:3 contains your accepted answer to day 3 part 1") || strings.Contains(out, "918273") {
		t.Fatalf("answer in a file: %d %q\n%s\n%s", code, prompts, out, e)
	}
	out, e, code = h.run("commit", "3", "-type", "fix", "-m", "x", "-ack", "contains_answer,no_benchmark,code_changed", "-yes")
	if code != 0 || !strings.Contains(out, "committed ") {
		t.Fatalf("acknowledged: %d\n%s\n%s", code, out, e)
	}
}

// aoc commit -all in a repo without commits: the skeleton, then the
// solved day, shown together and confirmed once; status's COMMIT column
// reads it back. -type repo needs no day.
func TestCommitAll(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	prof := filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml")
	os.WriteFile(prof, []byte("schema = 1\nyear = 2026\nrepo = \"~/adventofcode-2026\"\n[gateway]\nmin_interval = \"10ms\"\n"), 0o600)
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	os.MkdirAll(filepath.Join(repo, "d03"), 0o755)
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\"\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "d03", "main.go"), []byte("package main\n"), 0o644)
	if _, e, code := h.run("fetch", "3"); code != 0 {
		t.Fatal(e)
	}
	if _, e, code := h.run("import", "3", "-p1", "918273"); code != 0 {
		t.Fatal(e)
	}
	if _, e, code := h.run("commit", "-all", "3"); code == 0 || !strings.Contains(e, "-all takes no day") {
		t.Fatalf("day with -all: %d %s", code, e)
	}
	out, e, prompts, code := h.runConfirm([]bool{true, true}, "commit", "-all")
	if code != 0 || len(prompts) != 2 || !strings.HasPrefix(prompts[1], "Commit 2 commits in ") {
		t.Fatalf("catch-up: %d %q\n%s\n%s", code, prompts, out, e)
	}
	for _, want := range []string{"catch-up · day 3 · 2 commits", "1/2 repo: initial skeleton", "    A aoc.toml", "2/2 solution(d03:p1): Invented Puzzle 3", "⚠ no_benchmark: day 3 part 1: "} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if got := git("log", "--format=%s"); got != "solution(d03:p1): Invented Puzzle 3\nrepo: initial skeleton\n" {
		t.Fatalf("log:\n%s", got)
	}
	if out, _, _ := h.run("status"); !strings.Contains(out, "COMMIT") || !regexp.MustCompile(`(?m)^3\s.*\*\s.*✓\s*$`).MatchString(out) {
		t.Fatalf("status:\n%s", out)
	}
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("bin/\n"), 0o644)
	out, e, code = h.run("commit", "-type", "repo", "-m", "ignore bin", "-yes")
	if code != 0 || !strings.Contains(out, "repo-level files · repo") || git("log", "-1", "--format=%s") != "repo: ignore bin\n" {
		t.Fatalf("repo: %d\n%s\n%s", code, out, e)
	}
}
