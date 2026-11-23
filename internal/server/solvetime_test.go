package server

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

type startResponse struct {
	Recorded bool              `json:"recorded"`
	Start    *solvetime.Record `json:"start"`
}

// The dashboard reporting an interaction with an unlocked day starts it
// (once); the day view and the year overview carry the stars' official and
// own times.
func TestSolveTimesAPI(t *testing.T) {
	u2 := calendar.Unlock(2026, 2)
	r := newRig(t, u2.Add(time.Minute))

	// A locked day is not started by anything done on it.
	var sr startResponse
	r.api("POST", "/api/day/3/start", nil, &sr)
	if sr.Recorded || sr.Start != nil {
		t.Fatalf("locked day: %+v", sr)
	}
	r.api("POST", "/api/day/2/start", nil, &sr)
	if !sr.Recorded || sr.Start == nil || sr.Start.Trigger != solvetime.Dashboard || !sr.Start.At.Equal(u2.Add(time.Minute)) {
		t.Fatalf("first interaction: %+v", sr)
	}
	r.clk.Advance(time.Hour)
	r.api("POST", "/api/day/2/start", nil, &sr)
	if sr.Recorded || sr.Start == nil || !sr.Start.At.Equal(u2.Add(time.Minute)) {
		t.Fatalf("second interaction: %+v", sr)
	}
	if w := r.do("POST", "/api/day/99/start", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil); w.Code != 404 {
		t.Fatalf("day 99: %d", w.Code)
	}

	subs := r.s.App.Submissions
	subs.Append(submissions.Record{Year: 2026, Day: 2, Part: 1, Answer: "1", Outcome: submissions.Accepted, At: u2.Add(12*time.Minute + 34*time.Second)})
	// Day 1 was solved before starts were recorded: official time only.
	subs.Append(submissions.Record{Year: 2026, Day: 1, Part: 1, Answer: "1", Outcome: submissions.Accepted, At: calendar.Unlock(2026, 1).Add(30 * time.Hour)})

	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	p1, p2 := dv.Parts[0].Star, dv.Parts[1].Star
	if p1 == nil || p1.OfficialS != 754 || p1.YoursS == nil || *p1.YoursS != 694 || p2 != nil || dv.Start == nil {
		t.Fatalf("day 2 stars: %+v %+v start %+v", p1, p2, dv.Start)
	}
	r.api("GET", "/api/day/1", nil, &dv)
	if s := dv.Parts[0].Star; s == nil || s.YoursS != nil || s.OfficialS != 30*3600 || dv.Start != nil {
		t.Fatalf("day 1: %+v %+v", s, dv.Start)
	}

	var yv yearOverview
	r.api("GET", "/api/year", nil, &yv)
	if len(yv.Solves) != 2 || yv.Solves[0].Day != 1 || yv.Solves[1].Day != 2 || yv.Solves[1].YoursS == nil || yv.Solves[1].Rank != 0 || yv.RankWhy != "no team configured" {
		t.Fatalf("year: %+v %q", yv.Solves, yv.RankWhy)
	}
}

// The rank comes from the team's synced leaderboard snapshot alone; you are
// the member whose repo is your year's repo's origin.
func TestSolveRankFromTheTeamSnapshot(t *testing.T) {
	teamtest.Isolate(t)
	u2 := calendar.Unlock(2026, 2)
	r := newRig(t, u2.Add(time.Hour))
	repo := filepath.Join(t.TempDir(), "adventofcode-2026")
	os.MkdirAll(repo, 0o755)
	teamtest.Git(t, repo, "init", "-q")
	teamtest.Git(t, repo, "remote", "add", "origin", "git@example.invalid:me/adventofcode-2026.git")
	r.s.App.Config.Profile.Repo = repo
	r.s.App.Submissions.Append(submissions.Record{Year: 2026, Day: 2, Part: 1, Answer: "1", Outcome: submissions.Accepted, At: u2.Add(20 * time.Minute)})

	ts := u2.Add(20 * time.Minute).Unix()
	snap := fmt.Sprintf(`{"schema": 1, "year": 2026, "leaderboard": "4242", "fetched_at": "2026-12-02T06:00:00Z", "members": [
  {"aoc_id": 1, "name": "me", "stars": 1, "local_score": 1, "days": {"2": {"1": %d}}},
  {"aoc_id": 2, "name": "quick", "stars": 1, "local_score": 2, "days": {"2": {"1": %d}}}]}`, ts, ts-60)
	bare := teamtest.NewRepo(t, map[string]string{
		"team.toml": "schema = 1\nname = \"Invented\"\nleaderboard = \"4242\"\n\n[[members]]\nhandle = \"me\"\naoc_id = 1\nrepo = \"https://example.invalid/me/adventofcode-2026\"\n",
	})
	r.s.App.Config.Profile.Team.Repo = bare
	var yv yearOverview
	r.api("GET", "/api/year", nil, &yv)
	if yv.RankWhy != "the team's stats repo is not synced yet" {
		t.Fatalf("not synced: %q", yv.RankWhy)
	}
	var tv teamResponse
	r.api("POST", "/api/team/sync", nil, &tv)
	r.api("GET", "/api/year", nil, &yv)
	if yv.RankWhy != "no leaderboard snapshot for 2026" {
		t.Fatalf("no snapshot: %q", yv.RankWhy)
	}
	teamtest.Commit(t, bare, "poll", map[string]string{"leaderboard/2026.json": snap})
	r.api("POST", "/api/team/sync", nil, &tv)
	r.api("GET", "/api/year", nil, &yv)
	if len(yv.Solves) != 1 || yv.Solves[0].Rank != 2 || yv.RankWhy != "" {
		t.Fatalf("ranked: %+v %q", yv.Solves, yv.RankWhy)
	}
}

// Adding a sample from the dashboard starts the day, once it is unlocked.
func TestDashboardSampleStartsTheDay(t *testing.T) {
	u2 := calendar.Unlock(2026, 2)
	r := newRig(t, u2.Add(5*time.Minute))
	var out map[string]string
	r.api("POST", "/api/day/2/samples", map[string]any{"part": 1, "input": "1\n2", "answer": "3"}, &out)
	got, ok, err := solvetime.Read(r.s.App.DataDir(), 2026, 2)
	if err != nil || !ok || got.Trigger != solvetime.Sample || !got.At.Equal(u2.Add(5*time.Minute)) {
		t.Fatalf("sample: %+v %v %v", got, ok, err)
	}
	// Refused (locked): no start.
	r.do("POST", "/api/day/3/samples", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]any{"part": 1, "input": "1", "answer": "1"})
	if _, ok, _ := solvetime.Read(r.s.App.DataDir(), 2026, 3); ok {
		t.Fatal("a refused sample for a locked day started it")
	}
}
