package readiness

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

var cal = calendar.Calendar{}

// The window: from 10 minutes before a game day's unlock to 10 minutes
// before the next one; never outside the event's own days.
func TestWindow(t *testing.T) {
	u2 := calendar.Unlock(2026, 2)
	for _, tc := range []struct {
		name string
		now  time.Time
		day  int // 0: closed
	}{
		{"an hour before", u2.Add(-time.Hour), 1}, // still day 1's window
		{"just before the lead", u2.Add(-Lead - time.Second), 1},
		{"at the lead", u2.Add(-Lead), 2},
		{"inside", u2.Add(-9*time.Minute - 41*time.Second), 2},
		{"at unlock", u2, 2},
		{"after unlock", u2.Add(3 * time.Hour), 2},
		{"until the next lead", calendar.Unlock(2026, 3).Add(-Lead - time.Second), 2},
		{"before the first day", calendar.Unlock(2026, 1).Add(-Lead - time.Second), 0},
		{"the first day's lead", calendar.Unlock(2026, 1).Add(-Lead), 1},
		{"the last day", calendar.Unlock(2026, 12).Add(time.Hour), 12},
		{"after the event", calendar.Unlock(2026, 13).Add(-Lead), 0},
		{"another month", time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC), 0},
	} {
		y, d, from, to, ok := Window(cal, tc.now)
		if d != tc.day || ok != (tc.day != 0) {
			t.Errorf("%s: day %d ok %v, want %d", tc.name, d, ok, tc.day)
			continue
		}
		if ok && (y != 2026 || !from.Equal(calendar.Unlock(2026, d).Add(-Lead)) || !to.Equal(calendar.Unlock(2026, d+1).Add(-Lead))) {
			t.Errorf("%s: %d %v–%v", tc.name, y, from, to)
		}
	}
	// Other years have their own event: 2025 had 12 days, earlier ones 25.
	if _, d, _, _, ok := Window(cal, calendar.Unlock(2024, 20).Add(-time.Minute)); !ok || d != 20 {
		t.Errorf("2024 day 20: %d %v", d, ok)
	}
}

func codes(ps []Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return strings.Join(out, ",")
}

// ready is a day with nothing in the way.
func ready(now time.Time) Facts {
	at := calendar.Unlock(2026, 2)
	return Facts{Year: 2026, Day: 2, Unlock: at, Now: now, Cookie: "stored", Runs: "dev VM: warm", WarmBy: at.Add(-90 * time.Second),
		HasCode: true, Dir: "d02"}
}

// Each problem shows while it is true and goes as soon as it is fixed.
func TestProblems(t *testing.T) {
	at := calendar.Unlock(2026, 2)
	now := at.Add(-5 * time.Minute)
	if ps := Problems(ready(now)); len(ps) != 0 {
		t.Fatalf("ready: %+v", ps)
	}
	// Nothing in the way is [] on the wire, not null: the dashboard spreads it.
	if b, _ := json.Marshal(Upcoming{Problems: Problems(ready(now))}); !strings.Contains(string(b), `"problems":[]`) {
		t.Fatalf("ready: %s", b)
	}
	for _, tc := range []struct {
		name   string
		change func(*Facts)
		want   string // code, action, cmd
	}{
		{"cookie locked", func(f *Facts) { f.Cookie = "locked" }, "cookie unlock aoc daemon unlock"},
		{"no cookie", func(f *Facts) { f.Cookie = "missing" }, "cookie  aoc cookie set"},
		{"cookie rejected", func(f *Facts) { f.Cookie = "rejected" }, "cookie  aoc cookie set"},
		{"VM images missing", func(f *Facts) { f.Runs = "dev VM unavailable: no VM assets (aoc vm build)" }, "vm  aoc vm build"},
		{"VM unavailable", func(f *Facts) { f.Runs = "dev VM unavailable: needs Linux x86-64 (set run_mode = native)" }, "vm  aoc setup (run in: native)"},
		{"VM cold after its prewarm", func(f *Facts) { f.Runs = "dev VM: boots on first run"; f.Now = at.Add(-time.Minute) }, "vm warm aoc vm warm"},
		{"daemon", func(f *Facts) { f.NoDaemon = true }, "daemon  aoc daemon start"},
		{"no code", func(f *Facts) { f.HasCode = false }, "code new aoc new -year 2026 2"},
		{"no code, early code skipped", func(f *Facts) { f.HasCode, f.EarlyCode = false, "skipped" }, "code new aoc new -year 2026 2"},
		{"no code, early code failed", func(f *Facts) { f.HasCode, f.EarlyCode = false, "failed" }, "code new aoc new -year 2026 2"},
		{"clock", func(f *Facts) { f.ClockUnmeasured = true }, "clock  "},
		{"watch elsewhere", func(f *Facts) { f.Watching = []Watcher{{Year: 2026, Day: 1, Part: 2, Solution: "fast"}} }, "watch watch aoc run -watch -year 2026 2"},
	} {
		f := ready(now)
		tc.change(&f)
		ps := Problems(f)
		if len(ps) != 1 {
			t.Errorf("%s: %+v", tc.name, ps)
			continue
		}
		if got := ps[0].Code + " " + ps[0].Action + " " + ps[0].Cmd; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}

	// Not problems: a cold VM before the daemon's prewarm, native runs, a
	// cookie off by choice or in test mode, early code that will create
	// the day, a watcher on the day itself (another beside it is fine).
	f := ready(now.Add(-4 * time.Minute))
	f.Runs = "dev VM: boots on first run"
	f.Cookie = "off"
	f.HasCode, f.EarlyCode = false, "waiting"
	f.Watching = []Watcher{{Year: 2026, Day: 1, Part: 1}, {Year: 2026, Day: 2, Part: 1}}
	if ps := Problems(f); len(ps) != 0 {
		t.Fatalf("nothing in the way: %+v", ps)
	}
	f.EarlyCode, f.Cookie, f.Runs = "pending", "test", "native"
	if ps := Problems(f); len(ps) != 0 {
		t.Fatalf("nothing in the way: %+v", ps)
	}

	// A watcher on another year's day; and one that cannot move yet: the
	// day has no code, so there is nothing to watch.
	f = ready(now)
	f.Watching = []Watcher{{Year: 2025, Day: 12, Part: 1}}
	f.Runs = "dev VM unavailable: needs Linux x86-64 (set run_mode = native)"
	if ps := Problems(f); ps[0].Text != "dev VM unavailable: needs Linux x86-64" {
		t.Fatalf("unavailable: %+v", ps)
	}
	f.Runs = "native"
	if ps := Problems(f); len(ps) != 1 || ps[0].Text != "watch is on for 2025 day 12" || ps[0].WatchYear != 2025 || ps[0].WatchDay != 12 {
		t.Fatalf("other year: %+v", ps)
	}
	f.HasCode = false
	ps := Problems(f)
	if codes(ps) != "code,watch" || ps[1].Action != "" || !strings.Contains(ps[1].Text, "needs its code first") {
		t.Fatalf("watch without code: %+v", ps)
	}

	// Everything at once, in the table's order; the clock is info only.
	f = Facts{Year: 2026, Day: 2, Unlock: at, Now: now, Cookie: "locked", Runs: "dev VM unavailable: no VM assets", NoDaemon: true,
		ClockUnmeasured: true, Watching: []Watcher{{Year: 2026, Day: 1, Part: 1}}}
	ps = Problems(f)
	if codes(ps) != "cookie,vm,daemon,code,clock,watch" || !ps[4].Info || ps[0].Info {
		t.Fatalf("all: %+v", ps)
	}
	if ps[3].Dir != "day 2" {
		t.Fatalf("code without a managed dir: %+v", ps[3])
	}
}

// aoc status's line, before and after unlock.
func TestLine(t *testing.T) {
	at := calendar.Unlock(2026, 2)
	u := Upcoming{Year: 2026, Day: 2, At: at, Problems: []Problem{
		{Code: Cookie, Text: "session cookie locked", Cmd: "aoc daemon unlock"},
		{Code: Clock, Text: "clock lead not measured: the fetch waits 3 s after unlock", Info: true},
	}}
	now := at.Add(-9*time.Minute - 41*time.Second)
	if got, want := Line(u, now), "day 2 unlocks in 9:41 · ready: session cookie locked (aoc daemon unlock) · note: clock lead not measured: the fetch waits 3 s after unlock"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	u.Problems = nil
	if got := Line(u, now); got != "day 2 unlocks in 9:41 · ready" {
		t.Errorf("ready: %q", got)
	}
	if got := Line(u, at.Add(time.Second)); got != "day 2 is out · ready" {
		t.Errorf("out: %q", got)
	}
	u.Story = true
	if got := Line(u, at.Add(time.Minute)); got != "day 2 is out" {
		t.Errorf("story in: %q", got)
	}
	if Countdown(65*time.Minute) != "1:05:00" || Countdown(-time.Second) != "0:00" || Countdown(599*time.Second) != "9:59" {
		t.Error("countdown")
	}
}

// aoc run's reminder: another day (or year) inside a window, before unlock.
func TestReminder(t *testing.T) {
	at := calendar.Unlock(2026, 2)
	now := at.Add(-7*time.Minute - 30*time.Second)
	if got := Reminder(cal, now, 2026, 1); got != "note: day 2 unlocks in 7:30" {
		t.Errorf("other day: %q", got)
	}
	if got := Reminder(cal, now, 2025, 2); got == "" {
		t.Error("another year's day 2 is another day")
	}
	for name, got := range map[string]string{
		"the day itself":  Reminder(cal, now, 2026, 2),
		"after unlock":    Reminder(cal, at.Add(time.Second), 2026, 1),
		"before the lead": Reminder(cal, at.Add(-Lead-time.Second), 2026, 1),
	} {
		if got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}
