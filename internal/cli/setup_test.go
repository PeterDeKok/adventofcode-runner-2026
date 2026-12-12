package cli

import (
	"bytes"
	"context"
	"errors"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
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
			if len(prompts) > 40 {
				return "", errors.New("asked too often: the same question loops")
			}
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
	if !strings.Contains(out, "fetched: day 3") || !strings.Contains(out, "next: aoc run 3") || !strings.Contains(out, "aoc test 3") {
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

	// Runnable: the stub builds, runs and says it is not solved yet.
	out, e, code = h.run("run", "3", "-p", "1")
	if code != 0 || !strings.Contains(out, "day 3 part 1: -  [failed]") || !strings.Contains(out, "not solved yet") {
		t.Fatalf("run: %d\n%s\n%s", code, out, e)
	}
	// aoc test passes the confirmed sample: the unsolved stub fails it.
	h.run("samples", "confirm", "-day", "3", "-part", "1", h.firstSample(3))
	out, e, code = h.run("test", "3")
	if code == 0 || !strings.Contains(out+e, "1 confirmed sample") || !strings.Contains(out+e, "not solved yet") {
		t.Fatalf("test with a failing sample: %d\n%s\n%s", code, out, e)
	}
	// Solve it for real (the fake puzzle sums the numbers) and the test passes.
	main := filepath.Join(repo, "d03", "main.go")
	src, _ := os.ReadFile(main)
	src = bytes.Replace(src, []byte(`return 0, errors.New("not solved yet") // TODO: part 1`), []byte(`n := 0
		for _, l := range lines {
			v, err := strconv.Atoi(strings.TrimSpace(l))
			if err != nil {
				return 0, fmt.Errorf("line %q: %w", l, err)
			}
			n += v
		}
		return n, nil`), 1)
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
	answers := []string{"me@example.invalid", "", "~/aoc", "node", "", "file", "s3cr3t", "session=" + testCookie}
	out, e, prompts, code := h.runAsk(answers, "setup")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	if len(prompts) != 9 || !strings.HasPrefix(prompts[8], "Start at login") || !strings.HasPrefix(prompts[4], "Shared code [lib]") || !strings.HasPrefix(prompts[5], "Cookie store") || !strings.HasPrefix(prompts[6], "(secret) Session cookie") || !strings.HasPrefix(prompts[7], "(secret) Session cookie") {
		t.Fatalf("prompts: %q", prompts)
	}
	if strings.Contains(out+e, testCookie[:16]) || strings.Contains(out+e, "s3cr3t") {
		t.Fatal("cookie printed")
	}
	// Every answer says what it does; the cookie step explains itself.
	for _, want := range []string{
		"✓ Contact address  me@example.invalid  sent in the User-Agent", "1) managed", "aoc scaffolds each day", "days are scaffolded in",
		"F12", "\"session\"", "✗ a session cookie consists of 0-9 and a-f", "plain text, readable by you alone", "ends ..." + testCookie[len(testCookie)-4:],
		"ok   cookie stored (file store)", "next: aoc run 1",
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
			return map[int]string{1: "me@example.invalid", 2: "", 3: repo, 4: "go", 5: "file"}[n], nil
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
	out, e, prompts, code := h.runAsk([]string{"me@example.invalid", "", foreign, "n", fresh, "go", "", "file", ""}, "setup")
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

// The agent store: the cookie is encrypted with a key from an SSH agent
// (a throwaway ssh-agent here), never kept in plain text; switching stores
// moves it and leaves no copy behind; "none" removes it.
func TestSetupSecretStores(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not available")
		}
	}
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	dir := t.TempDir()
	key, sock := filepath.Join(dir, "k"), filepath.Join(dir, "agent.sock")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "aoc secrets test", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	agent := exec.Command("ssh-agent", "-D", "-a", sock)
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agent.Process.Kill(); agent.Wait() })
	// ssh-agent is another process: polling for its socket is all there is.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ssh-agent did not create its socket")
		}
	}
	add := exec.Command("ssh-add", "-q", key)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("ssh-add: %v %s", err, out)
	}
	h.env["SSH_AUTH_SOCK"] = sock
	secretsDir := filepath.Join(h.env["AOC_CONFIG_DIR"], "secrets")
	plain := filepath.Join(secretsDir, "aoc-session")
	repo := filepath.Join(t.TempDir(), "solutions")

	// agent (offered first: the agent has a key), key 1, a cookie.
	out, e, prompts, code := h.runAsk([]string{"me@example.invalid", "", repo, "go", "", "", "1", testCookie}, "setup")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if !strings.Contains(prompts[5], "[agent]") || !strings.Contains(out, "aoc secrets test") || !strings.Contains(out, "Ed25519 signs the same way") {
		t.Fatalf("agent not offered or not explained: %q\n%s", prompts, out)
	}
	// The socket is kept: a daemon started at login may get another agent.
	if p := h.profile(); p.Secret.Store != "agent" || !strings.HasPrefix(p.Secret.AgentKey, "SHA256:") || p.Secret.AgentSocket != sock {
		t.Fatalf("profile: %+v", p.Secret)
	}
	vault, _ := os.ReadFile(filepath.Join(secretsDir, "vault.json"))
	if len(vault) == 0 || strings.Contains(string(vault), testCookie) {
		t.Fatal("no vault, or plaintext in it")
	}
	if _, err := os.Stat(plain); !os.IsNotExist(err) {
		t.Fatal("a plain-text copy exists")
	}
	if o, _, _ := h.run("cookie", "status"); !strings.Contains(o, "store: agent") {
		t.Fatalf("status: %s", o)
	}

	// Another agent key, keeping the cookie (Enter): re-encrypted for it.
	key2 := filepath.Join(dir, "k2")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "aoc secrets test 2", "-f", key2).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	add2 := exec.Command("ssh-add", "-q", key2)
	add2.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	if out, err := add2.CombinedOutput(); err != nil {
		t.Fatalf("ssh-add: %v %s", err, out)
	}
	first := h.profile().Secret.AgentKey
	if out, e, _, code := h.runAsk([]string{"", "", "", "", "", "", "2", ""}, "setup"); code != 0 || !strings.Contains(out, "re-encrypted for the new agent key") {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if h.profile().Secret.AgentKey == first {
		t.Fatal("key not changed")
	}
	a, err := app.Open(app.Options{Getenv: func(k string) string { return h.env[k] }})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := a.Secrets.Get(secrets.SessionCookie); err != nil || v != testCookie {
		t.Fatalf("cookie under the new key: %v", err)
	}

	// Switch to file, keeping the cookie (Enter): moved, vault emptied.
	if _, e, _, code := h.runAsk([]string{"", "", "", "", "", "file", ""}, "setup"); code != 0 {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(plain); strings.TrimSpace(string(b)) != testCookie {
		t.Fatal("cookie not moved to the file store")
	}
	if vault, _ := os.ReadFile(filepath.Join(secretsDir, "vault.json")); strings.Contains(string(vault), `"aoc-session"`) {
		t.Fatal("the vault still holds the cookie")
	}

	// none: the cookie is removed, and nothing asks for one.
	out, e, prompts, code = h.runAsk([]string{"", "", "", "", "", "none"}, "setup")
	if code != 0 || len(prompts) != 7 {
		t.Fatalf("%d %q %s %s", code, prompts, out, e)
	}
	if _, err := os.Stat(plain); !os.IsNotExist(err) {
		t.Fatal("cookie kept with store none")
	}
	if _, e, code := h.run("cookie", "set"); code == 0 || !strings.Contains(e, "no secrets by choice") {
		t.Fatalf("cookie set with none: %d %s", code, e)
	}
}

// Code before unlock is a managed-repo setting, a flag like -readme.
func TestSetupEarlyCode(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-early-code", "yes"); code != 0 {
		t.Fatal(e)
	}
	if !h.profile().EarlyCode {
		t.Fatal("early_code not written")
	}
	if _, e, code := h.run("setup", "-yes", "-early-code", "no"); code != 0 || h.profile().EarlyCode {
		t.Fatalf("not turned off: %s", e)
	}
	for _, f := range Fields() {
		if f.Key == "early_code" {
			d := &Draft{P: config.Profile{Level: config.LevelAssisted}}
			if !f.CLIOnly || f.Shown(d) {
				t.Fatal("early_code: CLI only, managed only")
			}
			return
		}
	}
	t.Fatal("no early_code field")
}

// An older managed repo's go build gains -tags "{tags}" only when setup is
// told to (-build-tags yes, or the question): -yes alone leaves it alone.
func TestSetupOffersModeTags(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	toml := filepath.Join(h.env["HOME"], "adventofcode-2026", "aoc.toml")
	old := "schema = 1\nlayout = \"d{dd}\"\nexecutor = \"go\"\nbuild = \"go build -o bin/{bin} ./{dir}\"\nrun = \"bin/{bin} {part} {input}\"\ntest = \"go test ./{dir}\"\n"
	os.WriteFile(toml, []byte(old), 0o644)
	if _, e, code := h.run("setup", "-yes"); code != 0 {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(toml); string(b) != old {
		t.Fatalf("changed without being asked:\n%s", b)
	}
	out, e, code := h.run("setup", "-yes", "-build-tags", "yes")
	if code != 0 || !strings.Contains(out, `take -tags "{tags}"`) {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if b, _ := os.ReadFile(toml); !strings.Contains(string(b), `build = "go build -tags \"{tags}\" -o bin/{bin} ./{dir}"`) ||
		!strings.Contains(string(b), `test = "go test -tags \"{tags}\" ./{dir}"`) {
		t.Fatalf("not added:\n%s", b)
	}
}

// prevRepo makes a year's repo that declares lib/ as shared code, with a
// tracked file there, one only ignored, and a day's code (not shared).
func prevRepo(t *testing.T, dir string) {
	t.Helper()
	for name, body := range map[string]string{
		"aoc.toml":    "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n\n[shared]\npaths = [\"lib\"]\ntest = \"go test ./lib/... # mine\"\n",
		".gitignore":  "*.out\n",
		"lib/grid.go": "package lib // last year\n", "lib/x.out": "ignored", "d01/main.go": "package main\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

// Managed setup asks where shared code lives and writes [shared]; a new
// year's repo starts with last year's shared code (tracked files only)
// unless told not to; "none" writes nothing; an existing repo is left as it
// is.
func TestSetupSharedCode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	home := h.env["HOME"]
	prevRepo(t, filepath.Join(home, "adventofcode-2025"))
	repo := filepath.Join(home, "adventofcode-2026")
	out, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-repo", "~/adventofcode-2026")
	if code != 0 {
		t.Fatalf("%s %s", out, e)
	}
	c, err := contract.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := c.SharedTestPlan(""); strings.Join(c.SharedPaths(), ",") != "lib" || p.Run != "go test ./lib/... # mine" {
		t.Fatalf("[shared]: %q %q\n%s", c.SharedPaths(), p.Run, out)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "lib", "grid.go")); string(b) != "package lib // last year\n" || !strings.Contains(out, "copied 1 file(s) of shared code") {
		t.Fatalf("not carried: %q\n%s", b, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "lib", "x.out")); err == nil {
		t.Fatal("an ignored file was carried")
	}
	if _, err := os.Stat(filepath.Join(repo, "d01", "main.go")); err != nil {
		t.Fatal("day 1 not scaffolded")
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "d01", "main.go")); string(b) == "package main\n" {
		t.Fatal("a day's code was carried as shared code")
	}
	if exec.Command("git", "-C", repo, "check-ignore", "-q", "lib/grid.go").Run() == nil {
		t.Fatal("the allow-list ignores the carried code")
	}
	// Run again: the repo exists, nothing is copied or changed.
	os.WriteFile(filepath.Join(repo, "lib", "grid.go"), []byte("package lib // edited\n"), 0o644)
	before, _ := os.ReadFile(filepath.Join(repo, "aoc.toml"))
	if out, e, code := h.run("setup", "-yes"); code != 0 || strings.Contains(out, "copied") {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if after, _ := os.ReadFile(filepath.Join(repo, "aoc.toml")); string(after) != string(before) {
		t.Fatal("an existing repo's aoc.toml changed")
	}

	// Told not to carry, and none: a bare repo, no section.
	h2 := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	prevRepo(t, filepath.Join(h2.env["HOME"], "adventofcode-2025"))
	if _, e, code := h2.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-repo", "~/adventofcode-2026", "-carry-shared", "no", "-shared", "none"); code != 0 {
		t.Fatal(e)
	}
	repo2 := filepath.Join(h2.env["HOME"], "adventofcode-2026")
	if _, err := os.Stat(filepath.Join(repo2, "lib")); err == nil {
		t.Fatal("carried though told not to")
	}
	if c, _ := contract.Load(repo2); c.SharedPaths() != nil {
		t.Fatal("none wrote a [shared] section")
	}
	if _, e, code := h2.run("setup", "-yes", "-shared", "../out"); code != 2 || !strings.Contains(e, "-shared") {
		t.Fatalf("a path outside the repo: %d %s", code, e)
	}
}

// aoc new that creates a year's repo offers last year's shared code: with a
// terminal it asks, -carry-shared answers, without either nothing is copied.
func TestNewCarriesSharedCode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Hour))
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-lang", "go", "-repo", "~/adventofcode-2026"); code != 0 {
		t.Fatal(e)
	}
	home := h.env["HOME"]
	prevRepo(t, filepath.Join(home, "adventofcode-2023"))
	if _, e, code := h.run("new", "-year", "2024", "1"); code != 0 {
		t.Fatal(e)
	}
	if _, err := os.Stat(filepath.Join(home, "adventofcode-2024", "lib")); err == nil {
		t.Fatal("copied without being asked")
	}
	prevRepo(t, filepath.Join(home, "adventofcode-2020"))
	var outb, errb bytes.Buffer
	var asked []string
	code := Run(context.Background(), Env{Stdout: &outb, Stderr: &errb, Getenv: func(k string) string { return h.env[k] },
		Confirm: func(p string) (bool, error) { asked = append(asked, p); return true, nil }}, []string{"new", "-year", "2021", "1"})
	if code != 0 || !strings.Contains(outb.String(), "copied 1 file(s)") || len(asked) != 1 || !strings.Contains(asked[0], "(lib)") {
		t.Fatalf("%d %q %s %s", code, asked, outb.String(), errb.String())
	}
	if c, _ := contract.Load(filepath.Join(home, "adventofcode-2021")); strings.Join(c.SharedPaths(), ",") != "lib" {
		t.Fatal("[shared] not declared in the new repo")
	}
	prevRepo(t, filepath.Join(home, "adventofcode-2017"))
	if out, e, code := h.run("new", "-year", "2018", "-carry-shared", "yes", "1"); code != 0 || !strings.Contains(out, "copied 1 file(s)") {
		t.Fatalf("%d %s %s", code, out, e)
	}
}

// ownerProfile is a profile like the owner's: default year 0 (the current
// event), the profile repo named after 2026, and [years.2024]/[years.2025]
// repos elsewhere. Each repo is an older managed repo without {tags}.
func ownerProfile(t *testing.T, h *harness) (home string, repos map[int]string) {
	t.Helper()
	home = h.env["HOME"]
	repos = map[int]string{
		2026: filepath.Join(home, "aoc", "adventofcode-2026"),
		2015: filepath.Join(home, "aoc", "adventofcode-2015"),
		2024: filepath.Join(home, "old", "aoc24"),
		2025: filepath.Join(home, "old", "aoc25"),
	}
	for _, r := range repos {
		os.MkdirAll(r, 0o755)
		os.WriteFile(filepath.Join(r, "aoc.toml"), []byte(oldManagedToml), 0o644)
	}
	prof := "schema = 1\ncontact = \"me@example.invalid\"\nrepo = \"~/aoc/adventofcode-2026\"\nlevel = \"managed\"\nlang = \"go\"\nlayout = \"d{dd}\"\n" +
		"[years.2024]\nrepo = \"~/old/aoc24\"\n[years.2025]\nrepo = \"~/old/aoc25\"\n[gateway]\nmin_interval = \"10ms\"\n"
	os.WriteFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml"), []byte(prof), 0o600)
	return home, repos
}

const oldManagedToml = "schema = 1\nlayout = \"d{dd}\"\nexecutor = \"go\"\nbuild = \"go build -o bin/{bin} ./{dir}\"\nrun = \"bin/{bin} {part} {input}\"\ntest = \"go test ./{dir}\"\n"

// -year picks which year's repo setup works on, resolved as runs resolve
// it; it never becomes the default year, and the profile repo stays.
func TestSetupYearPicksTheYearsRepo(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	_, repos := ownerProfile(t, h)
	out, e, code := h.run("setup", "-yes", "-build-tags", "yes", "-shared", "lib", "-year", "2015")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	if !strings.HasPrefix(out, "setup: 2015's repo ~/aoc/adventofcode-2015 (named after the year, next to the profile repo); default year current (2026)\n") {
		t.Fatalf("does not say what it works on first:\n%s", out)
	}
	b, _ := os.ReadFile(filepath.Join(repos[2015], "aoc.toml"))
	if !strings.Contains(string(b), `-tags \"{tags}\"`) || !strings.Contains(string(b), "[shared]") {
		t.Fatalf("2015's repo not set up:\n%s\n%s", b, out)
	}
	for _, y := range []int{2026, 2024, 2025} {
		if b, _ := os.ReadFile(filepath.Join(repos[y], "aoc.toml")); string(b) != oldManagedToml {
			t.Fatalf("%d's repo changed:\n%s", y, b)
		}
	}
	p := h.profile()
	if p.Year != 0 || p.Repo != "~/aoc/adventofcode-2026" || len(p.Years) != 2 || p.Years["2024"].Repo != "~/old/aoc24" {
		t.Fatalf("profile: %+v", p)
	}

	// A [years.2024] repo is honoured.
	out, e, code = h.run("setup", "-yes", "-build-tags", "yes", "-year", "2024")
	if code != 0 || !strings.Contains(out, "2024's repo ~/old/aoc24 ([years.2024] repo)") {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	if b, _ := os.ReadFile(filepath.Join(repos[2024], "aoc.toml")); !strings.Contains(string(b), `-tags \"{tags}\"`) {
		t.Fatalf("2024's repo not changed:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(repos[2026], "aoc.toml")); string(b) != oldManagedToml {
		t.Fatalf("2026's repo changed:\n%s", b)
	}
	if p := h.profile(); p.Year != 0 {
		t.Fatalf("default year: %d", p.Year)
	}
}

// -default-year is the one way to change the default year.
func TestSetupDefaultYear(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	ownerProfile(t, h)
	if out, e, code := h.run("setup", "-yes", "-default-year", "2015"); code != 0 || h.profile().Year != 2015 {
		t.Fatalf("%d %+v\n%s\n%s", code, h.profile(), out, e)
	}
	if p := h.profile(); p.Repo != "~/aoc/adventofcode-2026" || len(p.Years) != 2 {
		t.Fatalf("repos changed: %+v", p)
	}
	if out, e, code := h.run("setup", "-yes", "-default-year", "current"); code != 0 || h.profile().Year != 0 {
		t.Fatalf("%d %+v\n%s\n%s", code, h.profile(), out, e)
	}
	for _, bad := range []string{"1999", "2027", "soon"} {
		if _, e, code := h.run("setup", "-yes", "-default-year", bad); code != 2 || !strings.Contains(e, "-default-year") {
			t.Fatalf("%s: %d %s", bad, code, e)
		}
	}
}

// -repo with another year's -year is that year's [years.YYYY] repo.
func TestSetupRepoForAnotherYear(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	home, repos := ownerProfile(t, h)
	out, e, code := h.run("setup", "-yes", "-year", "2015", "-repo", "~/elsewhere/aoc15", "-day", "1")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, e)
	}
	p := h.profile()
	if p.Years["2015"].Repo != "~/elsewhere/aoc15" || p.Repo != "~/aoc/adventofcode-2026" || p.Year != 0 || p.Years["2024"].Repo != "~/old/aoc24" {
		t.Fatalf("profile: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(home, "elsewhere", "aoc15", "aoc.toml")); err != nil {
		t.Fatalf("the new repo was not started: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(repos[2015], "aoc.toml")); string(b) != oldManagedToml {
		t.Fatal("the default-name repo was changed")
	}
	// The profile repo's own year still sets the profile repo.
	if _, e, code := h.run("setup", "-yes", "-year", "2026", "-repo", "~/aoc/adventofcode-2026"); code != 0 {
		t.Fatal(e)
	}
	if p := h.profile(); p.Years["2026"].Repo != "" || p.Repo != "~/aoc/adventofcode-2026" {
		t.Fatalf("own year: %+v", p)
	}
}
