package commit

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// DayFacts are what a catch-up knows of one day: its title and its parts
// (the rest of Facts is the repo's, the same for every day).
type DayFacts struct {
	Day   int
	Title string
	Parts map[int]Part
}

// Pending is the part a catch-up asks a day's commit for: 2 when part 2 is
// accepted and has no solution commit (both parts in one commit when
// neither has one), 1 when only part 1 is waiting, 0 when nothing is.
func Pending(parts map[int]Part) int {
	switch {
	case parts[2].Accepted && parts[2].Committed == "":
		return 2
	case parts[1].Accepted && parts[1].Committed == "":
		return 1
	}
	return 0
}

// CatchUp plans `aoc commit -all`: every accepted part without a solution
// commit, one solution commit per day in day order, planned as `aoc commit
// DAY` would plan it (both parts in one commit when neither was
// committed). First, in a repo without commits, `repo: initial skeleton`
// with the repo-level files and the shared code; else a lib commit when
// shared code changed (r.Lib its summary). Each day's commit takes only
// that day's files; repo-level files otherwise stay out, except the
// README when its only change is aoc's stats table (Facts.Stats): it rides
// along in the newest day's commit, the last one made, since the table
// then shows every day the run commits. Warnings and needs name their
// day, and are confirmed once for the whole plan.
func CatchUp(f Facts, days []DayFacts, r Request) Plan {
	p := Plan{Year: f.Year, Type: TypeSolution, All: true, Days: []int{}, Choices: []Choice{}, Commits: []Commit{}, Others: []Other{}, Warnings: []Warning{}, Refusals: []string{}, Needs: []string{}}
	if f.Busy != "" {
		p.Refusals = append(p.Refusals, fmt.Sprintf("%s is in progress: finish or abort it first, then commit", f.Busy))
	}
	if len(f.Unmerged) > 0 {
		p.Refusals = append(p.Refusals, "unresolved conflicts: "+strings.Join(f.Unmerged, ", "))
	}

	shared, _, _ := changed(f, 0, r.Exclude)
	repo := repoLevel(f, r.Exclude)
	switch {
	case f.Unborn && len(repo)+len(shared) > 0:
		p.Commits = append(p.Commits, Commit{Type: TypeRepo, Summary: Skeleton, Files: files(sortChanges(append(append([]Change{}, repo...), shared...)))})
	case !f.Unborn && len(shared) > 0:
		summary := OneLine(r.Lib)
		if summary == "" {
			p.Needs = append(p.Needs, "shared code changed: a summary for the lib commit that goes first (-lib), or leave the shared files out")
		}
		p.Commits = append(p.Commits, Commit{Type: TypeLib, Summary: summary, Files: files(shared)})
	}

	// The days' plans see no shared or repo-level changes (taken above, or
	// left out; the stats README is the newest day's to take) and nothing
	// staged (checked once, for the whole plan).
	skip := append([]string{}, r.Exclude...)
	clean := make([]Change, len(f.Changes))
	for i, c := range f.Changes {
		if a := f.Areas[c.Path]; !c.Outside && a.Day == 0 && c.Path != f.Stats {
			skip = append(skip, c.Path)
		}
		c.Staged = false
		clean[i] = c
	}
	days = append([]DayFacts{}, days...)
	sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	newest := 0
	for _, d := range days {
		if Pending(d.Parts) > 0 {
			newest = d.Day
		}
	}
	for _, d := range days {
		part := Pending(d.Parts)
		if part == 0 {
			continue
		}
		df := Facts{Year: f.Year, Title: d.Title, Runner: f.Runner, Changes: clean, Areas: f.Areas, Parts: d.Parts}
		if d.Day == newest && !f.Unborn {
			df.Stats = f.Stats
		}
		dp := Build(df, Request{Day: d.Day, Part: part, Type: TypeSolution, Solution: r.Solution, Exclude: skip})
		p.Days = append(p.Days, d.Day)
		p.Commits = append(p.Commits, dp.Commits...)
		for _, w := range dp.Warnings {
			if w.Part > 0 {
				w.Text = fmt.Sprintf("day %d part %d: %s", d.Day, w.Part, strings.TrimPrefix(w.Text, fmt.Sprintf("part %d: ", w.Part)))
			} else {
				w.Text = fmt.Sprintf("day %d: %s", d.Day, w.Text)
			}
			p.Warnings = append(p.Warnings, w)
		}
		for _, n := range dp.Needs {
			p.Needs = append(p.Needs, fmt.Sprintf("day %d: %s", d.Day, n))
		}
		// BenchParts stays empty: parts of different days are no list
		// one benchmark could take (a benchmark is of one day).
		if dp.NoBenchmark {
			p.NoBenchmark = true
			if p.Bench == "" {
				p.Bench = dp.Bench
			}
		}
	}
	if len(p.Commits) == 0 {
		p.Needs = append(p.Needs, "something to commit: every accepted part has a solution commit")
	}

	for _, c := range f.Changes {
		a := f.Areas[c.Path]
		isRepo := !a.Shared && a.Day == 0
		if c.Outside || !(a.Shared || isRepo && f.Unborn || slices.Contains(p.Days, a.Day)) {
			continue
		}
		p.Choices = append(p.Choices, Choice{Path: c.Path, Status: c.Status, Shared: a.Shared, Repo: isRepo, Excluded: slices.Contains(r.Exclude, c.Path)})
	}
	if ch, ok := statsChoice(f, TypeSolution, r.Exclude); ok && newest > 0 {
		p.Choices = append(p.Choices, ch)
	}
	p.Others = left(f, r.Exclude, p.Commits)
	if foreign := foreignStaged(f.Changes, p.Commits); len(foreign) > 0 {
		p.Refusals = append(p.Refusals, "you staged changes that are not part of these commits: "+strings.Join(foreign, ", ")+
			" (commit them first, or unstage them: git restore --staged <path>)")
	}
	p.Fingerprint = fingerprint(p.Commits)
	return p
}
