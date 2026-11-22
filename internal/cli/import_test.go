package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// get fetches a page from the fake server as the test user would have saved
// it from the browser.
func (h *harness) get(t *testing.T, path string) []byte {
	t.Helper()
	req, _ := http.NewRequest("GET", h.env["AOC_BASE_URL"]+path, nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "test-session"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b
}

func personal(t *testing.T, h *harness, day int) inputs.Entry {
	t.Helper()
	e, ok, err := inputs.Store{Root: h.env["AOC_DATA_DIR"]}.Personal(2026, day)
	if err != nil || !ok {
		t.Fatalf("no personal input for day %d: %v", day, err)
	}
	return e
}

// A day solved elsewhere (another tool, the browser) imports from files:
// page, input and answers; nothing is requested from adventofcode.com.
func TestImportADayFromFiles(t *testing.T) {
	src := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	src.srv.Solve("test-session", 2, 1)
	dir := t.TempDir()
	page, input := filepath.Join(dir, "PROBLEM.html"), filepath.Join(dir, "input.txt")
	os.WriteFile(page, src.get(t, "/2026/day/2"), 0o644)
	os.WriteFile(input, src.get(t, "/2026/day/2/input"), 0o644)
	other := filepath.Join(dir, "day3.html")
	os.WriteFile(other, src.get(t, "/2026/day/3"), 0o644)

	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	out, e, code := h.run("import", "2", "-page", page, "-input", input, "-p2", "41")
	if code != 0 || !strings.Contains(out, "page (2 parts") || !strings.Contains(out, "1 answer shown on the page") || !strings.Contains(out, "part 2 answer") {
		t.Fatalf("import: %d %s %s", code, out, e)
	}
	if n := len(h.srv.Requests()); n != 0 {
		t.Fatalf("import made %d requests", n)
	}
	got := personal(t, h, 2)
	p1, p2 := got.Answers.Part(1), got.Answers.Part(2)
	if p1 == nil || p1.Provenance != inputs.Accepted || !strings.Contains(p1.Source, "puzzle") || p2 == nil || p2.Value != "41" || p2.Source != "import" {
		t.Fatalf("answers: %+v %+v", p1, p2)
	}
	// Accepted answers from anywhere are stars, and are not submitted again.
	if out, _, _ := h.run("status"); !regexp.MustCompile(`(?m)^2\s.*\*\*\s*$`).MatchString(out) {
		t.Fatalf("status:\n%s", out)
	}
	if _, e, code := h.run("submit", "2", "-p", "1", "123"); code == 0 || !strings.Contains(e, "already solved") {
		t.Fatalf("submit of a solved part: %d %s", code, e)
	}
	if out, _, _ := h.run("samples", "2"); !strings.Contains(out, "suggested") {
		t.Fatalf("samples:\n%s", out)
	}
	if out, _, _ := h.run("story", "2"); !strings.Contains(out, "Invented Puzzle 2") {
		t.Fatalf("story:\n%s", out)
	}

	// Again: nothing new. Conflicts are refused.
	if out, _, code := h.run("import", "2", "-page", page, "-input", input); code != 0 || !strings.Contains(out, "page already imported") {
		t.Fatalf("re-import: %d %s", code, out)
	}
	if _, e, code := h.run("import", "2", "-p2", "42"); code == 0 || !strings.Contains(e, "already recorded") || !strings.Contains(e, "-replace") {
		t.Fatalf("conflicting answer: %d %s", code, e)
	}
	// A wrong record is corrected with -replace, after a confirmation.
	replace := func(yes bool) (string, string, int) {
		var out, errb bytes.Buffer
		asked := ""
		code := Run(context.Background(), Env{Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] },
			Confirm: func(p string) (bool, error) { asked = p; return yes, nil }}, []string{"import", "2", "-p2", "42", "-replace"})
		return out.String() + asked, errb.String(), code
	}
	if out, _, code := replace(false); code != 0 || !strings.Contains(out, "not replaced") {
		t.Fatalf("declined: %d %s", code, out)
	}
	if got := personal(t, h, 2); got.Answers.Part(2).Value != "41" {
		t.Fatalf("declined: %d %s", code, out)
	}
	if out, e, code := replace(true); code != 0 || !strings.Contains(out, `"41", with "42"`) {
		t.Fatalf("replace: %d %s %s", code, out, e)
	}
	got = personal(t, h, 2)
	if p2 := got.Answers.Part(2); p2.Value != "42" || p2.Provenance != inputs.Accepted || p2.Source != `import, replacing "41"` {
		t.Fatalf("replaced: %+v", p2)
	}
	if _, e, code := h.run("import", "2", "-p2", "43", "-replace"); code == 0 || !strings.Contains(e, "terminal") {
		t.Fatalf("replace without a terminal: %d %s", code, e)
	}
	os.WriteFile(input, []byte("another input\n"), 0o644)
	if _, e, code := h.run("import", "2", "-input", input); code == 0 || !strings.Contains(e, "different personal input") {
		t.Fatalf("conflicting input: %d %s", code, e)
	}
	if _, e, code := h.run("import", "2", "-page", other); code == 0 || !strings.Contains(e, "not 2026 day 2") {
		t.Fatalf("page of another day: %d %s", code, e)
	}
	os.WriteFile(other, []byte("<html>hello</html>"), 0o644)
	if _, e, code := h.run("import", "3", "-page", other); code == 0 || !strings.Contains(e, "not an adventofcode.com puzzle page") {
		t.Fatalf("not a page: %d %s", code, e)
	}
	if _, e, code := h.run("import", "4", "-input", input); code == 0 || !strings.Contains(e, "not unlocked") {
		t.Fatalf("locked day: %d %s", code, e)
	}
	if _, e, code := h.run("import", "3", "-p1", "1"); code == 0 || !strings.Contains(e, "no personal input") {
		t.Fatalf("answer without input: %d %s", code, e)
	}
}

// A day solved in the browser: the fetched page shows the answers, and they
// are recorded as accepted.
func TestFetchedPageRecordsAnswersSolvedInTheBrowser(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Hour))
	h.srv.Solve("test-session", 2, 1)
	h.srv.Solve("test-session", 2, 2)
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatal(e)
	}
	got := personal(t, h, 2)
	for p := 1; p <= 2; p++ {
		if a := got.Answers.Part(p); a == nil || a.Provenance != inputs.Accepted {
			t.Fatalf("part %d: %+v", p, a)
		}
	}
}

// Your own samples: confirmed on adding, several per part, both parts on one
// input, and they gate runs like confirmed suggestions.
func TestSamplesAdd(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Hour))
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	os.WriteFile(a, []byte("1\n2\n"), 0o644)
	os.WriteFile(b, []byte("5\n5"), 0o644)
	for _, args := range [][]string{
		{"-day", "2", "-part", "1", "-answer", "3", a},
		{"-day", "2", "-part", "2", "-answer", "6", a},
		{"-day", "2", "-part", "1", "-answer", "10", b},
	} {
		if out, e, code := h.run(append([]string{"samples", "add"}, args...)...); code != 0 || !strings.Contains(out, "added sample") {
			t.Fatalf("add %v: %d %s %s", args, code, out, e)
		}
	}
	out, _, _ := h.run("samples", "2")
	if strings.Count(out, "confirmed") != 3 || strings.Contains(out, "suggested") {
		t.Fatalf("samples:\n%s", out)
	}
	for _, bad := range [][]string{
		{"-day", "2", "-part", "3", "-answer", "1", a},
		{"-day", "2", "-part", "1", a},
		{"-part", "1", "-answer", "1", a},
		{"-day", "9", "-part", "1", "-answer", "1", a},
	} {
		if _, _, code := h.run(append([]string{"samples", "add"}, bad...)...); code == 0 {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestLeaderboardCommand(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Hour))
	h.srv.Solve("test-session", 1, 1)
	h.srv.Solve("test-session", 1, 2)
	h.srv.Solve("test-session", 2, 1)
	if _, e, code := h.run("leaderboard"); code == 0 || !strings.Contains(e, "no leaderboard id") {
		t.Fatalf("no id: %d %s", code, e)
	}
	if _, e, code := h.run("leaderboard", "-cached", "-id", "4242"); code == 0 || !strings.Contains(e, "never fetched") {
		t.Fatalf("cached before fetching: %d %s", code, e)
	}
	out, e, code := h.run("leaderboard", "-id", "4242")
	if code != 0 || !regexp.MustCompile(`(?m)^tester\s+1\s+3\s+\d+\s+\*\+\.{10}$`).MatchString(out) || !strings.Contains(out, "raw JSON: http/2026/leaderboard/") || !strings.Contains(out, "everyone is shown") {
		t.Fatalf("leaderboard: %d\n%s\n%s", code, out, e)
	}
	n := len(h.srv.Requests())
	if out, _, code := h.run("leaderboard", "-id", "4242", "-cached"); code != 0 || !strings.Contains(out, "tester") || len(h.srv.Requests()) != n {
		t.Fatalf("cached: %d %s", code, out)
	}
}
