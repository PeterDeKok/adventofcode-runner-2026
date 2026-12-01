package commit

import (
	"fmt"
	"strings"
)

// The README stats section: aoc's table of stars and times, kept between
// two markers in a year's README.md (app.ReadmeTable writes it). The
// markers and where the section goes live here, so the planner that lets
// the section ride along and the writer that puts it there agree.
const (
	StatsStart = "<!-- aoc:stats: written by aoc (aoc readme); edits between these markers are replaced -->"
	StatsEnd   = "<!-- /aoc:stats -->"
	// StatsHeading goes above the section when it is added to a README
	// that has none.
	StatsHeading = "## Stars and times"
)

// statsSpan is where the section is in s, markers included: ok false when
// s has no start marker; err when it has one without an end after it.
func statsSpan(s string) (i, j int, ok bool, err error) {
	i = strings.Index(s, StatsStart)
	if i < 0 {
		return 0, 0, false, nil
	}
	end := strings.Index(s[i:], StatsEnd)
	if end < 0 {
		return 0, 0, false, fmt.Errorf("the stats section has no end marker (%s); fix or remove it", StatsEnd)
	}
	return i, i + end + len(StatsEnd), true, nil
}

// SpliceStats is readme with its stats section replaced by section
// (markers included), or, when it has none, with the section appended at
// the end under StatsHeading.
func SpliceStats(readme, section string) (string, error) {
	i, j, ok, err := statsSpan(readme)
	if err != nil {
		return "", err
	}
	if ok {
		return readme[:i] + section + readme[j:], nil
	}
	return appendStats(readme, section), nil
}

func appendStats(readme, section string) string {
	return strings.TrimRight(readme, "\n") + "\n\n" + StatsHeading + "\n\n" + section + "\n"
}

// StatsOnly reports whether the only difference between a README as HEAD
// has it (head) and as the working tree has it (work) lies inside the
// stats section: both have the section and are equal with it cut out, or
// head has none and work is head with the section appended exactly as
// SpliceStats appends it. Anything else (no README in HEAD, a section
// without its end marker, a byte changed outside the section) is not.
func StatsOnly(head, work string) bool {
	if head == work {
		return false
	}
	wi, wj, wok, err := statsSpan(work)
	if err != nil || !wok {
		return false
	}
	hi, hj, hok, err := statsSpan(head)
	if err != nil {
		return false
	}
	if hok {
		return head[:hi] == work[:wi] && head[hj:] == work[wj:]
	}
	// First time: the whole section appended, nothing else touched.
	return work == appendStats(head, work[wi:wj])
}
