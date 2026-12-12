package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/besttime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// The README stats table: stars and part times per day (besttime.Part:
// benchmark medians of the code now, else its fastest dev run), kept between
// two markers in a year's README.md (commit.StatsStart, commit.StatsEnd).
// Only that section is rewritten. Every commit aoc makes that changes code
// carries the README with the table of that commit's own tree
// (commit.AttachStats); a measure commit takes the working tree's when
// nothing else in it changed (commit.StatsOnly). Days link to their
// puzzles: no puzzle text in the repo.
const (
	ReadmeStart = commit.StatsStart
	ReadmeEnd   = commit.StatsEnd
)

// Starred reports whether a part has a star (an accepted answer, recorded
// either way).
func (a *App) Starred(year, day, part int, subs []submissions.Record) bool {
	if _, ok := submissions.AcceptedAt(subs, day, part); ok {
		return true
	}
	_, solved := a.Inputs.Solved(year, day, part)
	return solved
}

// ReadmeTable is the stats section for a year (markers included), for the
// code in the year's repo now.
func (a *App) ReadmeTable(year int) string { return a.ReadmeTableFor(year, a.RunCodeHasher(year)) }

// ReadmeTableFor is the stats section for a year with each day's code hash
// from hashOf: a planned commit's table is that of its own tree.
func (a *App) ReadmeTableFor(year int, hashOf func(day int) string) string {
	subs, _, _ := a.Submissions.Read(year)
	var b strings.Builder
	b.WriteString(ReadmeStart + "\n")
	b.WriteString("| Day | Stars | Part 1 | Part 2 |\n|----:|:-----:|-------:|-------:|\n")
	stars, days := 0, a.Calendar.DaysIn(year)
	var totals [3]int64
	var timed [3]int
	approx, dev, older := false, false, false
	// The cells' timings: solve times (the timing harness) and process
	// times; a table with both marks the process ones.
	type cell struct {
		text  string
		solve bool
	}
	var rows []struct {
		day, stars int
		cells      [3]*cell
	}
	solves, processes := 0, 0
	for d := 1; d <= days; d++ {
		var got [3]bool
		n := 0
		for p := 1; p <= 2; p++ {
			if got[p] = a.Starred(year, d, p, subs); got[p] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		stars += n
		var cells [3]*cell
		local, _ := bench.ReadLocal(a.DataDir(), year, d)
		recs, _, _ := a.Runs.Read(year, d)
		hash := hashOf(d)
		for p := 1; p <= 2; p++ {
			// The rule every view follows: the benchmark of the day's code
			// as it is now, so benchmarking an old checkout does not
			// replace it; else that code's fastest correct dev run (‡).
			v := besttime.Part(recs, local, a.Inputs, year, d, p, contract.Main, hash)
			if v == nil {
				continue
			}
			c := &cell{text: readmeDur(v.NS), solve: v.Timing == runs.TimingHarness}
			switch {
			case v.Source == besttime.Run:
				c.text += " ‡"
				dev = true
			case !v.Canonical:
				c.text += " ≈"
				approx = true
			}
			if v.Source == besttime.Bench && v.OlderMethod {
				c.text += " °"
				older = true
			}
			if c.solve {
				solves++
			} else {
				processes++
			}
			cells[p] = c
			totals[p] += v.NS
			timed[p]++
		}
		rows = append(rows, struct {
			day, stars int
			cells      [3]*cell
		}{d, n, cells})
	}
	mixed := solves > 0 && processes > 0
	for _, r := range rows {
		var text [3]string
		for p := 1; p <= 2; p++ {
			switch c := r.cells[p]; {
			case c == nil:
				text[p] = "–"
			case mixed && !c.solve:
				text[p] = c.text + " †"
			default:
				text[p] = c.text
			}
		}
		fmt.Fprintf(&b, "| [%d](https://adventofcode.com/%d/day/%d) | %s | %s | %s |\n",
			r.day, year, r.day, strings.Repeat("★", r.stars)+strings.Repeat("☆", 2-r.stars), text[1], text[2])
	}
	tot := func(p int) string {
		if timed[p] == 0 {
			return "–"
		}
		return "**" + readmeDur(totals[p]) + "**"
	}
	fmt.Fprintf(&b, "| **Total** | **%d**/%d | %s | %s |\n\n", stars, 2*days, tot(1), tot(2))
	switch {
	case solves > 0 && !mixed:
		b.WriteString("Times: the solve call alone, timed inside the process by aoc's timing harness (no process start-up); median of 10 measured runs of the main solution on my input (`aoc bench`), each in its own fresh VM after 2 warmup calls there")
	case mixed:
		b.WriteString("Times: median of 10 measured runs of the main solution on my input (`aoc bench`), each in its own fresh VM after 2 warmup calls there: the solve call alone (aoc's timing harness), † the whole process, start to exit")
	default:
		b.WriteString("Times: median of 10 measured runs of the main solution on my input (`aoc bench`), each in its own fresh VM after 2 warmup calls there")
	}
	if approx {
		b.WriteString("; ≈ measured on a machine that failed the benchmark gate (not comparable)")
	}
	if older {
		b.WriteString("; ° measured by an older benchmark method (each warmup in its own VM; not comparable until benchmarked again)")
	}
	if dev {
		b.WriteString("; ‡ no benchmark of this code yet: its fastest correct dev run (a single run, not the benchmark protocol; not comparable)")
	}
	b.WriteString(".\n" + ReadmeEnd)
	return b.String()
}

// UpdateReadme rewrites the stats section of the year's README.md (added
// at the end the first time). A missing README is left missing. It reports
// whether the file changed.
func (a *App) UpdateReadme(year int) (bool, error) {
	path := filepath.Join(a.Config.RepoFor(year, "", a.home), "README.md")
	old, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s, err := commit.SpliceStats(string(old), a.ReadmeTable(year))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if s == string(old) {
		return false, nil
	}
	return true, store.WriteFileAtomic(path, []byte(s))
}

// readmeDur is a time for the table: ns below a microsecond, one decimal
// below ten (solve times are that small).
func readmeDur(ns int64) string {
	d := time.Duration(ns)
	switch {
	case d < time.Microsecond:
		return fmt.Sprintf("%d ns", ns)
	case d < 10*time.Microsecond:
		return fmt.Sprintf("%.1f µs", float64(d)/float64(time.Microsecond))
	case d < time.Millisecond:
		return fmt.Sprintf("%d µs", d.Microseconds())
	case d < 10*time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}
