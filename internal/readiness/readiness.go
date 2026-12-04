// Package readiness is the pre-unlock check: from Lead before a game day's
// unlock, what would get in the way of starting the day the moment it is
// out (a locked cookie, a cold dev VM, no code, a watcher on another day),
// each with its fix. The dashboard's strip, the locked day's ready check
// and `aoc status` all read it from here, so they never disagree.
//
// Only the current event counts: the day whose unlock is near on the
// clock, never a day of another year being browsed, and never a day opened
// later (its unlock is history, not something to get ready for).
package readiness

import (
	"fmt"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// Lead is how long before an unlock the check opens: long enough to fix a
// locked cookie or start a daemon, short enough to mean "now".
const Lead = 10 * time.Minute

// Problem codes, in the order they are shown.
const (
	Cookie = "cookie" // the session cookie is locked, missing or rejected
	VM     = "vm"     // the dev VM is not warm, or cannot run here
	Daemon = "daemon" // no daemon answers (CLI, and the dashboard itself)
	Code   = "code"   // the day has no code, and nothing will create it
	Notify = "notify" // the browser may not notify (the dashboard only)
	Clock  = "clock"  // the clock lead is unmeasured: the fetch waits 3 s
	Watch  = "watch"  // a watcher runs for another day
)

// Actions the dashboard offers for a problem ("": none, or the CLI's Cmd).
const (
	ActUnlock = "unlock" // POST /api/daemon/unlock: asks the SSH agent
	ActWarm   = "warm"   // `aoc vm warm -year Y D` in the daemon: boots the dev VM now
	ActNew    = "new"    // `aoc new -year Y D`, as n does
	ActWatch  = "watch"  // the watcher moves to the day's part 1
)

// Problem is one thing in the way, with its fix.
type Problem struct {
	Code string `json:"code"`
	Text string `json:"text"`
	// Cmd is the fix in a terminal ("" none).
	Cmd string `json:"cmd,omitempty"`
	// Action is what the dashboard's button does (Act*; "" none).
	Action string `json:"action,omitempty"`
	// Info is only worth knowing: nothing to fix, and not a reason to warn.
	Info bool `json:"info,omitempty"`
	// Dir is the day's code directory (Code); WatchDay, WatchYear,
	// WatchPart and WatchSolution are the watcher to move (Watch).
	Dir           string `json:"dir,omitempty"`
	WatchYear     int    `json:"watch_year,omitempty"`
	WatchDay      int    `json:"watch_day,omitempty"`
	WatchPart     int    `json:"watch_part,omitempty"`
	WatchSolution string `json:"watch_solution,omitempty"`
}

// Window is the game day whose check is open at now: from Lead before its
// unlock to Lead before the next day's (the last day's ends a day after its
// unlock). Within it, the strip counts down, then says the day is out until
// it is visited; the problems stop mattering once the story is in. False
// outside the event's game days.
func Window(cal calendar.Calendar, now time.Time) (year, day int, from, to time.Time, ok bool) {
	// Unlocks are at 05:00 UTC, so the UTC year of now is the event's.
	year = now.UTC().Year()
	for d := 1; d <= cal.DaysIn(year); d++ {
		from = calendar.Unlock(year, d).Add(-Lead)
		to = calendar.Unlock(year, d+1).Add(-Lead)
		if !now.Before(from) && now.Before(to) {
			return year, d, from, to, true
		}
	}
	return 0, 0, time.Time{}, time.Time{}, false
}

// Facts is what the check is made of, as the daemon (or the CLI without
// one) knows it.
type Facts struct {
	Year, Day int
	Unlock    time.Time
	Now       time.Time

	// Cookie is the dashboard's cookie state: stored | locked | missing |
	// rejected | off | test | error ("" unknown: not checked).
	Cookie string
	// Runs is the ready check's runs line: native | dev VM: warm | dev VM:
	// boots on first run | dev VM unavailable: why ("" unknown).
	Runs string
	// WarmBy is when the daemon warms the dev VM (its prewarm); before it,
	// a cold VM is expected, not a problem.
	WarmBy time.Time
	// NoDaemon: no daemon answers (the CLI found none).
	NoDaemon bool
	// HasCode: the day has its code. EarlyCode is the daemon's plan for
	// it (daycode states; "waiting" and "pending" will create it). Dir is
	// the day's directory.
	HasCode   bool
	EarlyCode string
	Dir       string
	// ClockUnmeasured: the fetch waits the fallback (no recent measurement
	// of this clock's lead, and no fetch_delay in the profile).
	ClockUnmeasured bool
	// Watching are the watchers that run now.
	Watching []Watcher
}

// Watcher is a running watcher (re-run on save).
type Watcher struct {
	Year, Day, Part int
	Solution        string
}

// Problems lists what is in the way, in the order of the codes. The
// browser's notification permission is the dashboard's to add. Never nil:
// the dashboard spreads it, so nothing in the way is [] on the wire.
func Problems(f Facts) []Problem {
	out := []Problem{}
	switch f.Cookie {
	case "locked":
		out = append(out, Problem{Code: Cookie, Text: "session cookie locked", Cmd: "aoc daemon unlock", Action: ActUnlock})
	case "missing":
		out = append(out, Problem{Code: Cookie, Text: "no session cookie", Cmd: "aoc cookie set"})
	case "rejected":
		out = append(out, Problem{Code: Cookie, Text: "session cookie rejected (expired?)", Cmd: "aoc cookie set"})
	case "error":
		out = append(out, Problem{Code: Cookie, Text: "session cookie unreadable", Cmd: "aoc cookie set"})
	}
	switch r := f.Runs; {
	case r == "", r == "native", strings.HasPrefix(r, "dev VM: warm"):
	case strings.Contains(r, "no VM assets"):
		out = append(out, Problem{Code: VM, Text: "dev VM images missing", Cmd: "aoc vm build"})
	case strings.HasPrefix(r, "dev VM unavailable"):
		why, _, _ := strings.Cut(r, " (") // the ready check's own advice; Cmd has this one's
		out = append(out, Problem{Code: VM, Text: why, Cmd: "aoc setup (run in: native)"})
	case !f.WarmBy.IsZero() && !f.Now.Before(f.WarmBy) && f.Now.Before(f.Unlock.Add(Lead)):
		// Warm by now, yet cold. After unlock the first run boots it
		// anyway, so it stops being worth a warning a while later.
		out = append(out, Problem{Code: VM, Text: "dev VM not warm", Cmd: "aoc vm warm", Action: ActWarm})
	}
	if f.NoDaemon {
		out = append(out, Problem{Code: Daemon, Text: "daemon not running", Cmd: "aoc daemon start"})
	}
	if !f.HasCode && f.EarlyCode != "waiting" && f.EarlyCode != "pending" {
		dir := f.Dir
		if dir == "" {
			dir = fmt.Sprintf("day %d", f.Day)
		}
		out = append(out, Problem{Code: Code, Text: "no code for day " + fmt.Sprint(f.Day), Dir: dir,
			Cmd: fmt.Sprintf("aoc new -year %d %d", f.Year, f.Day), Action: ActNew})
	}
	if f.ClockUnmeasured {
		out = append(out, Problem{Code: Clock, Text: "clock lead not measured: the fetch waits 3 s after unlock", Info: true})
	}
	here := false
	var other *Watcher
	for i, w := range f.Watching {
		if w.Year == f.Year && w.Day == f.Day {
			here = true
		} else if other == nil {
			other = &f.Watching[i]
		}
	}
	if other != nil && !here {
		p := Problem{Code: Watch, Text: fmt.Sprintf("watch is on for day %d", other.Day),
			WatchYear: other.Year, WatchDay: other.Day, WatchPart: other.Part, WatchSolution: other.Solution}
		if other.Year != f.Year {
			p.Text = fmt.Sprintf("watch is on for %d day %d", other.Year, other.Day)
		}
		if f.HasCode {
			p.Action = ActWatch
			p.Cmd = fmt.Sprintf("aoc run -watch -year %d %d", f.Year, f.Day)
		} else {
			p.Text += fmt.Sprintf(" (day %d needs its code first)", f.Day)
		}
		out = append(out, p)
	}
	return out
}

// Upcoming is the check as the daemon serves it (GET /api/upcoming, and
// the dashboard state's upcoming).
type Upcoming struct {
	Year int       `json:"year"`
	Day  int       `json:"day"`
	At   time.Time `json:"at"` // the unlock
	// From and To are the window (Window): a dashboard that lost the
	// daemon keeps the strip up while now is inside it.
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Story: the day's story is in; the problems no longer matter.
	Story bool `json:"story"`
	// Dir is the day's code directory (managed repos).
	Dir string `json:"dir,omitempty"`
	// NotifyUnlock is the profile's opt-in to a desktop notification at
	// Lead before unlock (the dashboard sends it, with the browser's
	// permission).
	NotifyUnlock bool      `json:"notify_unlock"`
	Problems     []Problem `json:"problems"`
}

// Countdown is m:ss up to an hour (the window is ten minutes), else h:mm:ss.
func Countdown(d time.Duration) string {
	s := int(max(0, d.Round(time.Second)/time.Second))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Line is the check in one line, for `aoc status`:
//
//	day 2 unlocks in 9:41 · ready: cookie locked (aoc daemon unlock)
//
// Problems carry their command; info ones follow as notes.
func Line(u Upcoming, now time.Time) string {
	var b strings.Builder
	if now.Before(u.At) {
		fmt.Fprintf(&b, "day %d unlocks in %s", u.Day, Countdown(u.At.Sub(now)))
	} else {
		fmt.Fprintf(&b, "day %d is out", u.Day)
		if u.Story {
			return b.String()
		}
	}
	var bad, notes []string
	for _, p := range u.Problems {
		t := p.Text
		if p.Cmd != "" {
			t += " (" + p.Cmd + ")"
		}
		if p.Info {
			notes = append(notes, t)
		} else {
			bad = append(bad, t)
		}
	}
	if len(bad) == 0 {
		b.WriteString(" · ready")
	} else {
		b.WriteString(" · ready: " + strings.Join(bad, ", "))
	}
	if len(notes) > 0 {
		b.WriteString(" · note: " + strings.Join(notes, ", "))
	}
	return b.String()
}

// Reminder is the one line `aoc run` prints for another day while a day's
// check is open ("" none: no window, or the run is for that day).
func Reminder(cal calendar.Calendar, now time.Time, year, day int) string {
	y, d, _, _, ok := Window(cal, now)
	if !ok || (y == year && d == day) {
		return ""
	}
	at := calendar.Unlock(y, d)
	if now.Before(at) {
		return fmt.Sprintf("note: day %d unlocks in %s", d, Countdown(at.Sub(now)))
	}
	return ""
}
