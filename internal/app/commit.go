package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/besttime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Draft is a planned commit and the repo it is for: aoc commit shows the
// plan, asks, then makes it.
type Draft struct {
	Plan commit.Plan
	Repo string // the contract's directory
	git  commit.Git
	st   commit.Status
}

// repoState is what every plan reads first: the year's contract, git's
// status and history, and the submissions.
type repoState struct {
	c    *contract.Contract
	g    commit.Git
	st   commit.Status
	hist []commit.Logged
	subs []submissions.Record
	// stats is the year's README.md (relative to the contract's directory)
	// when only its stats section changed, else "" (commit.Facts.Stats);
	// readme is its path whatever changed ("" outside the contract's
	// directory).
	stats, readme string
}

func (a *App) repoState(ctx context.Context, year int) (*repoState, error) {
	c, err := contract.Find(a.Config.RepoFor(year, "", a.home))
	if err != nil {
		return nil, fmt.Errorf("no solutions repo for %d: %w", year, err)
	}
	g := commit.Git{Dir: c.Dir, Env: a.gitEnv()}
	st, err := g.Status(ctx)
	if err != nil {
		return nil, err
	}
	hist, err := g.History(ctx)
	if err != nil {
		return nil, err
	}
	subs, _, _ := a.Submissions.Read(year)
	rs := &repoState{c: c, g: g, st: st, hist: hist, subs: subs}
	// The README UpdateReadme writes, when it is inside the contract's
	// directory.
	if readme, err := filepath.Abs(filepath.Join(a.Config.RepoFor(year, "", a.home), "README.md")); err == nil {
		if rel, err := filepath.Rel(c.Dir, readme); err == nil && filepath.IsLocal(rel) {
			rs.readme = filepath.ToSlash(rel)
			rs.stats = g.StatsReadme(ctx, st, rs.readme)
		}
	}
	return rs, nil
}

// facts are the repo's facts, without any day's.
func (rs *repoState) facts(year int) commit.Facts {
	f := commit.Facts{Year: year, Runner: version.Runner(), Changes: rs.st.Changes, Busy: rs.st.Busy, Unmerged: rs.st.Unmerged, Unborn: !rs.st.Born, Parts: map[int]commit.Part{}, Stats: rs.stats}
	f.Areas = commit.Classify(rs.c, rs.st.Changes)
	return f
}

// PlanCommit plans `aoc commit` for a day of a year: what git says changed,
// what the data dir knows about each part (runtime of exactly this code,
// solve times, wrong answers, determinism), and the refusals. Part 0 is
// the newest accepted part, else 1.
func (a *App) PlanCommit(ctx context.Context, year int, r commit.Request) (*Draft, error) {
	rs, err := a.repoState(ctx, year)
	if err != nil {
		return nil, err
	}
	if r.Solution == contract.Main {
		r.Solution = ""
	}
	if r.Part == 0 {
		r.Part = 1
		if a.accepted(rs.subs, year, r.Day, 2) != "" {
			r.Part = 2
		}
	}
	if r.Part != 1 && r.Part != 2 {
		return nil, fmt.Errorf("part must be 1 or 2")
	}
	if r.Solution != "" {
		if ok, err := rs.c.HasSolution(r.Day, r.Solution); err != nil || !ok {
			return nil, fmt.Errorf("day %d has no solution %q", r.Day, r.Solution)
		}
	}
	f := rs.facts(year)
	if r.Day > 0 {
		d := a.dayFacts(rs, year, r.Day, r.Solution)
		f.Title, f.Parts = d.Title, d.Parts
	}
	plan := commit.Build(f, r)
	a.statsPerCommit(ctx, rs, year, f, &plan, r.Exclude)
	a.staleOffer(year, f, &plan)
	a.scanSecrets(&plan, rs.c.Dir, f)
	return &Draft{Plan: plan, Repo: rs.c.Dir, git: rs.g, st: rs.st}, nil
}

// PlanCatchUp plans `aoc commit -all`: a solution commit for every day
// with an accepted part that git history has no solution commit of, the
// initial skeleton first in a repo without commits (commit.CatchUp).
func (a *App) PlanCatchUp(ctx context.Context, year int, r commit.Request) (*Draft, error) {
	rs, err := a.repoState(ctx, year)
	if err != nil {
		return nil, err
	}
	if r.Solution == contract.Main {
		r.Solution = ""
	}
	f := rs.facts(year)
	var days []commit.DayFacts
	for d := 1; d <= a.Calendar.DaysIn(year); d++ {
		pending := false
		for p := 1; p <= 2; p++ {
			if _, ok := commit.Committed(rs.hist, d, p); !ok && a.accepted(rs.subs, year, d, p) != "" {
				pending = true
			}
		}
		if pending {
			days = append(days, a.dayFacts(rs, year, d, r.Solution))
		}
	}
	plan := commit.CatchUp(f, days, r)
	a.statsPerCommit(ctx, rs, year, f, &plan, r.Exclude)
	a.scanSecrets(&plan, rs.c.Dir, f)
	return &Draft{Plan: plan, Repo: rs.c.Dir, git: rs.g, st: rs.st}, nil
}

// CommitStatus is the year's commit state per day, read from git (nothing
// is stored), and whether the repo has no commits yet.
func (a *App) CommitStatus(ctx context.Context, year int) ([]commit.DayStatus, bool, error) {
	rs, err := a.repoState(ctx, year)
	if err != nil {
		return nil, false, err
	}
	return commit.Statuses(rs.c, rs.hist, rs.st.Changes, a.Calendar.DaysIn(year)), !rs.st.Born, nil
}

// dayFacts are what the data dir knows of a day for its commit: the title
// and, per part, the runtime of exactly this code, the solve times, the
// wrong answers, determinism, and its commits in git history.
func (a *App) dayFacts(rs *repoState, year, day int, solution string) commit.DayFacts {
	c, hist, subs := rs.c, rs.hist, rs.subs
	out := commit.DayFacts{Day: day, Parts: map[int]commit.Part{}}
	if page, ok, err := a.Cache().Cached("puzzle", year, day); err == nil && ok {
		out.Title = puzzle.Parse(page.BodyBytes).Title
	}
	hash := repofiles.ContractDayHash(c, day)
	recs, _, _ := a.Runs.Read(year, day)
	benches, _ := bench.ReadLocal(a.DataDir(), year, day)
	var start *solvetime.Record
	if s, ok, err := solvetime.Read(a.DataDir(), year, day); err == nil && ok {
		start = &s
	}
	stars := solvetime.Stars(subs, year, day, start)
	for p := 1; p <= 2; p++ {
		pf := commit.Part{Part: p, Solution: solution}
		accepted := a.accepted(subs, year, day, p)
		pf.Accepted = accepted != ""
		pf.Runtime = runtimeOf(recs, benches, a.Inputs, year, day, p, solution, hash)
		timing := ""
		if pf.Runtime != nil {
			timing = pf.Runtime.Timing
		}
		if before, l, ok := commit.LastRuntime(hist, day, p, solution, timing); ok {
			pf.Before, pf.BeforeCommit, pf.BeforeMethod = &before, l.Hash, commit.RuntimeMethod(l, day, p)
		}
		if l, ok := commit.Committed(hist, day, p); ok {
			pf.Committed = l.Hash
		}
		// Solve times to the second, AoC's own resolution: the star's
		// moment is when its response arrived, and the nanoseconds of that
		// say nothing about the solving.
		for _, s := range stars {
			if s.Part == p {
				official := s.Official.Truncate(time.Second)
				pf.Official = &official
				if s.Yours != nil {
					yours := s.Yours.Truncate(time.Second)
					pf.Yours = &yours
				}
			}
		}
		for _, s := range subs {
			if s.Day == day && s.Part == p && s.Outcome == submissions.Wrong {
				pf.Wrong++
			}
		}
		if set, err := c.Settings(day, p, contract.Main); err == nil {
			pf.Language = set.Executor
		}
		if solution != "" {
			if set, err := c.Settings(day, p, solution); err == nil {
				pf.Language = set.Executor
			}
		}
		if pf.Accepted {
			pf.CodeRun = codeRun(recs, p, solution, accepted, hash)
		}
		pf.Differs = differs(recs, benches, p, solution, hash)
		out.Parts[p] = pf
	}
	return out
}

// accepted is a part's accepted answer ("" none): the input store's
// (submitted, shown on the page, imported), else the submissions log's.
func (a *App) accepted(subs []submissions.Record, year, day, part int) string {
	if v, ok := a.Inputs.Solved(year, day, part); ok {
		return v
	}
	for _, s := range subs {
		if s.Day == day && s.Part == part && s.Outcome == submissions.Accepted {
			return s.Answer
		}
	}
	return ""
}

// runtimeOf is a part's runtime of exactly the code hash, by the rule
// every view follows (besttime.Part): its newest deterministic benchmark
// on your input (non-canonical ones count, with their gate), else its
// fastest correct speed run on your input. nil: neither exists.
func runtimeOf(recs []runs.Record, benches []bench.LocalResult, st inputs.Store, year, day, part int, solution, hash string) *commit.Runtime {
	b := besttime.Part(recs, benches, st, year, day, part, solution, hash)
	if b == nil {
		return nil
	}
	rt := &commit.Runtime{NS: b.NS, PeakRSS: b.PeakRSS}
	if b.Timing == runs.TimingHarness {
		rt.Timing = commit.TimingHarness
	}
	if b.Source == besttime.Bench {
		rt.Method, rt.Samples, rt.Gate = commit.MethodBenchmark, b.Samples, commit.GateNon
		if b.Canonical {
			rt.Gate = commit.GateCanonical
		}
		return rt
	}
	rt.Method, rt.Executor, rt.Run = commit.MethodFastest, b.Executor, b.Run
	return rt
}

// codeRun is why the current code is not known to give the accepted answer
// ("" when one of its runs on your input printed it).
func codeRun(recs []runs.Record, part int, solution, accepted, hash string) string {
	last := 0
	for i, r := range recs {
		if !r.Personal || r.Part != part || r.Solution != solution || r.Answer != accepted || r.Code == "" {
			continue
		}
		if r.Code == hash {
			return ""
		}
		last = i + 1
	}
	if last > 0 {
		return fmt.Sprintf("the code changed since run #%d gave the accepted answer", last)
	}
	return "no run of this code gave the accepted answer"
}

// differs is the current code's disagreement on your input for a part
// (runs and benchmarks), as the submit warning words it.
func differs(recs []runs.Record, benches []bench.LocalResult, part int, solution, hash string) string {
	var personal []runs.Sighting
	for _, s := range append(runs.Sightings(recs), bench.Sightings(benches)...) {
		if s.Personal {
			personal = append(personal, s)
		}
	}
	for g, d := range runs.Disagreements(personal) {
		if g.Code == hash && g.Part == part && g.Solution == solution {
			return d.Text(", ")
		}
	}
	return ""
}

// scanSecrets looks in every file the plan would commit for your input and
// accepted answers of each day it touches: your input found verbatim (a
// long one) refuses the plan; an answer, or a short input, found as a token
// is the contains_answer warning, since that can be chance (a constant
// equal to the answer). Either names the file, the line and what it found,
// never the value.
func (a *App) scanSecrets(p *commit.Plan, dir string, f commit.Facts) {
	var days []int
	if p.Day > 0 {
		days = append(days, p.Day)
	}
	var paths []string
	for _, c := range p.Commits {
		for _, file := range c.Files {
			if file.Status == "deleted" {
				continue
			}
			paths = append(paths, file.Path)
			if d := f.Areas[file.Path].Day; d > 0 && !slices.Contains(days, d) {
				days = append(days, d)
			}
		}
	}
	if len(paths) == 0 {
		return
	}
	var secrets []commit.Secret
	for _, d := range days {
		e, ok, _ := a.Inputs.Personal(p.Year, d)
		if !ok {
			continue
		}
		if b, err := os.ReadFile(e.InputPath()); err == nil {
			secrets = append(secrets, commit.Secret{Kind: fmt.Sprintf("your input for day %d", d), Value: b})
		}
		for part := 1; part <= 2; part++ {
			if x := e.Answers.Part(part); x != nil && x.Proven() {
				secrets = append(secrets, commit.Secret{Kind: fmt.Sprintf("your accepted answer to day %d part %d", d, part), Value: []byte(x.Value)})
			}
		}
	}
	for _, found := range commit.Scan(dir, paths, secrets) {
		// The stats README is HEAD's outside aoc's table, and the table is
		// times, stars and puzzle links: a token there that equals an
		// answer is chance. A verbatim input still refuses.
		if (found.File == f.Stats || statsCarried(*p, found.File)) && !found.Verbatim {
			continue
		}
		if found.Verbatim {
			p.Refusals = append(p.Refusals, found.String()+": inputs never go into a commit")
			continue
		}
		p.Warnings = append(p.Warnings, commit.Warning{Code: commit.WarnContainsAnswer,
			Text: found.String() + " (as a whole token; commit anyway only if it equals it by chance)"})
	}
}

// statsCarried: a commit of the plan carries file as its stats README.
func statsCarried(p commit.Plan, file string) bool {
	for _, c := range p.Commits {
		if c.Stats != nil && c.Stats.Path == file {
			return true
		}
	}
	return false
}

// MakeCommits makes the draft's commits in order. On the first that git
// refuses it stops: the ones before stay made, that one's staging is
// undone, and git's error is returned with the commits made so far. A
// commit that carries the stats README writes its README into the working
// tree to commit it; afterwards the working tree's README is as it was,
// with the table of the last commit that carried one.
func (a *App) MakeCommits(ctx context.Context, d *Draft) (made []commit.Made, err error) {
	if !d.Plan.Ready() {
		return nil, fmt.Errorf("the plan cannot be committed as it is")
	}
	readme := ""
	for _, c := range d.Plan.Commits {
		if c.Stats != nil {
			readme = filepath.Join(d.Repo, filepath.FromSlash(c.Stats.Path))
		}
	}
	if readme != "" {
		orig, rerr := os.ReadFile(readme)
		table := ""
		defer func() {
			if werr := restoreReadme(readme, orig, rerr == nil, table); werr != nil && err == nil {
				err = fmt.Errorf("putting the README back: %w", werr)
			}
		}()
		for _, c := range d.Plan.Commits {
			m, err := d.git.Make(ctx, d.st, c)
			if err != nil {
				return made, err
			}
			made = append(made, m)
			if c.Stats != nil {
				table = c.Stats.Table
			}
		}
		return made, nil
	}
	for _, c := range d.Plan.Commits {
		m, err := d.git.Make(ctx, d.st, c)
		if err != nil {
			return made, err
		}
		made = append(made, m)
	}
	return made, nil
}

// gitEnv is git's environment for commits: the profile's agent socket, when
// one is set, as SSH_AUTH_SOCK, so a signed commit asks the same agent the
// cookie does. The daemon runs under systemd, whose SSH_AUTH_SOCK is often
// another agent (GNOME keyring) without the signing key. nil: as is.
func (a *App) gitEnv() []string {
	sock := a.Config.Profile.Secret.AgentSocket
	if sock == "" {
		return nil
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "SSH_AUTH_SOCK=") })
	return append(env, "SSH_AUTH_SOCK="+sock)
}
