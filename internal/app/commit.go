package app

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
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

// PlanCommit plans `aoc commit` for a day of a year: what git says changed,
// what the data dir knows about each part (runtime of exactly this code,
// solve times, wrong answers, determinism), and the refusals. Part 0 is
// the newest accepted part, else 1.
func (a *App) PlanCommit(ctx context.Context, year int, r commit.Request) (*Draft, error) {
	c, err := contract.Find(a.Config.RepoFor(year, "", a.home))
	if err != nil {
		return nil, fmt.Errorf("no solutions repo for %d: %w", year, err)
	}
	g := commit.Git{Dir: c.Dir}
	st, err := g.Status(ctx)
	if err != nil {
		return nil, err
	}
	hist, err := g.History(ctx)
	if err != nil {
		return nil, err
	}
	if r.Solution == contract.Main {
		r.Solution = ""
	}
	subs, _, _ := a.Submissions.Read(year)
	if r.Part == 0 {
		r.Part = 1
		if a.accepted(subs, year, r.Day, 2) != "" {
			r.Part = 2
		}
	}
	if r.Part != 1 && r.Part != 2 {
		return nil, fmt.Errorf("part must be 1 or 2")
	}
	if r.Solution != "" {
		if ok, err := c.HasSolution(r.Day, r.Solution); err != nil || !ok {
			return nil, fmt.Errorf("day %d has no solution %q", r.Day, r.Solution)
		}
	}

	f := commit.Facts{Year: year, Runner: version.Runner(), Changes: st.Changes, Busy: st.Busy, Unmerged: st.Unmerged, Parts: map[int]commit.Part{}}
	f.Areas = commit.Classify(c, st.Changes)
	if page, ok, err := a.Cache().Cached("puzzle", year, r.Day); err == nil && ok {
		f.Title = puzzle.Parse(page.BodyBytes).Title
	}
	hash := repofiles.ContractDayHash(c, r.Day)
	recs, _, _ := a.Runs.Read(year, r.Day)
	benches, _ := bench.ReadLocal(a.DataDir(), year, r.Day)
	var start *solvetime.Record
	if s, ok, err := solvetime.Read(a.DataDir(), year, r.Day); err == nil && ok {
		start = &s
	}
	stars := solvetime.Stars(subs, year, r.Day, start)
	for p := 1; p <= 2; p++ {
		pf := commit.Part{Part: p, Solution: r.Solution}
		accepted := a.accepted(subs, year, r.Day, p)
		pf.Accepted = accepted != ""
		pf.Runtime = runtimeOf(recs, benches, a.Inputs, year, r.Day, p, r.Solution, hash)
		if before, l, ok := commit.LastRuntime(hist, r.Day, p, r.Solution); ok {
			pf.Before, pf.BeforeCommit = &before, l.Hash
		}
		if l, ok := commit.Committed(hist, r.Day, p); ok {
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
			if s.Day == r.Day && s.Part == p && s.Outcome == submissions.Wrong {
				pf.Wrong++
			}
		}
		if set, err := c.Settings(r.Day, p, contract.Main); err == nil {
			pf.Language = set.Executor
		}
		if r.Solution != "" {
			if set, err := c.Settings(r.Day, p, r.Solution); err == nil {
				pf.Language = set.Executor
			}
		}
		if pf.Accepted {
			pf.CodeRun = codeRun(recs, p, r.Solution, accepted, hash)
		}
		pf.Differs = differs(recs, benches, p, r.Solution, hash)
		f.Parts[p] = pf
	}

	plan := commit.Build(f, r)
	a.scanSecrets(&plan, c.Dir, f)
	return &Draft{Plan: plan, Repo: c.Dir, git: g, st: st}, nil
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

// runtimeOf is a part's runtime of exactly the code hash: the newest
// benchmark of it on your input (not wrong, failed or timed out), else its
// fastest correct speed run on your input. nil: neither exists.
func runtimeOf(recs []runs.Record, benches []bench.LocalResult, st inputs.Store, year, day, part int, solution, hash string) *commit.Runtime {
	if hash == "" {
		return nil
	}
	for i := len(benches) - 1; i >= 0; i-- {
		b := benches[i]
		if b.Part != part || b.Solution != solution || !b.Personal || b.Code != hash || len(b.WallNS) == 0 ||
			(b.Verdict != runs.Correct && b.Verdict != runs.Unverified) {
			continue
		}
		rt := &commit.Runtime{NS: team.Median(b.WallNS), Method: commit.MethodBenchmark, Samples: len(b.WallNS), Gate: commit.GateNon, PeakRSS: b.PeakRSS}
		if b.Bench == commit.GateCanonical {
			rt.Gate = commit.GateCanonical
		}
		return rt
	}
	var best *commit.Runtime
	answers := map[string]inputs.Answers{}
	for i, r := range recs {
		if !r.Personal || r.Part != part || r.Solution != solution || r.Code != hash || r.Metrics.WallNS == nil ||
			contract.RunMode(r.Variant) != contract.ModeSpeed {
			continue
		}
		ans, ok := answers[r.Input]
		if !ok {
			if e, err := st.Find(year, day, r.Input); err == nil {
				ans = e.Answers
			}
			answers[r.Input] = ans
		}
		if runs.Rejudge(r, ans).Verdict != runs.Correct {
			continue
		}
		if best == nil || *r.Metrics.WallNS < best.NS {
			best = &commit.Runtime{NS: *r.Metrics.WallNS, Method: commit.MethodFastest, Executor: r.Mode, Run: i + 1}
			if r.Metrics.PeakRSS != nil {
				best.PeakRSS = *r.Metrics.PeakRSS
			}
		}
	}
	return best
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
	days := []int{p.Day}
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
		if found.Verbatim {
			p.Refusals = append(p.Refusals, found.String()+": inputs never go into a commit")
			continue
		}
		p.Warnings = append(p.Warnings, commit.Warning{Code: commit.WarnContainsAnswer,
			Text: found.String() + " (as a whole token; commit anyway only if it equals it by chance)"})
	}
}

// MakeCommits makes the draft's commits in order. On the first that git
// refuses it stops: the ones before stay made, that one's staging is
// undone, and git's error is returned with the commits made so far.
func (a *App) MakeCommits(ctx context.Context, d *Draft) ([]commit.Made, error) {
	if !d.Plan.Ready() {
		return nil, fmt.Errorf("the plan cannot be committed as it is")
	}
	var made []commit.Made
	for _, c := range d.Plan.Commits {
		m, err := d.git.Make(ctx, d.st, c)
		if err != nil {
			return made, err
		}
		made = append(made, m)
	}
	return made, nil
}
