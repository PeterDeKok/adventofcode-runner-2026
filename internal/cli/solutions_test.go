package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// A day with several solutions: aoc new copies main, declares it in the
// day file, and run/test/runs/contract/submit know which solution is which.
func TestSeveralSolutionsPerDay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	// main answers 0; make the copy answer something else so they disagree.
	out, e, code := h.run("new", "3", "fast")
	if code != 0 || !strings.Contains(out, "d03/fast/main.go") || !strings.Contains(out, "from a copy of main") || !strings.Contains(out, "declared in d03/aoc.toml") {
		t.Fatalf("new: %d\n%s\n%s", code, out, e)
	}
	if strings.Contains(out, "own build/run/test") {
		t.Fatal("a new repo's commands use {dir}; no per-solution commands needed")
	}
	stub := `return 0, errors.New("not solved yet") // TODO: part 1`
	for f, answer := range map[string]string{filepath.Join(repo, "d03", "main.go"): "return 0, nil", filepath.Join(repo, "d03", "fast", "main.go"): "return 42, nil"} {
		src, _ := os.ReadFile(f)
		if !strings.Contains(string(src), stub) {
			t.Fatalf("%s: no stub to replace", f)
		}
		os.WriteFile(f, []byte(strings.Replace(string(src), stub, answer, 1)), 0o644)
	}
	if out, _ := exec.Command("git", "-C", repo, "check-ignore", "d03/aoc.toml").Output(); len(out) > 0 {
		t.Fatal("the day file is git-ignored")
	}

	if _, e, code := h.run("new", "3", "fast"); code == 0 || !strings.Contains(e, "already has a solution") {
		t.Fatalf("second new: %s", e)
	}
	if _, e, code := h.run("run", "3", "-p", "1", "-s", "nope"); code == 0 || !strings.Contains(e, "declared: main, fast") {
		t.Fatalf("unknown solution: %s", e)
	}
	out, e, code = h.run("run", "3", "-p", "1", "-s", "all")
	if code != 0 || !strings.Contains(out, "== solution fast") || !strings.Contains(out, "day 3 part 1: 0") || !strings.Contains(out, "day 3 part 1 [fast]: 42") {
		t.Fatalf("run all: %d\n%s\n%s", code, out, e)
	}
	out, _, _ = h.run("runs", "3")
	if !strings.Contains(out, "SOLUTION") || !strings.Contains(out, " fast ") || !strings.Contains(out, " main ") {
		t.Fatalf("runs:\n%s", out)
	}
	out, _, _ = h.run("contract", "3", "-p", "2")
	for _, want := range []string{"day 3 solutions: main, fast", "team bench: main", "fast · part 2 · d03/fast", `go build -tags "{tags}" -o bin/{bin} ./{dir}  (aoc.toml)`} {
		if !strings.Contains(out, want) {
			t.Errorf("contract lacks %q:\n%s", want, out)
		}
	}
	// Submit takes fast's answer when asked, and says main disagrees.
	_, e, _, _ = h.runAsk([]string{"n"}, "submit", "3", "-p", "1", "-s", "fast")
	if !strings.Contains(e, `your solutions disagree: main says "0"`) {
		t.Fatalf("no disagreement warning: %s", e)
	}

	// A pin for the team board.
	day := filepath.Join(repo, "d03", "aoc.toml")
	b, _ := os.ReadFile(day)
	os.WriteFile(day, []byte(strings.Replace(string(b), "schema = 1\n", "schema = 1\nbench = \"fast\"\n", 1)), 0o644)
	if out, _, _ := h.run("contract", "3"); !strings.Contains(out, "team bench: fast") {
		t.Fatalf("pin:\n%s", out)
	}
}

// Repos scaffolded before solutions: root commands hard-code d{dd} and the
// allow-list lacks day files. aoc new fixes both for the new solution.
func TestNewSolutionInAnOlderRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nbuild = \"go build -o bin/d{dd} ./d{dd}\"\nrun = \"bin/d{dd} {part} {input}\"\ntest = \"go test ./d{dd}\"\n"), 0o644)
	gi, _ := os.ReadFile(filepath.Join(repo, ".gitignore"))
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(strings.ReplaceAll(string(gi), "!/d[0-9][0-9]/**/aoc.toml\n", "")), 0o644)

	out, e, code := h.run("new", "3", "fast", "-blank")
	if code != 0 || !strings.Contains(out, "from the template") || !strings.Contains(out, "own build/run/test commands") || !strings.Contains(out, ".gitignore: day files may now be committed") {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	if out, e, code := h.run("contract", "3", "-s", "fast"); code != 0 || !strings.Contains(out, "(d03/aoc.toml [solution.fast])") || strings.Contains(out, "!") {
		t.Fatalf("contract: %d\n%s\n%s", code, out, e)
	}
	if out, _ := exec.Command("git", "-C", repo, "check-ignore", "d03/aoc.toml").Output(); len(out) > 0 {
		t.Fatal("still ignored")
	}
}

// The login service keeps the PATH it was installed from: systemd's own may
// lack the language tools, and dashboard runs execute in the daemon.
func TestDaemonServiceUnitKeepsPath(t *testing.T) {
	c := &Ctx{Env: Env{Getenv: func(k string) string {
		return map[string]string{"PATH": "/usr/local/go/bin:/usr/bin", "AOC_DATA_DIR": "/d"}[k]
	}}}
	unit, err := DaemonServiceUnit(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, `Environment=PATH="/usr/local/go/bin:/usr/bin"`) || !strings.Contains(unit, `Environment=AOC_DATA_DIR="/d"`) {
		t.Fatalf("unit:\n%s", unit)
	}
}

// run and test go to the daemon with the repo resolved by the CLI, unless
// -native asks for this machine.
func TestRunForwardingArgs(t *testing.T) {
	if !hasFlag([]string{"3", "-native"}, "native") || !hasFlag([]string{"--native=true"}, "native") || hasFlag([]string{"3", "-n", "native"}, "native") {
		t.Fatal("hasFlag")
	}
	if hasFlag([]string{"--", "-native"}, "native") {
		t.Fatal("after --")
	}
	h := newHarness(t, calendar.Unlock(2026, 1))
	c := &Ctx{Env: Env{Getenv: func(k string) string { return h.env[k] }, Stderr: os.Stderr}}
	got := withRepo(c, []string{"run", "3"}, []string{"3"})
	if len(got) != 4 || got[2] != "-repo" || !filepath.IsAbs(got[3]) {
		t.Fatalf("withRepo: %q", got)
	}
	if got := withRepo(c, []string{"run", "3", "-repo", "/x"}, []string{"3", "-repo", "/x"}); len(got) != 4 {
		t.Fatalf("explicit repo kept: %q", got)
	}
}

// One repo per year: the first day of another year starts that year's repo
// next to the profile's, and run/contract use it for that year.
func TestAnotherYearGetsItsOwnRepo(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	old := filepath.Join(h.env["HOME"], "adventofcode-2015")
	out, e, code := h.run("new", "-year", "2015", "1")
	if code != 0 || !strings.Contains(out, "2015: new repo "+old) || !strings.Contains(out, "d01/main.go") {
		t.Fatalf("new: %d\n%s\n%s", code, out, e)
	}
	for _, f := range []string{"aoc.toml", "go.mod", "d01/main.go"} {
		if _, err := os.Stat(filepath.Join(old, f)); err != nil {
			t.Errorf("2015 repo: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(h.env["HOME"], "adventofcode-2026", "d01")); err == nil {
		t.Error("2015 day 1 landed in the 2026 repo")
	}
	if out, e, code := h.run("contract", "-year", "2015", "1"); code != 0 || !strings.Contains(out, old) {
		t.Fatalf("contract 2015: %d\n%s\n%s", code, out, e)
	}
	// A second day of that year goes into the same repo, no new repo.
	if out, _, _ := h.run("new", "-year", "2015", "2"); strings.Contains(out, "new repo") || !strings.Contains(out, "d02/main.go") {
		t.Fatalf("second day: %s", out)
	}
}

// The README stats table: added at the end the first time, then only the
// section between the markers is rewritten; text around it stays.
func TestReadmeStats(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-github", "SomeOne", "-readme", "yes"); code != 0 {
		t.Fatal(e)
	}
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	if mod, _ := os.ReadFile(filepath.Join(repo, "go.mod")); !strings.HasPrefix(string(mod), "module github.com/SomeOne/adventofcode-2026\n") {
		t.Fatalf("go.mod: %s", mod)
	}
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatal(e)
	}
	if _, e, code := h.run("import", "2", "-p1", "41"); code != 0 {
		t.Fatal(e)
	}
	out, e, code := h.run("readme")
	readme, _ := os.ReadFile(filepath.Join(repo, "README.md"))
	if code != 0 || !strings.Contains(out, "updated") || !strings.Contains(string(readme), "| [2](https://adventofcode.com/2026/day/2) | ★☆ | – | – |") ||
		!strings.Contains(string(readme), "| **Total** | **1**/24 |") || !strings.HasPrefix(string(readme), "# Advent of Code 2026") {
		t.Fatalf("readme: %d %s %s\n%s", code, out, e, readme)
	}
	if out, _, _ := h.run("readme"); !strings.Contains(out, "up to date") {
		t.Fatalf("again: %s", out)
	}
	// Text after the section stays; the section is replaced in place.
	os.WriteFile(filepath.Join(repo, "README.md"), append(readme, []byte("\nMy notes.\n")...), 0o644)
	h.run("import", "2", "-p2", "7")
	h.run("readme")
	readme, _ = os.ReadFile(filepath.Join(repo, "README.md"))
	if !strings.Contains(string(readme), "| ★★ |") || !strings.HasSuffix(string(readme), "My notes.\n") || strings.Count(string(readme), "aoc:stats:") != 1 {
		t.Fatalf("replaced:\n%s", readme)
	}
}
