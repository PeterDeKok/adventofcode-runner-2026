package server

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// The commit dialog's API: the plan for the dialog's choices (type,
// unticked files, summary), then the commit through the command API with
// the fingerprint the dialog showed. Always a temporary repo.
func TestCommitPlanAPI(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Hour))
	repo := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir}\"\n"), 0o644)
	git("add", "aoc.toml")
	git("commit", "-q", "-m", "start")
	os.MkdirAll(filepath.Join(repo, "d02"), 0o755)
	os.WriteFile(filepath.Join(repo, "d02", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "d02", "draw.go"), []byte("package main\n"), 0o644)
	r.s.App.Config.Profile.Repo = repo

	var resp commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 2"}, &resp)

	var v commitView
	r.api("GET", "/api/day/2/commit?part=1", nil, &v)
	if v.Type != "solution" || len(v.Commits) != 1 || v.Commits[0].Subject() != "solution(d02:p1): Invented Puzzle 2" || len(v.Types) != 8 || v.Types[6].Name != "measure" || v.Types[7].Name != "repo" || v.Repo != repo {
		t.Fatalf("plan: %+v", v)
	}
	if len(v.Choices) != 2 || v.Fingerprint == "" || !strings.Contains(codes(v), "not_accepted") {
		t.Fatalf("choices/fingerprint/warnings: %+v", v)
	}
	q := url.Values{"part": {"1"}, "exclude": {"d02/draw.go"}, "note": {"BFS first"}}
	r.api("GET", "/api/day/2/commit?"+q.Encode(), nil, &v)
	if len(v.Commits[0].Files) != 1 || v.Commits[0].Body != "BFS first" || !v.Choices[0].Excluded || v.Others[0].Why != "excluded" {
		t.Fatalf("excluded: %+v", v)
	}
	if w := r.do("GET", "/api/day/2/commit?type=wip", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil); w.Code != 400 {
		t.Fatalf("unknown type: %d", w.Code)
	}

	line := "commit 2 -p 1 -exclude d02/draw.go -m 'BFS first' -ack " + codes(v) + " -plan " + v.Fingerprint + " -yes"
	r.api("POST", "/api/command", map[string]string{"line": line}, &resp)
	if resp.Code != 0 || !strings.Contains(resp.Stdout, "committed ") {
		t.Fatalf("commit: %+v", resp)
	}
	if got := git("log", "-1", "--format=%s%n%b"); !strings.HasPrefix(got, "solution(d02:p1): Invented Puzzle 2\nBFS first\n") {
		t.Fatalf("message:\n%s", got)
	}
	if s := git("status", "--porcelain"); s != "?? d02/draw.go\n" {
		t.Fatalf("left: %q", s)
	}
	// Part 1 committed, draw.go left: no rule says what it is, so no type
	// is picked and nothing is planned; the dialog asks for one.
	v = commitView{}
	r.api("GET", "/api/day/2/commit?part=1", nil, &v)
	if v.Type != "" || v.Suggested != "" || len(v.Commits) != 0 || len(v.Needs) != 1 || len(v.Choices) != 1 {
		t.Fatalf("no type: %+v", v)
	}

	// The status from git: the day card and the year overview see part 1's
	// commit, and draw.go as a change since; nothing is waiting for the
	// catch-up (part 1 was never accepted).
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	hash := strings.TrimSpace(git("rev-parse", "--short", "HEAD"))
	if dv.Commit == nil || dv.Commit.Parts[0] != hash || dv.Commit.Parts[1] != "" || !dv.Commit.Changed {
		t.Fatalf("day status: %+v", dv.Commit)
	}
	var yv yearOverview
	r.api("GET", "/api/year", nil, &yv)
	if len(yv.Commits) < 2 || yv.Commits[1].Parts[0] != hash || yv.Uncommitted != 0 || yv.Unborn {
		t.Fatalf("year status: %+v", yv.Commits)
	}
	v = commitView{}
	r.api("GET", "/api/commit/all", nil, &v)
	if !v.All || len(v.Commits) != 0 || len(v.Needs) != 1 || !strings.Contains(v.Needs[0], "every accepted part") {
		t.Fatalf("catch-up: %+v", v)
	}
}

func codes(v commitView) string {
	var s []string
	for _, w := range v.Warnings {
		s = append(s, w.Code)
	}
	return strings.Join(s, ",")
}
