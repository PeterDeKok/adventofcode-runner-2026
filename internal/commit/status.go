package commit

import (
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// DayStatus is a day's commits as git has them, nothing stored: each
// part's solution commit, and whether the day's code changed since.
type DayStatus struct {
	Day int `json:"day"`
	// Parts are part 1's and part 2's solution commit (short hash), ""
	// when git history has none.
	Parts [2]string `json:"parts"`
	// Changed: a part is committed, and the day's code (repofiles.DayScope:
	// the day's directories, the shared code, the module files) differs
	// from the commit HEAD has of it, so `git status` lists some of it.
	Changed bool `json:"changed,omitempty"`
}

// Committed is part's solution commit ("" none).
func (d DayStatus) Committed(part int) string {
	if part < 1 || part > 2 {
		return ""
	}
	return d.Parts[part-1]
}

// Mark is part's state in one character: ✓ committed, ~ committed and
// changed since, – not committed.
func (d DayStatus) Mark(part int) string {
	switch {
	case d.Committed(part) == "":
		return "–"
	case d.Changed:
		return "~"
	}
	return "✓"
}

// Statuses are days 1..days' commit states, from the branch's history and
// git status's changes (relative to the contract's directory). A day's
// code changed since it was committed when a change falls in its
// DayScope: the same files its runs' code hash covers, so "changed since"
// and a run's "other code" agree.
func Statuses(c *contract.Contract, hist []Logged, changes []Change, days int) []DayStatus {
	var paths []string
	for _, ch := range changes {
		if !ch.Outside {
			paths = append(paths, ch.Path)
		}
	}
	out := make([]DayStatus, 0, days)
	for d := 1; d <= days; d++ {
		s := DayStatus{Day: d}
		for p := 1; p <= 2; p++ {
			if l, ok := Committed(hist, d, p); ok {
				s.Parts[p-1] = l.Hash
			}
		}
		if s.Parts != [2]string{} && len(paths) > 0 {
			s.Changed = len(repofiles.DayScope(c, d, paths)) > 0
		}
		out = append(out, s)
	}
	return out
}
