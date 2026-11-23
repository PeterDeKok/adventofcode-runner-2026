package cli

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
)

type harness struct {
	t   *testing.T
	env map[string]string
	srv *fakeaoc.Server
}

func newHarness(t *testing.T, fakeNow time.Time) *harness {
	t.Helper()
	// No test may reach the developer's real SSH agent (it would ask them to
	// approve a signature): anything that bypasses the harness environment
	// finds a dead socket instead.
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "no-agent-in-tests.sock"))
	dir := t.TempDir()
	off, anchored, _ := clock.ParseFakeNow(fakeNow.Format(time.RFC3339))
	srv := fakeaoc.New(2026, 12, off)
	fake := httptest.NewServer(srv)
	t.Cleanup(fake.Close)
	cfg := filepath.Join(dir, "cfg")
	os.MkdirAll(cfg, 0o700)
	os.WriteFile(filepath.Join(cfg, "profile.toml"), []byte("schema = 1\nyear = 2026\n[gateway]\nmin_interval = \"10ms\"\n"), 0o600)
	return &harness{t: t, srv: srv, env: map[string]string{
		"AOC_BASE_URL":   fake.URL,
		"AOC_RUN_MODE":   "native", // VM runs have their own tests (internal/vm)
		"AOC_FAKE_NOW":   anchored,
		"AOC_DATA_DIR":   filepath.Join(dir, "data"),
		"AOC_CONFIG_DIR": cfg,
		"HOME":           dir,
	}}
}

func (h *harness) run(args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), Env{
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] },
	}, args)
	return out.String(), errb.String(), code
}

func TestFetchStatusSamplesStory(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	if _, e, code := h.run("fetch", "3"); code == 0 || !strings.Contains(e, "not unlocked") {
		t.Fatalf("fetch of a locked day: %d %s", code, e)
	}
	if out, e, code := h.run("fetch", "2"); code != 0 || !strings.Contains(out, "story fetched, input fetched") {
		t.Fatalf("fetch: %d %s %s", code, out, e)
	}
	out, _, _ := h.run("status")
	if !regexp.MustCompile(`(?m)^2\s+unlocked\s+part 1\s+cached`).MatchString(out) || !regexp.MustCompile(`(?m)^3\s+locked`).MatchString(out) {
		t.Fatalf("status:\n%s", out)
	}
	out, _, _ = h.run("samples", "2")
	fields := strings.Fields(strings.Split(out, "\n")[1])
	if len(fields) < 4 || fields[2] != "14" || fields[3] != "suggested" {
		t.Fatalf("samples:\n%s", out)
	}
	if _, e, code := h.run("samples", "confirm", "-day", "2", fields[0]); code != 0 {
		t.Fatal(e)
	}
	if out, _, _ = h.run("samples", "2"); !strings.Contains(out, "confirmed") {
		t.Fatalf("not confirmed:\n%s", out)
	}
	if out, _, _ = h.run("story", "d02"); !strings.Contains(out, "Invented Puzzle 2") {
		t.Fatalf("story:\n%s", out)
	}
	if n := len(h.srv.Requests()); n != 2 {
		t.Fatalf("want 2 requests, got %d", n)
	}
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1))
	if _, _, code := h.run("nope"); code != 2 {
		t.Fatal("unknown command")
	}
	if _, _, code := h.run("fetch"); code != 2 {
		t.Fatal("missing day")
	}
	if _, e, code := h.run("fetch", "13"); code != 1 || !strings.Contains(e, "days 1-12") {
		t.Fatalf("out of range day: %d %s", code, e)
	}
	if out, _, code := h.run("help"); code != 0 || !strings.Contains(out, "leaderboard") || strings.Contains(out, "watch") || strings.Contains(out, "fake-server") {
		t.Fatal("help")
	}
}

func TestCookieCommandsNeverPrintTheCookie(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1))
	var out, errb bytes.Buffer
	code := Run(context.Background(), Env{
		Stdin: strings.NewReader("session=" + testCookie + "\n"), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return h.env[k] },
	}, []string{"cookie", "set"})
	if code != 0 {
		t.Fatal(errb.String())
	}
	o2, e2, _ := h.run("cookie", "status")
	for _, s := range []string{out.String(), errb.String(), o2, e2} {
		if strings.Contains(s, testCookie[:16]) {
			t.Fatal("cookie printed")
		}
	}
	b, _ := os.ReadFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "secrets", "aoc-session"))
	if strings.TrimSpace(string(b)) != testCookie {
		t.Fatalf("stored %q", b)
	}
}

func TestEveryFormatIsVersioned(t *testing.T) {
	all := formats.All()
	if len(all) < 5 {
		t.Fatalf("only %d formats registered", len(all))
	}
	for _, f := range all {
		if f.Schema < 1 {
			t.Errorf("%s has no schema version", f.Name)
		}
		if f.Example != nil {
			fs := formats.Fields(f.Example)
			if len(fs) == 0 || fs[0].Key != "schema" {
				t.Errorf("%s: first field must be schema", f.Name)
			}
		}
	}
	md := formats.Markdown()
	for _, want := range []string{"## answers", "## submissions", "## http-response", "## profile"} {
		if !strings.Contains(md, want) {
			t.Errorf("FORMATS.md lacks %s", want)
		}
	}
}

func TestRunAndSubmitFromTheCLI(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	repo, _ := filepath.Abs(filepath.Join("..", "..", "examples", "go-toml"))
	if _, _, code := h.run("fetch", "2"); code != 0 {
		t.Fatal("fetch")
	}
	out, e, code := h.run("run", "2", "-repo", repo)
	if code != 0 || !strings.Contains(out, "[unverified]") {
		t.Fatalf("run: %d\n%s\n%s", code, out, e)
	}
	answer := strings.Fields(strings.TrimPrefix(out, "day 2 part 1: "))[0]

	// Without a terminal, nothing is submitted.
	if _, e, code := h.run("submit", "2"); code != 1 || !strings.Contains(e, "confirmation") {
		t.Fatalf("submitted without confirmation: %s", e)
	}
	var asked string
	var o bytes.Buffer
	code = Run(context.Background(), Env{
		Stdout: &o, Stderr: &o, Getenv: func(k string) string { return h.env[k] },
		Confirm: func(p string) (bool, error) { asked = p; return true, nil },
	}, []string{"submit", "2"})
	if code != 0 || !strings.Contains(asked, answer) || !strings.Contains(o.String(), "accepted") {
		t.Fatalf("submit: %d %q\n%s", code, asked, o.String())
	}
	// The star's solve times: official from unlock (a minute and a bit),
	// yours from the fetch, the first command about the day.
	if out, _, _ := h.run("status"); !regexp.MustCompile(`(?m)^2\s+unlocked\s+part 2\s+cached.*\*\s+0:01:0\d\s+0:00:0\d\s*$`).MatchString(out) {
		t.Fatalf("status after accept:\n%s", out)
	}
	// Part 2 is now the default; the earlier part 1 run re-judges as correct.
	if out, _, _ := h.run("runs", "2"); !strings.Contains(out, "correct") {
		t.Fatalf("runs:\n%s", out)
	}
	if out, _, code := h.run("run", "2", "-repo", repo); code != 0 || !strings.Contains(out, "day 2 part 2:") {
		t.Fatalf("part 2 run: %s", out)
	}
}

func TestSplitAndComplete(t *testing.T) {
	args, err := Split(`submit 3 -p 2 "a b" 'c\d' e\ f`)
	if err != nil || strings.Join(args, "|") != `submit|3|-p|2|a b|c\d|e f` {
		t.Fatalf("%q %v", args, err)
	}
	if _, err := Split(`run "3`); err == nil {
		t.Fatal("unterminated quote accepted")
	}
	texts := func(cs []Completion) string {
		var s []string
		for _, c := range cs {
			s = append(s, c.Text)
		}
		return strings.Join(s, ",")
	}
	none, day := CompleteCtx{}, CompleteCtx{Day: 6}
	if got := texts(Complete("ru", none)); got != "run ,runs " {
		t.Fatalf("got %q", got)
	}
	if got := texts(Complete("samples c", none)); got != "samples confirm " {
		t.Fatalf("got %q", got)
	}
	if got := texts(Complete("run 6 -sa", none)); got != "run 6 -samples " {
		t.Fatalf("got %q", got)
	}
	if got := texts(Complete("d", none)); strings.Contains(got, "dev") {
		t.Fatal("hidden command completed")
	}
	// After a word and a space: what comes next, never every flag at once.
	for line, want := range map[string]string{
		"run ":           "run 6 ", // the day in view
		"run 6 ":         "",       // flags only after a "-"
		"run 6 -p ":      "run 6 -p 1 ,run 6 -p 2 ",
		"run 6 -p 1 -pa": "", // -p given: -part is the same flag
		"run 6 -d":       "", // the day is given: no -day
	} {
		if got := texts(Complete(line, day)); got != want {
			t.Errorf("complete %q: %q, want %q", line, got, want)
		}
	}
	if got := texts(Complete("asdf ", none)); got != "" {
		t.Errorf("after an unknown word: %q", got)
	}
	if got := texts(Complete("run ", none)); got != "" {
		t.Errorf("no day in view: %q", got)
	}
	if got := texts(Complete("samples ", day)); !strings.Contains(got, "samples confirm ") || strings.Contains(got, " -") {
		t.Errorf("subcommands: %q", got)
	}
}

// Review item 2: a rejected cookie is reported by `fetch` and `status`, and
// `aoc cookie set` clears the pause.
func TestRejectedCookieIsReportedAndClearedByCookieSet(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(time.Minute))
	h.srv.Sessions = map[string]fakeaoc.Member{}
	_, e, code := h.run("fetch", "1")
	if code == 0 || !strings.Contains(e, "rejected the session cookie") {
		t.Fatalf("fetch: %d %s", code, e)
	}
	o, _, _ := h.run("status")
	if !strings.Contains(o, "auto-fetch paused") {
		t.Fatalf("status does not show the pause:\n%s", o)
	}
	var out, errb bytes.Buffer
	if Run(context.Background(), Env{
		Stdin: strings.NewReader(strings.Repeat("ab", 64) + "\n"), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return h.env[k] },
	}, []string{"cookie", "set"}) != 0 {
		t.Fatal(errb.String())
	}
	if o, _, _ := h.run("status"); strings.Contains(o, "auto-fetch paused") {
		t.Fatalf("cookie set did not clear the pause:\n%s", o)
	}
}

// testCookie is an invented session cookie value (128 hex characters).
const testCookie = "53616c7465645f5f53616c7465645f5f53616c7465645f5f53616c7465645f5f53616c7465645f5f53616c7465645f5f53616c7465645f5f53616c7465645f5f"

func TestExtractCookie(t *testing.T) {
	for _, in := range []string{
		testCookie,
		"  " + strings.ToUpper(testCookie) + "\n",
		"session=" + testCookie,
		"Cookie: _ga=GA1.2.3; session=" + testCookie + "; _gid=x",
		"cookie: session=" + testCookie,
		"curl 'https://adventofcode.com/2025/day/1' -H 'cookie: session=" + testCookie + "'",
	} {
		if v, err := ExtractCookie(in); err != nil || v != testCookie {
			t.Errorf("%q: %q %v", in, v, err)
		}
	}
	for in, want := range map[string]string{
		"abcdef":                     "128 characters",
		"session=xyz123":             "0-9 and a-f",
		"_ga=GA1.2.3; other=1":       "no session=",
		strings.Repeat("g", 128):     "0-9 and a-f",
		"Cookie: session=" + "ab cd": "128 characters",
	} {
		if _, err := ExtractCookie(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v (want %q)", in, err, want)
		}
	}
}

// Submit warnings: one more question before the usual one, only when there
// is a warning; -ack skips the question for warnings already acknowledged
// (the dashboard's "submit anyway"), never for others.
func TestSubmitWarningsAskFirst(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	repo, _ := filepath.Abs(filepath.Join("..", "..", "examples", "go-toml"))
	if _, _, code := h.run("fetch", "2"); code != 0 {
		t.Fatal("fetch")
	}
	if out, e, code := h.run("run", "2", "-repo", repo); code != 0 {
		t.Fatalf("run: %s %s", out, e)
	}
	submit := func(answers func(string) bool, args ...string) (string, []string, int) {
		var asked []string
		var o bytes.Buffer
		code := Run(context.Background(), Env{
			Stdout: &o, Stderr: &o, Getenv: func(k string) string { return h.env[k] },
			Confirm: func(p string) (bool, error) { asked = append(asked, p); return answers(p), nil },
		}, append([]string{"submit"}, args...))
		return o.String(), asked, code
	}
	no := func(string) bool { return false }

	// The run's own answer, clean: exactly today's single question.
	out, asked, code := submit(no, "2")
	if code != 0 || len(asked) != 1 || !strings.HasPrefix(asked[0], "Submit ") || strings.Contains(out, "⚠") {
		t.Fatalf("no warnings: %d %q\n%s", code, asked, out)
	}
	// Typed, and not what the code says: the warning is printed and asked
	// about first; declining it ends there.
	out, asked, code = submit(no, "2", "0")
	if code != 0 || len(asked) != 1 || !strings.Contains(asked[0], "1 warning above: submit anyway?") ||
		!strings.Contains(out, "⚠ typed by hand: run #") || !strings.Contains(out, "hint: the answer is 0") || !strings.Contains(out, "not submitted") {
		t.Fatalf("typed: %d %q\n%s", code, asked, out)
	}
	// Acknowledged, then the usual question as it always was.
	_, asked, _ = submit(func(p string) bool { return strings.HasPrefix(p, "⚠") }, "2", "0")
	if len(asked) != 2 || asked[1] != `Submit "0" for 2026 day 2 part 1?` {
		t.Fatalf("after the acknowledgement: %q", asked)
	}
	// Acknowledged elsewhere: only the usual question; another code does not count.
	if _, asked, _ = submit(no, "2", "-ack", "typed_differs", "0"); len(asked) != 1 || !strings.HasPrefix(asked[0], "Submit ") {
		t.Fatalf("-ack: %q", asked)
	}
	if _, asked, _ = submit(no, "2", "-ack", "sample_answer", "0"); len(asked) != 1 || !strings.HasPrefix(asked[0], "⚠") {
		t.Fatalf("-ack of another warning: %q", asked)
	}
	// A negative answer after "--" (as the dashboard sends it): a hint.
	if out, _, _ = submit(no, "2", "--", "-12"); !strings.Contains(out, "hint: the answer is negative") {
		t.Fatalf("negative:\n%s", out)
	}
	// -run names the source: its answer, and no typed warning.
	b, _ := os.ReadFile(filepath.Join(h.env["AOC_DATA_DIR"], "runs", "2026", "d02.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	id := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(lines[len(lines)-1])[1]
	if out, asked, _ = submit(no, "2", "-run", id); len(asked) != 1 || !strings.HasPrefix(asked[0], "Submit ") {
		t.Fatalf("-run: %q\n%s", asked, out)
	}
	if _, e, code := h.run("submit", "2", "-run", "nosuchrun"); code != 1 || !strings.Contains(e, "no run") {
		t.Fatalf("-run unknown: %d %s", code, e)
	}
	for _, q := range h.srv.Requests() {
		if q.Method == "POST" {
			t.Fatal("a declined submit reached the server")
		}
	}
}
