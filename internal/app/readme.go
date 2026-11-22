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
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// The README stats table: stars and benchmark medians per day, kept between
// two markers in a year's README.md. Only that section is rewritten; aoc
// never commits. Days link to their puzzles: no puzzle text in the repo.
const (
	ReadmeStart = "<!-- aoc:stats: written by aoc (aoc readme); edits between these markers are replaced -->"
	ReadmeEnd   = "<!-- /aoc:stats -->"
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

// ReadmeTable is the stats section for a year (markers included).
func (a *App) ReadmeTable(year int) string {
	subs, _, _ := a.Submissions.Read(year)
	var b strings.Builder
	b.WriteString(ReadmeStart + "\n")
	b.WriteString("| Day | Stars | Part 1 | Part 2 |\n|----:|:-----:|-------:|-------:|\n")
	stars, days := 0, a.Calendar.DaysIn(year)
	var totals [3]int64
	var timed [3]int
	approx := false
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
		var cells [3]string
		var local []bench.Version
		if rs, err := bench.ReadLocal(a.DataDir(), year, d); err == nil {
			local = bench.History(rs, 50)
		}
		for p := 1; p <= 2; p++ {
			cells[p] = "–"
			for _, v := range local { // newest version first
				if v.Solution == contract.Main && v.Part == p && v.Personal && v.Verdict == runs.Correct && v.MedianNS > 0 {
					cells[p] = readmeDur(v.MedianNS)
					if !v.Canonical {
						cells[p] += " ≈"
						approx = true
					}
					totals[p] += v.MedianNS
					timed[p]++
					break
				}
			}
		}
		fmt.Fprintf(&b, "| [%d](https://adventofcode.com/%d/day/%d) | %s | %s | %s |\n",
			d, year, d, strings.Repeat("★", n)+strings.Repeat("☆", 2-n), cells[1], cells[2])
	}
	tot := func(p int) string {
		if timed[p] == 0 {
			return "–"
		}
		return "**" + readmeDur(totals[p]) + "**"
	}
	fmt.Fprintf(&b, "| **Total** | **%d**/%d | %s | %s |\n\n", stars, 2*days, tot(1), tot(2))
	b.WriteString("Times: median of 10 measured runs of the main solution on my input (`aoc bench`), each in a fresh VM")
	if approx {
		b.WriteString("; ≈ measured on a machine that failed the benchmark gate (not comparable)")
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
	s, table := string(old), a.ReadmeTable(year)
	if i := strings.Index(s, ReadmeStart); i >= 0 {
		end := strings.Index(s[i:], ReadmeEnd)
		if end < 0 {
			return false, fmt.Errorf("%s: the stats section has no end marker (%s); fix or remove it", path, ReadmeEnd)
		}
		s = s[:i] + table + s[i+end+len(ReadmeEnd):]
	} else {
		s = strings.TrimRight(s, "\n") + "\n\n## Stars and times\n\n" + table + "\n"
	}
	if s == string(old) {
		return false, nil
	}
	return true, store.WriteFileAtomic(path, []byte(s))
}

func readmeDur(ns int64) string {
	d := time.Duration(ns)
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%d µs", d.Microseconds())
	case d < 10*time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}
