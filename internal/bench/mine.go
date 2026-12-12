package bench

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// Mine is a benchmark of the person's own code: the working tree as it is
// when the job starts, measured by the same protocol as the team's.
type Mine struct {
	Repo      string   `json:"repo" doc:"the solutions repo (absolute path)"`
	Parts     []int    `json:"parts,omitempty" doc:"parts (empty: both)"`
	Solutions []string `json:"solutions,omitempty" doc:"solutions (empty: main; [\"all\"]: every declared one)"`
	NoTeam    bool     `json:"no_team,omitempty" doc:"keep the results local even when they could go to the team"`
	// Code tells requests apart (Queue.Request): the job measures the
	// tree as it is when it starts, whatever this says.
	Code string `json:"code,omitempty" doc:"hash of the day's code when the benchmark was requested: an equal request for the same code is not queued again (absent: older jobs)"`
	// Only and Redo come from aoc bench -stale: a job over several days
	// that measures exactly these parts and solutions per day (every real
	// input; the cache skips the ones measured for the code already), and
	// measures these entries again even when they have a result.
	Only []Target `json:"only,omitempty" doc:"exactly these day, part and solution combinations (aoc bench -stale; absent: Parts × Solutions for every day)"`
	Redo []Redo   `json:"redo,omitempty" doc:"entries measured again even when a result with their key exists (aoc bench -stale -older: measured by an older method)"`
}

// Target is one day, part and solution of a stale re-bench (Mine.Only).
type Target struct {
	Day      int    `json:"day" doc:"puzzle day"`
	Part     int    `json:"part" doc:"1 or 2"`
	Solution string `json:"solution,omitempty" doc:"solution name (absent: main)"`
	// Shared: stale because shared code changed; a failure now is reported
	// as one that came with that change.
	Shared bool `json:"shared,omitempty" doc:"stale because shared code changed since its benchmark: a failure is reported as caused by that change"`
	// Anyway: not stale but not current either (aoc bench -stale -all):
	// benchmarked on request; a failure is an ordinary one.
	Anyway bool `json:"anyway,omitempty" doc:"not current and left out of the stale re-bench, benchmarked anyway on request (aoc bench -stale -all)"`
}

// Redo is one entry a stale re-bench measures again (Mine.Redo).
type Redo struct {
	Day      int    `json:"day" doc:"puzzle day"`
	Part     int    `json:"part" doc:"1 or 2"`
	Solution string `json:"solution,omitempty" doc:"solution name (absent: main)"`
	Input    string `json:"input" doc:"input id"`
}

// pairs are the solutions and parts a job measures for a day: Only's for
// that day, else every solution in sols with every part.
func (m *Mine) pairs(day int, sols []string, parts []int) []Target {
	var out []Target
	if len(m.Only) > 0 {
		for _, t := range m.Only {
			if t.Day == day {
				t.Solution = normSol(t.Solution)
				out = append(out, t)
			}
		}
		return out
	}
	for _, sol := range sols {
		for _, part := range parts {
			out = append(out, Target{Day: day, Part: part, Solution: sol})
		}
	}
	return out
}

// redo reports whether an entry is to be measured again (Redo).
func (m *Mine) redo(day, part int, sol, input string) bool {
	for _, r := range m.Redo {
		if r.Day == day && r.Part == part && normSol(r.Solution) == normSol(sol) && r.Input == input {
			return true
		}
	}
	return false
}

func normSol(s string) string {
	if s == "" {
		return contract.Main
	}
	return s
}

// MineLimit is the time limit for one run of your own code without a team
// (a team's time_limit applies when there is one).
const MineLimit = time.Minute

// MineMember is the handle results are recorded under before they are
// matched to a team member.
const MineMember = "you"

// doMine runs a benchmark of the person's own working tree. Results always
// go to the local log; they also go to the team when a team is set up, the
// repo is a member's, the tree is clean and HEAD is pushed.
func (e *Engine) doMine(ctx context.Context, j Job) (Summary, error) {
	m := j.Mine
	sum := Summary{Verdicts: map[string]int{}}
	okGate, why := e.Machine.Gate()
	sum.Bench = "canonical"
	if !okGate {
		sum.Bench = "non-canonical: " + why
	}
	commit, dirty := e.gitState(ctx, m.Repo)
	snap, tree, files, err := snapshot(m.Repo)
	if err != nil {
		return sum, fmt.Errorf("copying the working tree: %w", err)
	}
	defer os.RemoveAll(snap)
	c, err := contract.Load(snap)
	if err != nil {
		return sum, fmt.Errorf("contract: %w", err)
	}
	code := commit
	if dirty || commit == "" {
		code = "tree:" + tree
	}

	// The team: its time limit, and whether results may go there.
	limit, member, teamWhy := MineLimit, team.Member{}, ""
	if e.Stats == nil || e.Stats.URL == "" {
		teamWhy = "no team"
	} else if _, err := e.Stats.Sync(ctx); err != nil {
		teamWhy = "stats repo: " + err.Error()
	} else if f, err := team.ReadFile(e.Stats.Dir()); err != nil {
		teamWhy = "stats repo: team.toml: " + err.Error()
	} else {
		limit = f.Limit(j.Year)
		member, teamWhy = e.teamMember(ctx, m.Repo, f, commit, dirty)
	}
	if m.NoTeam && teamWhy == "" {
		teamWhy = "kept local (-no-team)"
	}

	units, err := e.planMine(j, c, snap, code, commit, &sum)
	if err != nil {
		return sum, err
	}
	var all []*entry
	for _, u := range units {
		all = append(all, u.entries...)
	}
	sum.Ran = len(all)
	if len(all) == 0 {
		if sum.Cached > 0 {
			e.logf("nothing to run: this exact code was measured already (%s); -force (B on the dashboard) measures it again\n",
				sum.Reused.Local().Format("Jan 2 15:04"))
		}
		return sum, nil
	}
	e.logf("%d entries to run (%d already measured)\n", len(all), sum.Cached)
	if err := e.build(ctx, units); err != nil {
		return sum, err
	}
	if err := e.measure(ctx, units, limit); err != nil {
		return sum, err
	}
	for _, en := range all {
		sum.Verdicts[en.verdict]++
	}
	sum.Broken = broken(m, all)

	if teamWhy == "" {
		for _, en := range all {
			en.member = member
		}
		var perr error
		sum.Commit, sum.Pushed, perr = e.publish(ctx, j, all, sum.Bench)
		if perr != nil {
			teamWhy = perr.Error()
		}
	}
	if teamWhy != "" {
		sum.Skipped = append(sum.Skipped, "team: "+teamWhy)
	}
	now := e.Clock.Now().UTC()
	for _, en := range all {
		sol := en.solution
		if sol == contract.Main {
			sol = ""
		}
		r := LocalResult{
			At: now, Job: j.ID, Year: j.Year, Day: en.day, Part: en.part, Solution: sol, Input: en.input.ID,
			Personal: en.input.Answers.Personal, Commit: commit, Dirty: dirty, Tree: tree,
			Executor: en.plan.Executor, ExecutorVersion: en.exeVer, Recipe: en.recipe, VMProfile: e.Profile, Machine: e.MachineID,
			Bench: sum.Bench, Verdict: en.verdict, Reason: en.reason, WallNS: en.walls, PeakRSS: en.peak,
			Measurement: runs.Measurement(en.timing()), Warmups: e.Warmups, Protocol: Protocol, Key: en.key, Team: sum.Commit,
			Code: dayCode(c, en.day, files), OwnCode: ownCode(c, en.day, files), Answers: en.answers,
		}
		r.Timing, r.TimingNote = en.recordedTiming()
		if r.Timing == runs.TimingHarness {
			r.SolveNS = en.solves
		}
		if err := appendLocal(e.LocalRoot, r); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

// planMine lists the entries of a Mine job: every input of the day (yours,
// and any others stored), each requested part and solution.
func (e *Engine) planMine(j Job, c *contract.Contract, dir, code, commit string, sum *Summary) ([]*unit, error) {
	if len(j.Days) == 0 {
		return nil, errors.New("which day?")
	}
	parts := j.Mine.Parts
	if len(parts) == 0 {
		parts = []int{1, 2}
	}
	me := team.Member{Handle: MineMember}
	var units []*unit
	for _, day := range j.Days {
		sols := j.Mine.Solutions
		if len(sols) == 1 && sols[0] == "all" {
			all, err := c.Solutions(day)
			if err != nil {
				return nil, err
			}
			sols = all
		}
		if len(sols) == 0 {
			sols = []string{contract.Main}
		}
		done := map[string]time.Time{} // key -> when its newest result was measured
		old, err := ReadLocal(e.LocalRoot, j.Year, day)
		if err != nil {
			return nil, err
		}
		for _, r := range old {
			if r.At.After(done[r.Key]) {
				done[r.Key] = r.At
			}
		}
		ins, errs := e.Inputs.List(j.Year, day)
		if len(errs) > 0 {
			e.logf("inputs %d day %d: %v\n", j.Year, day, errs[0])
		}
		byBuild := map[string]*unit{}
		for _, pair := range j.Mine.pairs(day, sols, parts) {
			sol, part := pair.Solution, pair.Part
			// Benchmarks measure the code as it would be submitted: always
			// speed, whatever mode runs are in, so no debug or drawing
			// code is timed.
			plan, perr := c.Resolve(day, part, sol, e.Machine.GuestInput(), contract.ModeSpeed)
			var hp harness.Applied
			if perr == nil {
				hp = e.withHarness(c, plan, day, part, sol)
				plan = hp.Plan
			}
			timing := runs.TimingProcess
			if hp.Active {
				timing = runs.TimingHarness
			}
			exeVer := ""
			if perr == nil {
				exeVer = e.Machine.Version(plan.Executor)
			}
			for _, in := range ins {
				if in.Answers.Kind != inputs.KindInput {
					continue
				}
				sum.Entries++
				en := &entry{member: me, day: day, part: part, solution: sol, input: in, expected: in.Answers, plan: plan,
					exeVer: exeVer, recipe: recipeOf(e.Machine, plan.Executor), commit: commit,
					key:     Key(code, exeVer, in.ID, part, e.Profile, runs.Measurement(timing), sol),
					harness: hp.Active, timingNote: hp.Note}
				if at, ok := done[en.key]; ok && !j.Force && !j.Mine.redo(day, part, sol, in.ID) {
					sum.Cached++
					if at.After(sum.Reused) {
						sum.Reused = at
					}
					continue
				}
				switch {
				case perr != nil:
					en.verdict, en.reason = runs.Failed, perr.Error()
				case !e.Machine.Supports(plan.Executor):
					en.verdict, en.reason = runs.Failed, "no executor for "+safeName(plan.Executor)
				default:
					en.live = true
				}
				bk := "\x00" + plan.BuildKey + "\x00" + plan.Executor
				if !en.live {
					bk = fmt.Sprintf("failed-%d-%d-%s", day, part, sol)
				}
				u := byBuild[bk]
				if u == nil {
					u = &unit{member: me, dir: dir, plan: plan, harness: hp.Active, aux: hp.Aux}
					byBuild[bk] = u
					units = append(units, u)
				}
				u.entries = append(u.entries, en)
			}
		}
		if len(ins) == 0 {
			sum.Skipped = append(sum.Skipped, fmt.Sprintf("day %d: no input stored", day))
		}
	}
	return units, nil
}

func (e *Engine) git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = e.GitEnv
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// gitState is the repo's HEAD ("" outside git) and whether the files the VM
// gets differ from it.
func (e *Engine) gitState(ctx context.Context, dir string) (string, bool) {
	head, err := e.git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", true
	}
	st, err := e.git(ctx, dir, "status", "--porcelain")
	return head, err != nil || st != ""
}

// teamMember finds the member whose repo is this repo's origin, and says why
// results cannot go to the team ("" when they can).
func (e *Engine) teamMember(ctx context.Context, dir string, f team.File, commit string, dirty bool) (team.Member, string) {
	origin, err := e.git(ctx, dir, "remote", "get-url", "origin")
	if err != nil || origin == "" {
		return team.Member{}, "the repo has no origin remote to match a member's repo"
	}
	var me *team.Member
	for i, m := range f.Members {
		if m.Repo != "" && SameRepo(m.Repo, origin) {
			me = &f.Members[i]
		}
	}
	switch {
	case me == nil:
		return team.Member{}, "no member in team.toml has this repo (" + origin + ")"
	case commit == "":
		return *me, "not a git repo"
	case dirty:
		return *me, "uncommitted changes; commit and push to share the result"
	}
	if out, err := e.git(ctx, dir, "branch", "-r", "--contains", commit); err != nil || out == "" {
		return *me, "HEAD is not pushed; push to share the result"
	}
	return *me, ""
}

// SameRepo compares two git remote URLs by host and path, so the SSH and
// HTTPS forms of one repo match.
func SameRepo(a, b string) bool { return repoID(a) == repoID(b) }

func repoID(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	scheme := false
	if i := strings.Index(u, "://"); i >= 0 {
		u, scheme = u[i+3:], true
	}
	host, path, ok := strings.Cut(u, "/")
	if !scheme { // scp form: [user@]host:path
		if h, p, found := strings.Cut(u, ":"); found && !strings.Contains(h, "/") {
			host, path, ok = h, p, true
		}
	}
	if !ok {
		return strings.TrimSuffix(u, ".git")
	}
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	if scheme {
		host, _, _ = strings.Cut(host, ":") // a port
	}
	return host + "/" + strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}

// snapshot copies the files a VM gets from dir (vm.RepoTar) into a fresh
// temporary directory, so edits during the benchmark change nothing, and
// returns it with a hash of the files and each file's sum (for dayCode).
func snapshot(dir string) (string, string, []repofiles.Sum, error) {
	b, err := vm.RepoTar(dir)
	if err != nil {
		return "", "", nil, err
	}
	tmp, err := os.MkdirTemp("", "aoc-bench-mine-")
	if err != nil {
		return "", "", nil, err
	}
	var files []repofiles.Sum
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			os.RemoveAll(tmp)
			return "", "", nil, err
		}
		name := filepath.Clean(h.Name)
		if !filepath.IsLocal(name) {
			continue
		}
		p := filepath.Join(tmp, name)
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(p, 0o755)
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				os.RemoveAll(tmp)
				return "", "", nil, err
			}
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, data, os.FileMode(h.Mode)&0o755|0o600); err != nil {
				os.RemoveAll(tmp)
				return "", "", nil, err
			}
			files = append(files, repofiles.Sum{Name: filepath.ToSlash(name), Sum: sha256.Sum256(data), Mode: os.FileMode(h.Mode) & 0o111})
		case tar.TypeSymlink:
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.Symlink(h.Linkname, p)
			files = append(files, repofiles.Sum{Name: filepath.ToSlash(name), Sum: sha256.Sum256([]byte("link:" + h.Linkname))})
		}
	}
	return tmp, repofiles.HashSums(files), files, nil
}

// dayCode is the hash runs record as their code (repofiles.DayHash) for
// the snapshot's files, from the sums the tar gave: a benchmark and a run
// of the same code get the same hash, so their answers can be compared.
func dayCode(c *contract.Contract, day int, files []repofiles.Sum) string {
	names := make([]string, len(files))
	byName := map[string]repofiles.Sum{}
	for i, f := range files {
		names[i] = f.Name
		byName[f.Name] = f
	}
	var keep []repofiles.Sum
	for _, n := range repofiles.DayScope(c, day, names) {
		keep = append(keep, byName[n])
	}
	return repofiles.HashSums(keep)
}

// ownCode is the hash of the day's own directories (repofiles.OwnScope) for
// the snapshot's files, the way dayCode hashes the whole day.
func ownCode(c *contract.Contract, day int, files []repofiles.Sum) string {
	names := make([]string, len(files))
	byName := map[string]repofiles.Sum{}
	for i, f := range files {
		names[i] = f.Name
		byName[f.Name] = f
	}
	var keep []repofiles.Sum
	for _, n := range repofiles.OwnScope(c, day, names) {
		keep = append(keep, byName[n])
	}
	return repofiles.HashSums(keep)
}

// broken lists the entries of a stale re-bench that failed after a
// shared-code change (Target.Shared), one line per part and solution:
// "d04 p2: build failed (exit 1) after a shared-code change". The change
// is what the re-bench is for, so these are not ordinary failures.
func broken(m *Mine, all []*entry) []string {
	var out []string
	seen := map[string]bool{}
	for _, en := range all {
		shared := false
		for _, t := range m.Only {
			if t.Day == en.day && t.Part == en.part && normSol(t.Solution) == en.solution && t.Shared {
				shared = true
			}
		}
		if !shared || en.verdict == runs.Correct || en.verdict == runs.Unverified {
			continue
		}
		what := en.reason
		switch {
		case en.verdict == runs.Wrong:
			what = "wrong answer"
		case en.verdict == runs.TimedOut && what == "":
			what = "timed out"
		case what == "":
			what = en.verdict
		}
		name := fmt.Sprintf("d%02d p%d", en.day, en.part)
		if en.solution != contract.Main {
			name += " (" + en.solution + ")"
		}
		line := name + ": " + what + " after a shared-code change"
		if !seen[name] {
			seen[name] = true
			out = append(out, line)
		}
	}
	return out
}
