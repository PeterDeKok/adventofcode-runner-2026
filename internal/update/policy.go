package update

import (
	"fmt"
	"strings"
	"time"
)

// Mode says what the updater may do on its own.
type Mode string

const (
	ModeAuto   Mode = "auto"   // check daily and install (major versions only after confirmation)
	ModeNotify Mode = "notify" // check daily and tell, never install on its own
	ModeOff    Mode = "off"    // never check on its own
)

// Window is a recurring quiet period during which nothing is installed.
// From and To are "HH:MM" in TZ (an IANA zone, default local time); To before
// From crosses midnight. Months and Weekdays narrow it (empty: every).
type Window struct {
	From     string   `toml:"from" doc:"start, HH:MM"`
	To       string   `toml:"to" doc:"end, HH:MM (earlier than from: crosses midnight)"`
	TZ       string   `toml:"tz,omitempty" doc:"IANA time zone, e.g. Europe/Amsterdam (default: local time)"`
	Months   []int    `toml:"months,omitempty" doc:"only in these months, 1-12 (default: every month)"`
	Weekdays []string `toml:"weekdays,omitempty" doc:"only on these days: mon tue wed thu fri sat sun (default: every day)"`
	Note     string   `toml:"note,omitempty" doc:"free text, shown when the window blocks an update"`
}

// UnlockWindow keeps December's puzzle unlock (05:00 UTC) free of updates:
// from 30 minutes before to 2 hours after.
var UnlockWindow = Window{From: "04:30", To: "07:00", TZ: "UTC", Months: []int{12}, Note: "puzzle unlock"}

var weekdays = map[string]time.Weekday{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

func clockMinutes(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("time %q: want HH:MM", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Check validates the window.
func (w Window) Check() error {
	if _, err := clockMinutes(w.From); err != nil {
		return err
	}
	if _, err := clockMinutes(w.To); err != nil {
		return err
	}
	if w.TZ != "" {
		if _, err := time.LoadLocation(w.TZ); err != nil {
			return fmt.Errorf("tz %q: %w", w.TZ, err)
		}
	}
	for _, m := range w.Months {
		if m < 1 || m > 12 {
			return fmt.Errorf("month %d: want 1-12", m)
		}
	}
	for _, d := range w.Weekdays {
		if _, ok := weekdays[strings.ToLower(d)]; !ok {
			return fmt.Errorf("weekday %q: want mon..sun", d)
		}
	}
	return nil
}

// Contains reports whether t falls in the window.
func (w Window) Contains(t time.Time) bool {
	if w.Check() != nil {
		return true // an invalid window blocks rather than lets through
	}
	loc := time.Local
	if w.TZ != "" {
		loc, _ = time.LoadLocation(w.TZ)
	}
	t = t.In(loc)
	from, _ := clockMinutes(w.From)
	to, _ := clockMinutes(w.To)
	now := t.Hour()*60 + t.Minute()
	// For a window that crosses midnight, the morning part belongs to the
	// previous day's window: check months and weekdays on that day.
	day := t
	in := false
	switch {
	case from <= to:
		in = now >= from && now < to
	case now >= from:
		in = true
	case now < to:
		in, day = true, t.AddDate(0, 0, -1)
	}
	if !in {
		return false
	}
	if len(w.Months) > 0 && !containsInt(w.Months, int(day.Month())) {
		return false
	}
	if len(w.Weekdays) > 0 {
		ok := false
		for _, d := range w.Weekdays {
			if weekdays[strings.ToLower(d)] == day.Weekday() {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (w Window) String() string {
	s := w.From + "-" + w.To
	if w.TZ != "" {
		s += " " + w.TZ
	}
	if w.Note != "" {
		s += " (" + w.Note + ")"
	}
	return s
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// Policy is the profile's [update] section, resolved.
type Policy struct {
	Mode    Mode
	Windows []Window // quiet windows, the unlock window included unless disabled
}

// Quiet returns the window that blocks installing at t, if any.
func (p Policy) Quiet(t time.Time) (Window, bool) {
	for _, w := range p.Windows {
		if w.Contains(t) {
			return w, true
		}
	}
	return Window{}, false
}
