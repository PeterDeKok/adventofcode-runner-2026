package calendar

import (
	"testing"
	"time"
)

func TestUnlockIsMidnightEastern(t *testing.T) {
	got := Unlock(2026, 1)
	want := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if Unlocked(2026, 1, want.Add(-time.Nanosecond)) || !Unlocked(2026, 1, want) {
		t.Fatal("unlock boundary wrong")
	}
}

func TestDays(t *testing.T) {
	var c Calendar
	if c.DaysIn(2024) != 25 || c.DaysIn(2025) != 12 || c.DaysIn(2014) != 0 {
		t.Fatal("defaults")
	}
	c.Days = map[int]int{2026: 3}
	if c.Check(2026, 4) == nil || c.Check(2026, 3) != nil || c.Check(2026, 0) == nil {
		t.Fatal("check")
	}
	d, at, ok := c.NextUnlock(2026, time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC))
	if !ok || d != 3 || !at.Equal(Unlock(2026, 3)) {
		t.Fatal("next", d, at, ok)
	}
	if _, _, ok := c.NextUnlock(2026, Unlock(2026, 3)); ok {
		t.Fatal("no unlock left")
	}
}
