package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

// Invented team for the fake server's leaderboard (id 4242): tester (id 1)
// plays, nobody has an id for "bob", and "cy" is not on the leaderboard.
const rigTeam = `schema = 1
name = "Invented Team"
leaderboard = "4242"

[[members]]
handle = "tester"
aoc_id = 1

[[members]]
handle = "bob"

[[members]]
handle = "cy"
aoc_id = 3
`

func memberBy(v teamResponse, handle string) team.MemberView {
	for _, m := range v.Members {
		if m.Handle == handle {
			return m
		}
	}
	return team.MemberView{}
}

// Milestone 6 acceptance: the Team view shows partial data correctly with and
// without access to the stats repo, and the Mine view is unaffected.
func TestTeamViewWithAndWithoutRepoAccess(t *testing.T) {
	teamtest.Isolate(t)
	r := newRig(t, calendar.Unlock(2026, 3).Add(time.Hour))

	// No team configured.
	var v teamResponse
	r.api("GET", "/api/team", nil, &v)
	if v.Configured || v.HasData {
		t.Fatalf("unconfigured: %+v", v)
	}

	// Configured, never synced, no access: says so; Mine still works.
	r.s.App.Config.Profile.Team.Repo = filepath.Join(t.TempDir(), "no-such-repo.git")
	r.api("POST", "/api/team/sync", nil, &v)
	if !v.Configured || v.HasData || v.Sync.State != team.StateNoAccess || len(v.Members) != 0 {
		t.Fatalf("no access: %+v", v)
	}
	var st stateView
	r.api("GET", "/api/state", nil, &st)
	if len(st.Days) != 12 {
		t.Fatalf("Mine view affected: %+v", st)
	}

	// With access. A maintainer's poller snapshots the (fake) leaderboard
	// through the gateway and pushes it; this user then syncs.
	bare := teamtest.NewRepo(t, map[string]string{"team.toml": rigTeam})
	r.s.App.Config.Profile.Team.Repo = bare
	r.fake.Solve("test-session", 1, 1)
	r.fake.Solve("test-session", 1, 2)
	r.fake.Solve("test-session", 2, 1)
	var cmd commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "team poll"}, &cmd)
	if cmd.Code != 0 || !strings.Contains(cmd.Stdout, "committed and pushed") {
		t.Fatalf("poll: %+v", cmd)
	}
	if sig := teamtest.Git(t, bare, "log", "-1", "--format=%G?", "main"); sig != "N" {
		t.Fatalf("poller commit signature status %q, want unsigned", sig)
	}
	r.api("POST", "/api/team/sync", nil, &v)
	if v.Sync.State != team.StateOK || !v.HasData || v.Stale || v.Name != "Invented Team" || v.Board == nil || v.Unlocked != 3 || v.Days != 12 {
		t.Fatalf("synced: %+v", v)
	}
	if m := memberBy(v, "tester"); m.Board != "on" || m.Stars != 3 || m.DayStars[0] != 2 || m.DayStars[1] != 1 || m.DayStars[2] != 0 {
		t.Fatalf("tester: %+v", m)
	}
	if memberBy(v, "bob").Board != "no_id" || memberBy(v, "cy").Board != "absent" || v.Bench != nil {
		t.Fatalf("partial members: %+v", v)
	}

	// Access lost: the last data stays, marked stale, with the reason.
	os.Rename(bare, bare+".moved")
	r.api("POST", "/api/team/sync", nil, &v)
	if v.Sync.State != team.StateNoAccess || !v.HasData || !v.Stale || memberBy(v, "tester").Stars != 3 {
		t.Fatalf("access lost: %+v", v)
	}
	r.api("GET", "/api/state", nil, &st)
	if len(st.Days) != 12 {
		t.Fatalf("Mine view affected: %+v", st)
	}

	// The command bar cannot manage the daemon (or install its service).
	if w := r.do("POST", "/api/command", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]string{"line": "daemon enable"}); w.Code != 400 || !strings.Contains(w.Body.String(), "daemon") {
		t.Fatalf("daemon enable from the dashboard: %d %s", w.Code, w.Body.String())
	}
}

func TestAddSampleFromTheDashboard(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Hour))
	var out map[string]string
	r.api("POST", "/api/day/2/samples", map[string]any{"part": 1, "input": "1\r\n2", "answer": "3"}, &out)
	if out["short"] == "" {
		t.Fatalf("%v", out)
	}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	found := false
	for _, s := range dv.Samples {
		found = found || (s.Provenance == "confirmed" && s.Expected == "3" && s.Part == 1)
	}
	if !found {
		t.Fatalf("samples: %+v", dv.Samples)
	}
	for _, bad := range []map[string]any{
		{"part": 3, "input": "1", "answer": "1"},
		{"part": 1, "input": "  ", "answer": "1"},
		{"part": 1, "input": "1", "answer": "a\nb"},
	} {
		if w := r.do("POST", "/api/day/2/samples", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, bad); w.Code != 400 {
			t.Errorf("%v: %d", bad, w.Code)
		}
	}
	if w := r.do("POST", "/api/day/5/samples", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]any{"part": 1, "input": "1", "answer": "1"}); w.Code != 400 {
		t.Errorf("locked day: %d", w.Code)
	}
}

func TestBenchAPI(t *testing.T) {
	teamtest.Isolate(t)
	r := newRig(t, calendar.Unlock(2026, 3).Add(time.Hour))
	var v benchView
	r.api("GET", "/api/bench", nil, &v)
	if v.Configured || v.Machine == "" || v.Queued == nil || v.Done == nil {
		t.Fatalf("unconfigured: %+v", v)
	}
	post := func(path string, body any) int {
		return r.do("POST", path, "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, body).Code
	}
	if code := post("/api/bench/jobs", map[string]any{}); code != 400 {
		t.Fatalf("job without a team: %d", code)
	}
	r.s.App.Config.Profile.Team.Repo = teamtest.NewRepo(t, map[string]string{"team.toml": rigTeam})
	r.api("GET", "/api/bench", nil, &v)
	if !v.Configured || v.VM == "" {
		t.Fatalf("configured, no VM assets: %+v", v)
	}
	if code := post("/api/bench/jobs", map[string]any{"days": []int{1}}); code != 400 {
		t.Fatalf("job without VM assets: %d", code)
	}
	// A queued job (e.g. from the timer) can be cancelled from the dashboard.
	j, _ := r.s.App.BenchQueue().Add(bench.Job{Created: r.clk.Now(), Trigger: bench.TriggerTimer, Year: 2026})
	if code := post("/api/bench/jobs/"+j.ID+"/cancel", nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	if code := post("/api/bench/jobs/"+j.ID+"/cancel", nil); code != 409 {
		t.Fatalf("cancel twice: %d", code)
	}
	r.api("GET", "/api/bench", nil, &v)
	if len(v.Queued) != 0 || len(v.Done) != 1 || v.Done[0].Error != "cancelled" {
		t.Fatalf("after cancel: %+v", v)
	}
	if code := post("/api/bench/jobs/..%2F..%2Fx/cancel", nil); code != 409 && code != 404 {
		t.Fatalf("path in id: %d", code)
	}
}
