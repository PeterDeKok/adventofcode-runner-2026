package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

func (h *harness) profile() config.Profile {
	h.t.Helper()
	var p config.Profile
	b, err := os.ReadFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"))
	if err != nil {
		h.t.Fatal(err)
	}
	if err := tomlx.Unmarshal(b, &p); err != nil {
		h.t.Fatal(err)
	}
	return p
}

// runAsk runs with a scripted user answering prompts in order.
func (h *harness) runAsk(answers []string, args ...string) (string, string, []string, int) {
	var out, errb bytes.Buffer
	var prompts []string
	code := Run(context.Background(), Env{
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] }, Interactive: true,
		Ask: func(p string, secret bool) (string, error) {
			if secret {
				p = "(secret) " + p
			}
			prompts = append(prompts, p)
			if len(answers) == 0 {
				return "", nil
			}
			a := answers[0]
			answers = answers[1:]
			return a, nil
		},
	}, args)
	return out.String(), errb.String(), prompts, code
}

// Milestone 4 "done when" (CLI part): one command takes a fresh profile to a
// scaffolded day that runs, tests with its samples, and was fetched already.
func TestSetupManagedNonInteractive(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Minute))
	out, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go")
	if code != 0 {
		t.Fatalf("setup: %d\n%s\n%s", code, out, e)
	}
	repo := filepath.Join(h.env["HOME"], "adventofcode-2026")
	for _, f := range []string{"aoc.toml", "go.mod", ".gitignore", "README.md", "d03/main.go", "d03/main_test.go"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if !strings.Contains(out, "fetched: day 3") || !strings.Contains(out, "next: aoc run 3") {
		t.Fatalf("summary:\n%s", out)
	}
	p := h.profile()
	if p.Contact != "me@example.invalid" || p.Level != "managed" || p.Lang != "go" || p.Repo != "~/adventofcode-2026" || p.Gateway.MinInterval != "10ms" {
		t.Fatalf("profile: %+v", p)
	}
	if _, err := exec.LookPath("git"); err == nil {
		if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
			t.Error("repo not git-initialised")
		}
	}

	// Runnable: the stub answers "0" (unverified), with metrics.
	out, e, code = h.run("run", "3", "-p", "1")
	if code != 0 || !strings.Contains(out, "day 3 part 1: 0") {
		t.Fatalf("run: %d\n%s\n%s", code, out, e)
	}
	// aoc test passes the confirmed sample: the stub's "0" fails it.
	h.run("samples", "confirm", "-day", "3", "-part", "1", h.firstSample(3))
	out, e, code = h.run("test", "3")
	if code == 0 || !strings.Contains(out+e, "1 confirmed sample") || !strings.Contains(out+e, `want "`) {
		t.Fatalf("test with a failing sample: %d\n%s\n%s", code, out, e)
	}
	// Solve it for real (the fake puzzle sums the numbers) and the test passes.
	main := filepath.Join(repo, "d03", "main.go")
	src, _ := os.ReadFile(main)
	src = bytes.Replace(src, []byte(`return "0" // TODO: part 1`), []byte(`n := 0
		for _, l := range lines {
			v, _ := strconv.Atoi(strings.TrimSpace(l))
			n += v
		}
		return strconv.Itoa(n)`), 1)
	os.WriteFile(main, src, 0o644)
	if out, e, code = h.run("test", "3"); code != 0 {
		t.Fatalf("test after solving: %d\n%s\n%s", code, out, e)
	}

	// Running setup again changes nothing in the repo.
	out, e, code = h.run("setup", "-yes")
	if code != 0 || strings.Contains(out, "created") {
		t.Fatalf("second setup: %d\n%s\n%s", code, out, e)
	}
	if b, _ := os.ReadFile(main); !bytes.Equal(b, src) {
		t.Fatal("second setup overwrote the solution")
	}
}

func (h *harness) firstSample(day int) string {
	h.t.Helper()
	out, _, _ := h.run("samples", "-day", "3")
	for _, f := range strings.Fields(out) {
		if len(f) == 10 && strings.Trim(f, "0123456789abcdef") == "" {
			return f
		}
	}
	h.t.Fatalf("no sample id in:\n%s", out)
	return ""
}

// Interactive: every question is asked once, defaults apply on Enter, the
// cookie prompt is hidden and the cookie is never printed.
func TestSetupInteractive(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	// The first cookie paste is not a cookie: explained and asked again.
	answers := []string{"me@example.invalid", "", "~/aoc", "node", "s3cr3t", "session=" + testCookie}
	out, e, prompts, code := h.runAsk(answers, "setup")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	if len(prompts) != 6 || !strings.HasPrefix(prompts[4], "(secret) Session cookie") || !strings.HasPrefix(prompts[5], "(secret) Session cookie") {
		t.Fatalf("prompts: %q", prompts)
	}
	if strings.Contains(out+e, testCookie[:16]) || strings.Contains(out+e, "s3cr3t") {
		t.Fatal("cookie printed")
	}
	// Every answer says what it does; the cookie step explains itself.
	for _, want := range []string{
		"-> sent as the contact in the User-Agent", "-> aoc scaffolds each day", "(will be created)", "-> days are scaffolded from the node templates",
		"Where to find it", "\"session\"", "not stored: a session cookie consists of 0-9 and a-f", "-> stored in", "ends ..." + testCookie[len(testCookie)-4:],
	} {
		if !strings.Contains(out+e, want) {
			t.Errorf("setup output lacks %q:\n%s\n%s", want, out, e)
		}
	}
	p := h.profile()
	if p.Level != "managed" || p.Lang != "node" || p.Repo != "~/aoc" {
		t.Fatalf("profile: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(h.env["HOME"], "aoc", "d01", "main.ts")); err != nil {
		t.Fatal("day 1 not scaffolded before the event starts")
	}
	if b, _ := os.ReadFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "secrets", "aoc-session")); strings.TrimSpace(string(b)) != testCookie {
		t.Fatal("cookie not stored")
	}
	// An invalid answer is asked again.
	h2 := newHarness(t, calendar.Unlock(2026, 1))
	_, _, prompts, code = h2.runAsk([]string{"me@x.invalid", "lots", "byo"}, "setup", "-repo", t.TempDir())
	if code == 0 || len(prompts) < 3 || !strings.HasPrefix(prompts[2], "Handholding") {
		t.Fatalf("re-ask: %d %q", code, prompts) // byo then fails: no contract in the empty repo
	}
}

func TestSetupAssistedAndBYO(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "mine")
	out, e, code := h.run("setup", "-yes", "-contact", "me@x.invalid", "-level", "assisted", "-repo", repo,
		"-executor", "go", "-run", "go run ./cmd {day} {part} {input}", "-test", "go test ./...")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	b, _ := os.ReadFile(filepath.Join(repo, "aoc.toml"))
	if !strings.Contains(string(b), `run = "go run ./cmd {day} {part} {input}"`) || !strings.Contains(string(b), "schema = 1") {
		t.Fatalf("aoc.toml:\n%s", b)
	}
	if p := h.profile(); p.Solution == nil || p.Solution.Test != "go test ./..." {
		t.Fatalf("profile: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(repo, "d01")); err == nil {
		t.Fatal("assisted scaffolded a day")
	}
	if _, e, code := h.run("new", "1"); code == 0 || !strings.Contains(e, "managed") {
		t.Fatalf("aoc new on assisted: %d %s", code, e)
	}

	// BYO: an existing contract is required and left untouched.
	byo := t.TempDir()
	if _, e, code := h.run("setup", "-yes", "-level", "byo", "-repo", byo); code == 0 || !strings.Contains(e, "no aoc.toml or Makefile") {
		t.Fatalf("byo without a contract: %d %s", code, e)
	}
	os.WriteFile(filepath.Join(byo, "Makefile"), []byte("AOC_EXECUTOR := go\n"), 0o644)
	if out, e, code := h.run("setup", "-yes", "-level", "byo", "-repo", byo); code != 0 {
		t.Fatalf("byo: %d\n%s\n%s", code, out, e)
	}
	if entries, _ := os.ReadDir(byo); len(entries) != 1 {
		t.Fatalf("byo touched the repo: %v", entries)
	}
}

func TestSetupNeedsAContact(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1))
	if _, e, code := h.run("setup", "-yes"); code == 0 || !strings.Contains(e, "contact address is required") {
		t.Fatalf("%d %s", code, e)
	}
}

// Quitting at any question (here: the cookie) leaves nothing behind: no
// repo files, no profile, no cookie.
func TestSetupWritesNothingUntilEveryQuestionIsAnswered(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "solutions")
	prof := filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml")
	os.Remove(prof)
	var out, errb bytes.Buffer
	n := 0
	code := Run(context.Background(), Env{
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] }, Interactive: true,
		Ask: func(p string, secret bool) (string, error) {
			n++
			if secret {
				return "", errors.New("interrupted") // ctrl-c at the cookie
			}
			return map[int]string{1: "me@example.invalid", 2: "", 3: repo, 4: "go"}[n], nil
		},
	}, []string{"setup"})
	if code == 0 {
		t.Fatalf("setup succeeded:\n%s", out.String())
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatal("the repo was created before every question was answered")
	}
	if _, err := os.Stat(prof); !os.IsNotExist(err) {
		t.Fatal("the profile was written")
	}
}

// A directory with files but no contract is not silently scaffolded into.
func TestSetupAsksBeforeUsingAForeignDirectory(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	foreign := t.TempDir()
	os.WriteFile(filepath.Join(foreign, "go.mod"), []byte("module other\n"), 0o644)
	os.WriteFile(filepath.Join(foreign, "README.md"), []byte("another project\n"), 0o644)
	fresh := filepath.Join(t.TempDir(), "solutions")

	// Interactive: asked; "no" asks for the directory again.
	out, e, prompts, code := h.runAsk([]string{"me@example.invalid", "", foreign, "n", fresh, "go", ""}, "setup")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if len(prompts) < 5 || !strings.Contains(prompts[3], "README.md, go.mod") || !strings.Contains(prompts[3], "Use it anyway?") {
		t.Fatalf("prompts: %q", prompts)
	}
	if _, err := os.Stat(filepath.Join(foreign, "aoc.toml")); !os.IsNotExist(err) {
		t.Fatal("scaffolded into the foreign directory")
	}
	if _, err := os.Stat(filepath.Join(fresh, "aoc.toml")); err != nil {
		t.Fatal("the second directory was not used")
	}

	// Non-interactive: refused, unless -force.
	h2 := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	if _, e, code := h2.run("setup", "-yes", "-contact", "me@example.invalid", "-repo", foreign); code == 0 || !strings.Contains(e, "-force") {
		t.Fatalf("-yes into a foreign directory: %d %s", code, e)
	}
	if _, e, code := h2.run("setup", "-yes", "-contact", "me@example.invalid", "-repo", foreign, "-force"); code != 0 {
		t.Fatalf("-force: %s", e)
	}
	if _, err := os.Stat(filepath.Join(foreign, "aoc.toml")); err != nil {
		t.Fatal("-force did not scaffold")
	}
}
