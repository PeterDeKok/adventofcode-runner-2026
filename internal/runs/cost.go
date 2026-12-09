package runs

import (
	"fmt"
	"strings"
	"time"
)

// What a run's output and files cost, in words, for aoc run and the
// dashboard alike. Printing in a hot loop is the usual way a solution gets
// slow without anyone noticing: the recording stops at its cap, so the run
// says how much more it printed, and when the cap was reached.

// HumanBytes is a byte count in binary units: "512 B", "1.5 KiB", "4 MiB".
func HumanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, unit := float64(n), "B"
	for _, u := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if f < 1024 {
			break
		}
		f, unit = f/1024, u
	}
	if f >= 100 {
		return fmt.Sprintf("%.0f %s", f, unit)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0") + " " + unit
}

// shortDur is a duration for a person: "350 µs", "49 ms", "1.2 s".
func shortDur(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%d µs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// OutputNote says when the recording was cut, and what the run printed in
// all: "output cut at 4 MiB after 49 ms · 2.1 GiB printed". When a VM sent
// only part of a stream, the total is a lower bound ("more than …"). ""
// when nothing was cut.
func (r Record) OutputNote() string {
	p := r.Printed
	if p == nil || (p.CutAtNS == nil && !p.More) {
		return ""
	}
	total := HumanBytes(p.Total()) + " printed"
	if p.More {
		total = "more than " + total + " (a VM sends at most 256 MiB per stream; 16 MiB with an older guest agent)"
	}
	if p.CutAtNS == nil {
		return total
	}
	return fmt.Sprintf("output cut at %s after %s · %s", HumanBytes(p.Cap), shortDur(time.Duration(*p.CutAtNS)), total)
}

// FilesNote says what AOC_OUT lost: "3 files dropped (64 MiB limit)". ""
// when nothing was dropped.
func (r Record) FilesNote() string {
	d := r.FilesDropped
	if d == nil || d.Files == 0 {
		if r.FilesCut { // recorded before the count
			return "some files dropped (over 1000 files or 64 MiB, or links)"
		}
		return ""
	}
	s := fmt.Sprintf("%d file%s dropped", d.Files, map[bool]string{true: "", false: "s"}[d.Files == 1])
	if len(d.Why) > 0 {
		s += " (" + strings.Join(d.Why, ", ") + ")"
	}
	if d.Bytes > 0 {
		s += " · " + HumanBytes(d.Bytes)
	}
	return s
}
