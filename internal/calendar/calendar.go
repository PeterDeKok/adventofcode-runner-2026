// Package calendar knows which puzzle days exist and when they unlock.
// Puzzles unlock at midnight US Eastern; the number of days comes from per-year
// configuration (AoC moved to 12 puzzles in 2025), so nothing assumes 25.
package calendar

import (
	"fmt"
	"time"
	_ "time/tzdata" // release times must not depend on the host's zoneinfo
)

var eastern = mustLoad("America/New_York")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Calendar answers questions about puzzle days. The zero value uses the
// built-in defaults.
type Calendar struct {
	// Days overrides the number of puzzle days per year.
	Days map[int]int
}

// DaysIn returns the number of puzzle days in year, or 0 for years without
// Advent of Code.
func (c Calendar) DaysIn(year int) int {
	if n, ok := c.Days[year]; ok {
		return n
	}
	switch {
	case year < 2015:
		return 0
	case year < 2025:
		return 25
	default:
		return 12
	}
}

// Check reports whether year/day is a puzzle day.
func (c Calendar) Check(year, day int) error {
	n := c.DaysIn(year)
	if n == 0 {
		return fmt.Errorf("no Advent of Code in %d", year)
	}
	if day < 1 || day > n {
		return fmt.Errorf("%d has days 1-%d, not %d", year, n, day)
	}
	return nil
}

// Unlock returns when year/day releases: midnight US Eastern on December day.
func Unlock(year, day int) time.Time {
	return time.Date(year, time.December, day, 0, 0, 0, 0, eastern).UTC()
}

// Unlocked reports whether year/day has released at now.
func Unlocked(year, day int, now time.Time) bool {
	return !now.Before(Unlock(year, day))
}

// NextUnlock returns the first unlock strictly after now in year, and false
// when every day of the year has unlocked.
func (c Calendar) NextUnlock(year int, now time.Time) (day int, at time.Time, ok bool) {
	for d := 1; d <= c.DaysIn(year); d++ {
		if u := Unlock(year, d); u.After(now) {
			return d, u, true
		}
	}
	return 0, time.Time{}, false
}
