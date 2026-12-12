package commit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
)

// Request is what the user asked for: aoc commit's flags, or the dialog.
type Request struct {
	Day  int    `json:"day"`
	Part int    `json:"part"` // 1 or 2 (the caller picks a default)
	Type string `json:"type"` // "" takes the suggestion, if there is one
	// Solution is the one whose runtime the trailers carry ("" for main).
	Solution string `json:"solution,omitempty"`
	// Note is the summary of a type the user words (fix, perf, draw,
	// refactor, lib), or the body of a solution or measure commit.
	Note string `json:"note,omitempty"`
	// Lib is the summary of the lib commit that goes first when shared
	// code changed (with -type lib, Note is).
	Lib string `json:"lib,omitempty"`
	// Exclude are paths left out (unticked in the dashboard).
	Exclude []string `json:"exclude,omitempty"`
}

// Area is where a changed path belongs.
type Area struct {
	Shared bool // under a [shared] path
	Day    int  // under that day's directories (0: none)
}

// Facts are what is known when planning; the app gathers them, so the
// plan itself is a pure function of them.
type Facts struct {
	Year  int
	Title string // the puzzle's title from the stored page ("" if not stored)
	// Runner is `aoc <version>`.
	Runner  string
	Changes []Change
	// Areas classifies each change's path ([shared] paths, day directories).
	Areas map[string]Area
	Parts map[int]Part // 1 and 2
	// Busy: a merge or rebase in progress; Unmerged: conflicts. Either
	// refuses the commit.
	Busy     string
	Unmerged []string
	// Unborn: the repo has no commits yet, so a `repo: initial skeleton`
	// commit of the repo-level files and the shared code goes first.
	Unborn bool
	// Stats is the README (a repo-level path) whose only change since HEAD
	// is aoc's stats section (StatsOnly), "" when there is none: it rides
	// along in the commits that record numbers (RidesStats) instead of
	// waiting for a repo commit.
	Stats string
}

// Warning is something that asks for one more confirmation (as submit's
// warnings do): the commit is likely not what was meant.
type Warning struct {
	Code string `json:"code"`
	Part int    `json:"part,omitempty"`
	Text string `json:"text"`
}

// Warning codes, stable: the dashboard passes the ones it showed as -ack.
const (
	WarnNotAccepted      = "not_accepted"      // the part has no accepted answer
	WarnCodeChanged      = "code_changed"      // no run of this code gave the accepted answer
	WarnNoBenchmark      = "no_benchmark"      // Runtime falls back to the fastest run (or is absent)
	WarnNondeterministic = "nondeterministic"  // this code gave different answers on your input
	WarnCommitted        = "already_committed" // the part has a solution commit already
	WarnContainsAnswer   = "contains_answer"   // a file holds a token equal to an answer (or a short input)
)

// Other is a changed path no commit of the plan includes, and why.
type Other struct {
	Path string `json:"path"`
	Why  string `json:"why"` // "day 4", "shared", "repo", "excluded", "outside"
}

// Plan is what `aoc commit` would do: the commits in order, what stays
// out, the warnings and what stops it.
type Plan struct {
	Year     int    `json:"year"`
	Day      int    `json:"day"`
	Part     int    `json:"part"`
	Solution string `json:"solution,omitempty"`
	// Type is the type planned: the one asked for, else the suggestion;
	// "" when neither (the plan then needs a type and has no commits).
	Type string `json:"type"`
	// Suggested is the type that fits what changed, "" when no rule says
	// (there is no fallback); Why says why, or why not.
	Suggested string `json:"suggested"`
	Why       string `json:"why"`
	// Choices is every changed path a commit could take, for the dialog's
	// ticks: the day's (or, refactor, the days') and the shared ones.
	Choices  []Choice  `json:"choices"`
	Commits  []Commit  `json:"commits"`
	Others   []Other   `json:"others"`
	Warnings []Warning `json:"warnings"`
	// Refusals stop the commit with no override: secrets in a file, a
	// merge in progress, foreign staged changes.
	Refusals []string `json:"refusals"`
	// Needs are what the request lacks (a summary, something to commit).
	Needs []string `json:"needs"`
	// NoBenchmark: a Runtime the commits carry is not a benchmark of this
	// code. BenchParts are the parts whose is not (both, in a day commit
	// where neither has one), and Bench is the command that benchmarks
	// exactly those (`aoc bench 3 -p 1`, or `aoc bench 3` for both). A
	// catch-up spans days, so it names no parts: Bench is its first day's
	// command, and the warnings say which days and parts.
	NoBenchmark bool   `json:"no_benchmark,omitempty"`
	BenchParts  []int  `json:"bench_parts,omitempty"`
	Bench       string `json:"bench,omitempty"`
	// SpeedupHint says why a part whose Runtime is faster than its
	// Runtime-Before gets no Speedup and no perf suggestion: one side is
	// a dev run, not a benchmark median (Part.Comparable); "" otherwise.
	SpeedupHint string `json:"speedup_hint,omitempty"`
	// Fingerprint names the commits and their files: the dashboard sends
	// back the one it showed, and a plan that changed since is not made.
	Fingerprint string `json:"fingerprint"`
	// All: a catch-up (aoc commit -all), one commit per day in Days.
	All  bool  `json:"all,omitempty"`
	Days []int `json:"days,omitempty"`
	// Stale: the plan commits shared code and this many parts went stale
	// only through shared code (aoc bench -stale, leaving out days with
	// uncommitted code of their own): the dialog offers to re-bench them
	// first, so the commits' stats tables have their times. StaleSummary
	// says how much that is ("4 parts over 3 days, 9 measurements, ~3
	// min").
	Stale        int    `json:"stale,omitempty"`
	StaleSummary string `json:"stale_summary,omitempty"`
}

// SharedCode reports whether a commit of the plan takes shared code: a
// [shared] path, or a repo-level file that is not Markdown (aoc.toml,
// go.mod: config changes every day's code too).
func (p Plan) SharedCode(f Facts) bool {
	for _, c := range p.Commits {
		for _, file := range c.Files {
			if a := f.Areas[file.Path]; a.Shared || a.Day == 0 && !strings.EqualFold(path.Ext(file.Path), ".md") {
				return true
			}
		}
	}
	return false
}

// Choice is a path the dialog can untick.
type Choice struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Shared bool   `json:"shared,omitempty"`
	Repo   bool   `json:"repo,omitempty"` // a repo-level file
	// Stats: the README whose only change is aoc's stats table, riding
	// along (Facts.Stats).
	Stats    bool `json:"stats,omitempty"`
	Excluded bool `json:"excluded,omitempty"`
}

// Ready reports whether the plan can be made as it is.
func (p Plan) Ready() bool { return len(p.Refusals) == 0 && len(p.Needs) == 0 && len(p.Commits) > 0 }

// Unacknowledged are the warnings whose codes are not in acked.
func (p Plan) Unacknowledged(acked []string) []Warning {
	var out []Warning
	for _, w := range p.Warnings {
		if !slices.Contains(acked, w.Code) {
			out = append(out, w)
		}
	}
	return out
}

// Suggest is the type that fits what changed (minus the excluded paths),
// by the first rule that holds; the user can pick another. A part that
// has no solution commit is a solution; one that has is never suggested
// one. Faster than the part's last committed Runtime is perf, when both
// are benchmark medians (Part.Comparable); shared code
// changed with other days is refactor; shared code alone is lib;
// repo-level files alone are repo. Nothing else suggests anything: "" and
// why not (measure is never suggested).
func Suggest(f Facts, day, part int, exclude []string) (string, string) {
	p := f.Parts[part]
	shared, mine, others := changed(f, day, exclude)
	switch {
	case p.Committed == "":
		return TypeSolution, fmt.Sprintf("part %d has no solution commit yet", part)
	case faster(p) && p.Comparable():
		return TypePerf, fmt.Sprintf("faster than the last committed Runtime (%s → %s)", Duration(*p.Before), Duration(time.Duration(p.Runtime.NS)))
	case len(shared) > 0 && len(others) > 0:
		return TypeRefactor, "shared code changed, and other days with it"
	case len(shared) > 0 && len(mine) == 0:
		return TypeLib, "only shared code changed"
	case len(mine) == 0 && len(others) == 0 && len(repoLevel(f, exclude)) > 0:
		return TypeRepo, "only repo-level files changed"
	}
	if faster(p) {
		return "", fmt.Sprintf("part %d is committed (%s); its Runtime is below the last committed one, but only benchmark medians on both sides make a perf (bench first)", part, p.Committed)
	}
	return "", fmt.Sprintf("part %d is committed (%s) and nothing tells what this change is", part, p.Committed)
}

// faster: the part's Runtime is below its last committed Runtime, however
// either was measured.
func faster(p Part) bool {
	return p.Runtime != nil && p.Before != nil && time.Duration(p.Runtime.NS) < *p.Before
}

// speedupHint is why a faster part gets no Speedup (Plan.SpeedupHint).
func speedupHint(p Part, day int, solution string) string {
	switch {
	case !faster(p) || p.Comparable():
		return ""
	case p.Runtime.Method != MethodBenchmark:
		return fmt.Sprintf("no Speedup and no perf suggestion: the Runtime is a dev run, not a benchmark median; bench first to get a Speedup (%s)", BenchCommand(day, p.Part, solution))
	}
	return fmt.Sprintf("no Speedup and no perf suggestion: the last committed Runtime (%s) is a dev run, not a benchmark median", p.BeforeCommit)
}

// changed splits the changes (minus excluded paths) into shared, the day's
// own, and other days' (by day).
func changed(f Facts, day int, exclude []string) (shared, mine []Change, others map[int][]Change) {
	others = map[int][]Change{}
	for _, c := range f.Changes {
		if c.Outside || slices.Contains(exclude, c.Path) {
			continue
		}
		a := f.Areas[c.Path]
		switch {
		case a.Shared:
			shared = append(shared, c)
		case a.Day == day:
			mine = append(mine, c)
		case a.Day > 0:
			others[a.Day] = append(others[a.Day], c)
		}
	}
	return shared, mine, others
}

// repoLevel are the changes (minus excluded paths) that are the repo's
// own: neither shared nor any day's (aoc.toml, go.mod, the README).
func repoLevel(f Facts, exclude []string) []Change {
	var out []Change
	for _, c := range f.Changes {
		if a := f.Areas[c.Path]; !c.Outside && !a.Shared && a.Day == 0 && !slices.Contains(exclude, c.Path) {
			out = append(out, c)
		}
	}
	return out
}

// RidesStats reports whether a commit of type t takes the working tree's
// stats README along as it is (Facts.Stats): only measure, which changes
// no code. Every other commit carries the README with the table of its own
// tree instead (AttachStats).
func RidesStats(t string) bool { return t == TypeMeasure }

// statsChange is the stats README's change when a commit of type t takes
// it: it rides (RidesStats), it is in the changes and not unticked (in
// an unborn repo the skeleton takes it, as any repo-level file).
func statsChange(f Facts, t string, exclude []string) (Change, bool) {
	if f.Stats == "" || f.Unborn || !RidesStats(t) || slices.Contains(exclude, f.Stats) {
		return Change{}, false
	}
	for _, c := range f.Changes {
		if c.Path == f.Stats && !c.Outside {
			if a := f.Areas[c.Path]; a.Shared || a.Day != 0 {
				return Change{}, false
			}
			return c, true
		}
	}
	return Change{}, false
}

// statsChoice is the stats README as a tick of a commit of type t.
func statsChoice(f Facts, t string, exclude []string) (Choice, bool) {
	c, ok := statsChange(f, t, nil)
	if !ok {
		return Choice{}, false
	}
	return Choice{Path: c.Path, Status: c.Status, Repo: true, Stats: true, Excluded: slices.Contains(exclude, c.Path)}, true
}

func files(cs []Change) []File {
	out := make([]File, len(cs))
	for i, c := range cs {
		out[i] = File{Path: c.Path, Status: c.Status}
	}
	return out
}

// Build plans the request: lib first when shared code changed, then the
// part (both parts in one day-scoped solution commit when part 2 is asked
// and neither was ever committed), or one refactor commit for every
// changed day; measure alone, with no files; repo alone, with the
// repo-level files. The README rides along in a measure commit when its
// only change is aoc's stats table (Facts.Stats); every other commit gets
// the table of its own tree afterwards (AttachStats).
// In a repo without commits, `repo: initial skeleton` goes first, with the
// repo-level files and the shared code (lib keeps its shared code).
func Build(f Facts, r Request) Plan {
	p := Plan{Year: f.Year, Day: r.Day, Part: r.Part, Solution: r.Solution, Choices: []Choice{}, Commits: []Commit{}, Others: []Other{}, Warnings: []Warning{}, Refusals: []string{}, Needs: []string{}}
	if p.Solution == "main" {
		p.Solution = ""
	}
	p.Suggested, p.Why = Suggest(f, r.Day, r.Part, r.Exclude)
	if pf, ok := f.Parts[r.Part]; ok {
		p.SpeedupHint = speedupHint(pf, r.Day, p.Solution)
	}
	p.Type = r.Type
	if p.Type == "" {
		p.Type = p.Suggested
	}
	if p.Type != "" && !KnownType(p.Type) {
		p.Needs = append(p.Needs, fmt.Sprintf("unknown type %q (%s)", p.Type, typeNames()))
		return p
	}
	if f.Busy != "" {
		p.Refusals = append(p.Refusals, fmt.Sprintf("%s is in progress: finish or abort it first, then commit", f.Busy))
	}
	if len(f.Unmerged) > 0 {
		p.Refusals = append(p.Refusals, "unresolved conflicts: "+strings.Join(f.Unmerged, ", "))
	}

	shared, mine, others := changed(f, r.Day, r.Exclude)
	repo := repoLevel(f, r.Exclude)
	note := OneLine(r.Note)

	if f.Unborn && p.Type != TypeRepo && p.Type != "" {
		sk := append([]Change{}, repo...)
		if p.Type != TypeLib {
			sk, shared = append(sk, shared...), nil
		}
		if len(sk) > 0 {
			p.Commits = append(p.Commits, Commit{Type: TypeRepo, Summary: Skeleton, Files: files(sortChanges(sk))})
		}
	}

	if p.Type == TypeMeasure {
		if ch, ok := statsChoice(f, p.Type, r.Exclude); ok {
			p.Choices = append(p.Choices, ch)
		}
		p.Commits = append(p.Commits, measureCommit(f, r, &p))
		p.Others = left(f, r.Exclude, p.Commits)
		p.Fingerprint = fingerprint(p.Commits)
		return p
	}

	// The ticks: every path a commit of this type could take.
	for _, c := range f.Changes {
		a := f.Areas[c.Path]
		isRepo := !a.Shared && a.Day == 0
		if c.Outside || !(a.Shared && (p.Type != TypeRepo || f.Unborn) || isRepo && (p.Type == TypeRepo || f.Unborn) ||
			(p.Type != TypeLib && p.Type != TypeRepo && a.Day == r.Day && a.Day > 0) || (p.Type == TypeRefactor && a.Day > 0)) {
			continue
		}
		p.Choices = append(p.Choices, Choice{Path: c.Path, Status: c.Status, Shared: a.Shared, Repo: isRepo, Excluded: slices.Contains(r.Exclude, c.Path)})
	}
	if ch, ok := statsChoice(f, p.Type, r.Exclude); ok {
		p.Choices = append(p.Choices, ch)
	}
	if p.Type == "" {
		p.Needs = append(p.Needs, "a type (-type): nothing suggests one")
		p.Fingerprint = fingerprint(nil)
		return p
	}

	if len(shared) > 0 && p.Type != TypeRepo {
		summary := OneLine(r.Lib)
		if p.Type == TypeLib {
			summary = note
		}
		if summary == "" {
			if p.Type == TypeLib {
				p.Needs = append(p.Needs, "a summary for the lib commit (-m)")
			} else {
				p.Needs = append(p.Needs, "shared code changed: a summary for the lib commit that goes first (-lib), or leave the shared files out")
			}
		}
		p.Commits = append(p.Commits, Commit{Type: TypeLib, Summary: summary, Files: files(shared)})
	}

	switch {
	case p.Type == TypeLib:
		if len(shared) == 0 {
			p.Needs = append(p.Needs, "no shared code changed ([shared] paths in aoc.toml)")
		}
	case p.Type == TypeRepo:
		take := repo
		if f.Unborn {
			take = append(append([]Change{}, repo...), shared...)
		}
		summary := note
		if summary == "" && f.Unborn {
			summary = Skeleton
		}
		if len(take) == 0 {
			p.Needs = append(p.Needs, "no repo-level files changed (anything outside the days' directories and the [shared] paths)")
		}
		if summary == "" {
			p.Needs = append(p.Needs, "a summary (-m)")
		}
		p.Commits = append(p.Commits, Commit{Type: TypeRepo, Summary: summary, Files: files(sortChanges(take))})
	case p.Type == TypeRefactor:
		all := append(append([]Change{}, mine...), flatten(others)...)
		var days []int
		if len(mine) > 0 {
			days = append(days, r.Day)
		}
		for d := range others {
			days = append(days, d)
		}
		sort.Ints(days)
		if len(all) == 0 {
			p.Needs = append(p.Needs, "no day's code changed to refactor")
		}
		if note == "" {
			p.Needs = append(p.Needs, "a summary (-m)")
		}
		p.Commits = append(p.Commits, Commit{Type: TypeRefactor, Scope: DaysScope(days), Summary: note, Files: files(sortChanges(all))})
	default:
		p.Commits = append(p.Commits, partCommits(f, r, &p, mine, note)...)
	}

	p.Others = left(f, r.Exclude, p.Commits)
	refuseStaged(&p, f)
	p.Fingerprint = fingerprint(p.Commits)
	return p
}

// stagedPrefix starts the refusal of staged changes no commit takes.
const stagedPrefix = "you staged changes that are not part of "

// refuseStaged refuses the plan when something is staged that none of its
// commits takes (replacing an earlier such refusal: AttachStats calls it
// again once the README is in).
func refuseStaged(p *Plan, f Facts) {
	p.Refusals = slices.DeleteFunc(p.Refusals, func(r string) bool { return strings.HasPrefix(r, stagedPrefix) })
	if foreign := foreignStaged(f.Changes, p.Commits); len(foreign) > 0 {
		what := "this commit"
		if p.All {
			what = "these commits"
		}
		p.Refusals = append(p.Refusals, stagedPrefix+what+": "+strings.Join(foreign, ", ")+
			" (commit them first, or unstage them: git restore --staged <path>)")
	}
}

// partCommits are a part-scoped type's commit, with its warnings: one
// for the part asked, or, for a solution of part 2 when neither part was
// ever committed, one for the whole day (the day's files cannot be split
// by part).
func partCommits(f Facts, r Request, p *Plan, mine []Change, note string) []Commit {
	if p.Type == TypeSolution && r.Part == 2 && f.Parts[1].Committed == "" && f.Parts[2].Committed == "" {
		return []Commit{dayCommit(f, r, p, mine)}
	}
	pf := f.Parts[r.Part]
	pf.Solution = p.Solution
	if p.Type != TypeSolution && len(mine) == 0 {
		p.Needs = append(p.Needs, fmt.Sprintf("nothing changed in day %d's code", r.Day))
	}
	c := Commit{Type: p.Type, Scope: PartScope(r.Day, r.Part), Part: r.Part, Files: withStats(f, p.Type, r.Exclude, files(mine))}
	c.Empty = len(c.Files) == 0
	if p.Type == TypeSolution {
		c.Summary = titleOf(f, r, p)
		c.Body = strings.TrimSpace(r.Note)
		if pf.Committed != "" {
			p.Warnings = append(p.Warnings, Warning{Code: WarnCommitted, Part: r.Part,
				Text: fmt.Sprintf("part %d already has a solution commit (%s): this is probably a fix, perf, refactor, draw or measure", r.Part, pf.Committed)})
		}
	} else {
		c.Summary = note
		if note == "" {
			p.Needs = append(p.Needs, "a summary (-m)")
		}
	}
	c.Trailers = Trailers(p.Type, pf, f.Runner)
	p.Warnings = append(p.Warnings, partWarnings(pf, false, carriesRuntime(p.Type))...)
	noBenchmark(p, r.Part, pf, r, carriesRuntime(p.Type))
	return []Commit{c}
}

// dayCommit is one solution commit for both parts, `solution(d03):
// <title>`: each accepted part's trailers under its prefix (P1-, P2-), the
// part-independent ones once, each part's warnings named by part.
func dayCommit(f Facts, r Request, p *Plan, mine []Change) Commit {
	c := Commit{Type: TypeSolution, Scope: DayScope(r.Day), Summary: titleOf(f, r, p), Body: strings.TrimSpace(r.Note), Files: withStats(f, TypeSolution, r.Exclude, files(mine))}
	c.Empty = len(c.Files) == 0
	var parts []Part
	for n := 1; n <= 2; n++ {
		pf := f.Parts[n]
		pf.Part, pf.Solution = n, p.Solution
		parts = append(parts, pf)
		// A part left out of the trailers (not accepted) has no Runtime
		// to miss.
		p.Warnings = append(p.Warnings, partWarnings(pf, true, pf.Accepted)...)
		noBenchmark(p, n, pf, r, pf.Accepted)
	}
	c.Trailers = DayTrailers(parts, f.Runner)
	return c
}

// measureCommit is an empty commit that records one part's numbers as
// they are now: its own trailers, the title as summary, -m as body.
func measureCommit(f Facts, r Request, p *Plan) Commit {
	pf := f.Parts[r.Part]
	pf.Solution = p.Solution
	c := Commit{Type: TypeMeasure, Scope: PartScope(r.Day, r.Part), Part: r.Part, Summary: titleOf(f, r, p), Body: strings.TrimSpace(r.Note), Files: withStats(f, TypeMeasure, r.Exclude, []File{})}
	c.Empty = len(c.Files) == 0
	c.Trailers = Trailers(TypeMeasure, pf, f.Runner)
	if len(c.Trailers) == 0 {
		p.Needs = append(p.Needs, fmt.Sprintf("something to record: part %d has no Runtime of this code, no solve time and no wrong answers", r.Part))
	}
	p.Warnings = append(p.Warnings, partWarnings(pf, false, true)...)
	noBenchmark(p, r.Part, pf, r, true)
	return c
}

// withStats is fs and, when a commit of type t takes it, the stats README.
func withStats(f Facts, t string, exclude []string, fs []File) []File {
	if c, ok := statsChange(f, t, exclude); ok {
		fs = append(fs, File{Path: c.Path, Status: c.Status})
	}
	return fs
}

// titleOf is the subject of a solution or measure commit: the puzzle's
// title, or a need when its page is not stored.
func titleOf(f Facts, r Request, p *Plan) string {
	t := OneLine(f.Title)
	if t == "" {
		p.Needs = append(p.Needs, fmt.Sprintf("the puzzle's title: day %d's page is not stored (aoc fetch %d)", r.Day, r.Day))
	}
	return t
}

// noBenchmark marks a plan whose Runtime for the part is not a benchmark
// of this code: the part joins BenchParts, and Bench benchmarks all of
// them (one part, or both: aoc bench's default).
func noBenchmark(p *Plan, part int, pf Part, r Request, runtime bool) {
	if !runtime || (pf.Runtime != nil && pf.Runtime.Method == MethodBenchmark) {
		return
	}
	p.NoBenchmark = true
	if !slices.Contains(p.BenchParts, part) {
		p.BenchParts = append(p.BenchParts, part)
		slices.Sort(p.BenchParts)
	}
	which := 0 // both
	if len(p.BenchParts) == 1 {
		which = p.BenchParts[0]
	}
	p.Bench = BenchCommand(r.Day, which, p.Solution)
}

// foreignStaged are the paths staged in the index that none of the
// commits takes: the user's own work in progress, which a commit made now
// would either sweep in or have to work around. aoc does neither.
func foreignStaged(cs []Change, commits []Commit) []string {
	mine := map[string]bool{}
	for _, c := range commits {
		for _, f := range c.Files {
			mine[f.Path] = true
		}
	}
	var out []string
	for _, c := range cs {
		if c.Staged && (c.Outside || !mine[c.Path]) {
			out = append(out, c.Path)
		}
	}
	return out
}

func carriesRuntime(t string) bool {
	return t == TypeSolution || t == TypeFix || t == TypePerf || t == TypeMeasure
}

// BenchOf names the code a plan's BenchParts lack a benchmark of: "part
// 1's code", "parts 1 and 2's code" ("this code" when none are named).
func BenchOf(parts []int) string {
	switch len(parts) {
	case 0:
		return "this code"
	case 1:
		return fmt.Sprintf("part %d's code", parts[0])
	}
	names := make([]string, len(parts))
	for i, n := range parts {
		names[i] = fmt.Sprint(n)
	}
	return fmt.Sprintf("parts %s and %s's code", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
}

// BenchCommand is the benchmark that would give a part a real Runtime
// (part 0: both parts).
func BenchCommand(day, part int, solution string) string {
	s := fmt.Sprintf("aoc bench %d", day)
	if part > 0 {
		s += fmt.Sprintf(" -p %d", part)
	}
	if solution != "" && solution != "main" {
		s += " -s " + solution
	}
	return s
}

// partWarnings are a part's warnings: not accepted (or the code changed
// since it was), no benchmark when the commit carries its Runtime, and
// nondeterministic. several names the part in each text (a day commit).
func partWarnings(p Part, several, runtime bool) []Warning {
	var ws []Warning
	add := func(code, text string) {
		if several && !strings.HasPrefix(text, fmt.Sprintf("part %d ", p.Part)) {
			text = fmt.Sprintf("part %d: %s", p.Part, text)
		}
		ws = append(ws, Warning{Code: code, Part: p.Part, Text: text})
	}
	if !p.Accepted {
		add(WarnNotAccepted, fmt.Sprintf("part %d is not accepted yet", p.Part))
	} else if p.CodeRun != "" {
		add(WarnCodeChanged, p.CodeRun)
	}
	if runtime {
		switch {
		case p.Runtime == nil:
			add(WarnNoBenchmark, "no benchmark and no correct speed run of this code: no Runtime")
		case p.Runtime.Method != MethodBenchmark:
			add(WarnNoBenchmark, "no benchmark of this code: Runtime is its fastest run")
		}
	}
	if p.Differs != "" {
		add(WarnNondeterministic, "this code gave different answers on your input ("+p.Differs+")")
	}
	return ws
}

func flatten(m map[int][]Change) []Change {
	var out []Change
	for _, cs := range m {
		out = append(out, cs...)
	}
	return sortChanges(out)
}

func sortChanges(cs []Change) []Change {
	sort.Slice(cs, func(i, j int) bool { return cs[i].Path < cs[j].Path })
	return cs
}

// left are the changes none of the commits takes, and why, by path.
func left(f Facts, exclude []string, commits []Commit) []Other {
	taken := map[string]bool{}
	for _, c := range commits {
		for _, file := range c.Files {
			taken[file.Path] = true
		}
	}
	out := []Other{}
	for _, c := range f.Changes {
		switch {
		case c.Outside:
			out = append(out, Other{c.Path, "outside"})
		case taken[c.Path]:
		case slices.Contains(exclude, c.Path):
			out = append(out, Other{c.Path, "excluded"})
		default:
			out = append(out, Other{c.Path, areaWhy(f.Areas[c.Path], false)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// areaWhy is why a change stays out: where it belongs.
func areaWhy(a Area, outside bool) string {
	switch {
	case outside:
		return "outside"
	case a.Shared:
		return "shared"
	}
	return dayWhy(a.Day)
}

func dayWhy(d int) string {
	if d == 0 {
		return "repo"
	}
	return fmt.Sprintf("day %d", d)
}

func typeNames() string {
	names := make([]string, len(Types))
	for i, t := range Types {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func fingerprint(cs []Commit) string {
	h := sha256.New()
	for _, c := range cs {
		fmt.Fprintf(h, "%s\x00", c.Message())
		for _, f := range c.Files {
			fmt.Fprintf(h, "%s\x00%s\x00", f.Path, f.Status)
		}
		if c.Stats != nil {
			fmt.Fprintf(h, "stats\x00%x\x00", sha256.Sum256([]byte(c.Stats.Content)))
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
