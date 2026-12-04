package cli

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/readiness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
)

// The pre-unlock check in the terminal (internal/readiness): one line in
// `aoc status` while a day's window is open, and a reminder when `aoc run`
// works on another day meanwhile.

// upcomingCheck is the open check: the daemon's (it knows the cookie, the
// dev VM and the watchers), else what this process can tell, which starts
// with the daemon not running. Nil: no window open.
func upcomingCheck(c *Ctx, a *app.App) (*readiness.Upcoming, time.Time) {
	var resp struct {
		Upcoming *readiness.Upcoming `json:"upcoming"`
		Now      time.Time           `json:"now"`
	}
	ok, err := DaemonCall(c.Getenv, "GET", "/api/upcoming", nil, &resp, 2*time.Second)
	if ok && err == nil {
		return resp.Upcoming, resp.Now
	}
	// No daemon, or one from before the check (it answers, but not this):
	// what this process knows, and the daemon's absence if it is absent.
	now := a.Clock.Now()
	year, day, from, to, open := readiness.Window(a.Calendar, now)
	if !open {
		return nil, now
	}
	at := calendar.Unlock(year, day)
	p := a.Config.Profile
	u := &readiness.Upcoming{Year: year, Day: day, At: at, From: from, To: to, NotifyUnlock: p.NotifyUnlock, Problems: []readiness.Problem{}}
	if p.Level == "" || p.Level == config.LevelManaged {
		u.Dir = p.DayDir(day)
	}
	if _, cached, _ := a.Cache().Cached("puzzle", year, day); cached {
		u.Story = true
		return u, now
	}
	f := readiness.Facts{Year: year, Day: day, Unlock: at, Now: now, NoDaemon: !ok, Dir: u.Dir}
	// Has never asks the SSH agent; a locked cookie is the daemon's to know.
	switch has, err := secrets.Has(a.Secrets, secrets.SessionCookie); {
	case a.BaseURL != "", a.Config.SecretStore() == secrets.KindNone:
	case err != nil:
		f.Cookie = "error"
	case !has:
		f.Cookie = "missing"
	}
	if _, rejected, _ := a.Cache().AuthRejection(); rejected {
		f.Cookie = "rejected"
	}
	_, f.HasCode = a.DayCode(year, day)
	if d, err := a.Config.FetchDelay(); err == nil && d == 0 {
		f.ClockUnmeasured = !a.Cache().ClockMeasured(now)
	}
	u.Problems = readiness.Problems(f)
	return u, now
}

// printUpcoming is `aoc status`'s line for the open check (nothing outside
// a window, or once the day's story is in).
func printUpcoming(c *Ctx, a *app.App) {
	u, now := upcomingCheck(c, a)
	if u == nil || u.Story {
		return
	}
	c.Printf("%s\n\n", readiness.Line(*u, now))
}

// runReminder prints, before `aoc run` (and -watch) works on another day,
// that a day unlocks within the check's lead. Only in the terminal's own
// process: in the daemon, the dashboard's strip says it already.
func runReminder(c *Ctx, cmd *Command, rest []string) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	year := fs.Int("year", 0, "")
	run := *c // the flags bind to a copy: this parse is only a peek
	cmd.Flags(fs, &run)
	if fs.Parse(interleave(fs, rest)) != nil {
		return
	}
	day := 0
	if f := fs.Lookup("day"); f != nil {
		fmt.Sscan(f.Value.String(), &day)
	}
	if day == 0 && fs.NArg() > 0 {
		day, _ = parseDay(fs.Arg(0))
	}
	a, err := c.App()
	if err != nil || day == 0 {
		return
	}
	y := *year
	if y == 0 {
		y = a.Config.DefaultYear(a.Clock.Now())
	}
	if line := readiness.Reminder(a.Calendar, a.Clock.Now(), y, day); line != "" {
		fmt.Fprintln(c.Stderr, line)
	}
}
