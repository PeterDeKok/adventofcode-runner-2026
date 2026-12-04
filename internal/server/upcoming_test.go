package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/readiness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// upcomingRig is a rig with a managed repo that has day 1's code only.
func upcomingRig(t *testing.T, start time.Time) (*rig, string) {
	r := newRig(t, start)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nrun = \"cat d{dd}/answer\"\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "d01"), 0o755)
	p := &r.s.App.Config.Profile
	p.Level, p.Lang, p.Repo = "managed", "go", repo
	r.s.watches.opts = watch.Options{Debounce: 30 * time.Millisecond, Poll: 20 * time.Millisecond}
	return r, repo
}

func (r *rig) upcoming(year int) *readiness.Upcoming {
	r.t.Helper()
	var st stateView
	path := "/api/state"
	if year != 0 {
		path += "?year=" + itoa(year)
	}
	r.api("GET", path, nil, &st)
	var alone struct {
		Upcoming *readiness.Upcoming `json:"upcoming"`
	}
	r.api("GET", "/api/upcoming", nil, &alone)
	a, _ := json.Marshal(st.Upcoming)
	b, _ := json.Marshal(alone.Upcoming)
	if string(a) != string(b) {
		r.t.Fatalf("state and /api/upcoming differ:\n%s\n%s", a, b)
	}
	// The dashboard spreads problems: always an array, never null (a
	// round trip keeps the difference: [] decodes to a non-nil slice).
	if st.Upcoming != nil && !strings.Contains(string(a), `"problems":[`) {
		r.t.Fatalf("problems is not an array: %s", a)
	}
	return st.Upcoming
}

func problemCodes(u *readiness.Upcoming) string {
	var out []string
	for _, p := range u.Problems {
		out = append(out, p.Code)
	}
	return strings.Join(out, ",")
}

// The check opens 10 minutes before a game day's unlock, whatever year the
// dashboard shows; each problem goes as soon as it is fixed, and all of
// them once the story is in.
func TestUpcomingCheck(t *testing.T) {
	at := calendar.Unlock(2026, 2)
	r, repo := upcomingRig(t, at.Add(-readiness.Lead-time.Second))
	if u := r.upcoming(0); u == nil || u.Day != 1 { // a second before the lead: still day 1's
		t.Fatalf("before the lead: %+v", u)
	}
	r.clk.Advance(time.Second + 19*time.Second) // T-9:41
	u := r.upcoming(0)
	if u == nil || u.Year != 2026 || u.Day != 2 || !u.At.Equal(at) || !u.From.Equal(at.Add(-readiness.Lead)) ||
		!u.To.Equal(calendar.Unlock(2026, 3).Add(-readiness.Lead)) || u.Story || u.Dir != "d02" || u.NotifyUnlock {
		t.Fatalf("open: %+v", u)
	}
	// No code for day 2, and nothing will create it (early code is off).
	if problemCodes(u) != "code" || u.Problems[0].Action != readiness.ActNew || u.Problems[0].Dir != "d02" || u.Problems[0].Cmd != "aoc new -year 2026 2" {
		t.Fatalf("code: %+v", u.Problems)
	}
	// Another year in the dashboard: the same check, for this event.
	if o := r.upcoming(2025); o == nil || o.Year != 2026 || o.Day != 2 {
		t.Fatalf("browsing 2025: %+v", o)
	}
	os.MkdirAll(filepath.Join(repo, "d02"), 0o755)
	if u := r.upcoming(0); problemCodes(u) != "" {
		t.Fatalf("code made: %+v", u.Problems)
	}

	// A watcher on day 1: [watch day 2 instead] moves it (the dashboard
	// turns day 1's off and day 2's part 1 on, with the same solution).
	r.api("POST", "/api/watch", map[string]any{"day": 1, "part": 2, "on": true}, nil)
	u = r.upcoming(0)
	if problemCodes(u) != "watch" {
		t.Fatalf("watch: %+v", u.Problems)
	}
	if p := u.Problems[0]; p.Action != readiness.ActWatch || p.WatchDay != 1 || p.WatchYear != 2026 || p.WatchPart != 2 || p.Text != "watch is on for day 1" {
		t.Fatalf("watch: %+v", p)
	}
	r.api("POST", "/api/watch", map[string]any{"day": 1, "on": false}, nil)
	r.api("POST", "/api/watch", map[string]any{"day": 2, "part": 1, "on": true}, nil)
	if u := r.upcoming(0); problemCodes(u) != "" {
		t.Fatalf("watch moved: %+v", u.Problems)
	}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.Watch == nil || dv.Watch.Part != 1 {
		t.Fatalf("day 2's watcher: %+v", dv.Watch)
	}
	r.api("POST", "/api/watch", map[string]any{"day": 2, "on": false}, nil)

	// The clock lead: only with auto-fetch and no fetch_delay in the
	// profile; info, gone once measured.
	r.s.AutoFetch = true
	r.s.App.Config.Profile.Gateway.FetchDelay = ""
	u = r.upcoming(0)
	if problemCodes(u) != "clock" || !u.Problems[0].Info {
		t.Fatalf("clock: %+v", u.Problems)
	}
	b, _ := json.Marshal(gateway.ClockSkew{Schema: gateway.ClockSchema, AheadNS: int64(300 * time.Millisecond), At: r.clk.Now()})
	os.WriteFile(filepath.Join(r.s.App.DataDir(), "clock.json"), b, 0o600)
	if u := r.upcoming(0); problemCodes(u) != "" {
		t.Fatalf("clock measured: %+v", u.Problems)
	}
	r.s.AutoFetch = false

	// The opt-in to the browser's notification travels with the check.
	r.s.App.Config.Profile.NotifyUnlock = true
	if u := r.upcoming(0); !u.NotifyUnlock {
		t.Fatal("notify_unlock not passed on")
	}

	// After unlock until the story is in: still open; then the problems
	// stop mattering (the dashboard keeps "day 2 is out" until visited).
	os.RemoveAll(filepath.Join(repo, "d02"))
	r.clk.Advance(10 * time.Minute)
	if u := r.upcoming(0); u.Story || problemCodes(u) != "code" {
		t.Fatalf("out, no story: %+v", u)
	}
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 2"}, &res)
	if res.Code != 0 {
		t.Fatalf("fetch: %+v", res)
	}
	if u := r.upcoming(0); !u.Story || len(u.Problems) != 0 {
		t.Fatalf("story in: %+v", u)
	}
	// Until 10 minutes before the next unlock, which opens day 3's.
	r.clk.Advance(calendar.Unlock(2026, 3).Add(-readiness.Lead).Sub(r.clk.Now()) - time.Second)
	if u := r.upcoming(0); u.Day != 2 {
		t.Fatalf("end of day 2's window: %+v", u)
	}
	r.clk.Advance(time.Second)
	if u := r.upcoming(0); u.Day != 3 || u.Story {
		t.Fatalf("day 3's window: %+v", u)
	}
}

// Outside the event's game days there is nothing to get ready for.
func TestUpcomingClosed(t *testing.T) {
	r := newRig(t, time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	if u := r.upcoming(0); u != nil {
		t.Fatalf("November: %+v", u)
	}
	r = newRig(t, calendar.Unlock(2026, 12).Add(25*time.Hour))
	if u := r.upcoming(2025); u != nil {
		t.Fatalf("after the event: %+v", u)
	}
}

// aoc vm warm: only where runs use the dev VM.
func TestVMWarmCommand(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(-time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "vm warm -year 2026 2"}, &res)
	if res.Code == 0 || !strings.Contains(res.Stderr, "runs are native here") {
		t.Fatalf("native: %+v", res)
	}
}
