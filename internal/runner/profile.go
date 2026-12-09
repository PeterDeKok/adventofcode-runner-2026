package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

// ProfileRequest is one `aoc profile`: one part, one solution, one input.
type ProfileRequest struct {
	Year, Day, Part int
	Solution        string // "" or "main": the day's main solution
	RepoDir         string
	// Input is "" or "mine" for the personal input, else a stored input's
	// ID prefix (a sample or someone's input).
	Input string
	// Samples is the CPU sample target (harness.DefaultSamples when 0).
	Samples int
}

// ProfileResult is one profile run: its record, its report (nil when it
// failed) and its files directory.
type ProfileResult struct {
	Record runs.Record
	Report *profile.Report
	Dir    string
}

// ProfileOutcome is what `aoc profile` did.
type ProfileOutcome struct {
	Contract *contract.Contract
	Warnings []string
	// Head is the profile of the HEAD snapshot made as the baseline in the
	// same invocation (nil when none was needed or possible).
	Head *ProfileResult
	Run  ProfileResult
}

// ErrNoProfiler means the executor declares no profiler (executors.toml
// profilers).
var ErrNoProfiler = errors.New("profiling is not supported")

// profileJob makes a batch's runs profile runs.
type profileJob struct {
	opts     harness.ProfileOptions
	baseline profile.Baseline
	baseDir  string
	header   profile.Header
	of       string // "head" for the HEAD snapshot
	repo     string // the record's repo, when the batch runs a snapshot
	result   *ProfileResult
}

func (j *profileJob) stamp(rec *runs.Record) {
	if j.repo != "" {
		rec.Repo, rec.Dirty = j.repo, false
	}
}

// finish turns what the run collected into the report (package profile)
// and records its facts.
func (j *profileJob) finish(b *batch, rec *runs.Record, dir string) {
	j.result.Dir = dir
	if dir == "" {
		return
	}
	src := &profile.Source{PkgDir: filepath.Join(b.c.Dir, b.c.SolutionDir(b.req.Day, b.req.Solution))}
	src.ModRoot, src.Module = profile.FindModule(src.PkgDir)
	r, err := profile.Process(dir, profile.Options{Header: j.header, Source: src, Baseline: j.baseline, BaseDir: j.baseDir})
	if err != nil {
		rec.Verdict, rec.Reason = runs.Failed, "profile: "+err.Error()
		return
	}
	j.result.Report = r
	rec.Files = len(r.Files)
	rec.Profile = &runs.ProfileInfo{Calls: r.Meta.Calls, Samples: r.Samples, Target: r.Meta.Target, MedianNS: r.Meta.MedianNS,
		Repeatable: r.Meta.Repeatable, Of: j.of, Baseline: r.Baseline.Run, BaselineKind: r.Baseline.Kind, Report: profile.ReportFile}
	if r.Diff == nil {
		rec.Profile.Baseline, rec.Profile.BaselineKind = "", ""
	}
}

// supportsProfiler: the executor's recipe declares pprof (the built-in
// table unless the runner was given another).
func (r *Runner) supportsProfiler(executorName string) bool {
	if r.Profilers != nil {
		for _, p := range r.Profilers(executorName) {
			if p == vmimage.ProfilerPprof {
				return true
			}
		}
		return false
	}
	rec, ok := vmimage.Builtin()[executorName]
	return ok && rec.HasProfiler(vmimage.ProfilerPprof)
}

// Profile runs `aoc profile`: the part's solution, as a speed build, in a
// loop with profiling on, on one input, and its report. The baseline is
// the last committed code's profile (a stored one of that code, else the
// HEAD snapshot profiled now, before the working tree), else the
// previous profile run of the part; when the working tree is HEAD there
// is no diff. Nothing is written into the repo: profiles live in the runs
// directory only.
func (r *Runner) Profile(ctx context.Context, req ProfileRequest) (ProfileOutcome, error) {
	var out ProfileOutcome
	if req.Part != 1 && req.Part != 2 {
		return out, fmt.Errorf("part must be 1 or 2")
	}
	if r.DataDir == "" || r.NoRecord {
		return out, errors.New("a profile run needs the data dir (its files go there)")
	}
	c, err := contract.Find(req.RepoDir)
	if err != nil {
		return out, err
	}
	if err := checkSolution(c, req.Day, req.Solution); err != nil {
		return out, err
	}
	out.Contract = c
	out.Warnings = LintRepo(c.Dir, r.DataDir)

	e, err := r.profileInput(req)
	if err != nil {
		return out, err
	}
	plan, err := c.Resolve(req.Day, req.Part, req.Solution, e.InputPath(), contract.ModeSpeed)
	if err != nil {
		return out, err
	}
	if !r.supportsProfiler(plan.Executor) {
		return out, fmt.Errorf("%w for executor %s", ErrNoProfiler, plan.Executor)
	}
	recs, _, err := r.Runs.Read(req.Year, req.Day)
	if err != nil {
		return out, err
	}

	commit, dirty := gitState(c.Dir)
	code := repofiles.ContractDayHash(c, req.Day)
	title := profileTitle(req, e)
	header := profile.Header{Title: title, Where: r.where()}
	job := &profileJob{header: header, opts: harness.ProfileOptions{Samples: req.Samples, Budget: r.timeoutOr() / 2}}

	// The baseline: the last committed code, else the previous profile run.
	snap, hc, why := headSnapshot(c, req.Day, req.Solution)
	if snap != "" {
		defer os.RemoveAll(snap)
	}
	short := commit
	if len(short) > 7 {
		short = short[:7]
	}
	switch {
	case hc != nil && repofiles.ContractDayHash(hc, req.Day) == code:
		job.baseline = profile.Baseline{Note: fmt.Sprintf("the working tree equals HEAD %s: no diff", short)}
	case hc != nil:
		headCode := repofiles.ContractDayHash(hc, req.Day)
		if prev, ok := latestProfile(r.DataDir, recs, req, e.ID, func(x runs.Record) bool { return x.Code == headCode }); ok {
			job.baseline = profile.Baseline{Kind: profile.BaselineCommitted, Run: prev.ID,
				Label: fmt.Sprintf("HEAD %s, its profile run of %s", short, prev.At.Local().Format("Jan 2 15:04"))}
			job.baseDir = runs.FilesDir(r.DataDir, req.Year, req.Day, prev.ID)
			break
		}
		// Profile the committed code now, as a record of its own.
		r.progress("profiling HEAD %s first (the baseline)\n", short)
		hj := &profileJob{header: profile.Header{Title: title + " · HEAD " + short, Where: header.Where}, of: "head", repo: c.Dir,
			opts:     job.opts,
			baseline: profile.Baseline{Note: "this is the baseline (HEAD) of a working-tree profile"}}
		head, err := r.profileBatch(ctx, req, hc, commit, false, headCode, hj, e)
		if err != nil {
			return out, err
		}
		out.Head = head
		if head.Report != nil {
			job.baseline = profile.Baseline{Kind: profile.BaselineCommitted, Run: head.Record.ID, Label: fmt.Sprintf("HEAD %s, profiled now", short)}
			job.baseDir = head.Dir
			break
		}
		job.baseline, job.baseDir = r.previousBaseline(recs, req, e.ID)
		job.baseline.Note = joinNote(job.baseline.Note, "profiling HEAD failed: "+head.Record.Reason)
	default:
		job.baseline, job.baseDir = r.previousBaseline(recs, req, e.ID)
		job.baseline.Note = joinNote(job.baseline.Note, why)
	}
	if job.baseDir != "" {
		job.opts.Base = map[string]string{
			profile.BaseCPU:    filepath.Join(job.baseDir, profile.CPUFile),
			profile.BaseAllocs: filepath.Join(job.baseDir, profile.AllocsFile),
		}
	}
	run, err := r.profileBatch(ctx, req, c, commit, dirty, code, job, e)
	if err != nil {
		return out, err
	}
	out.Run = *run
	return out, nil
}

func joinNote(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return b + "; " + a
}

// previousBaseline is the previous profile run of the part (same
// solution and input) that has a report.
func (r *Runner) previousBaseline(recs []runs.Record, req ProfileRequest, input string) (profile.Baseline, string) {
	prev, ok := latestProfile(r.DataDir, recs, req, input, func(runs.Record) bool { return true })
	if !ok {
		return profile.Baseline{Note: "no earlier profile run of this part"}, ""
	}
	return profile.Baseline{Kind: profile.BaselinePrevious, Run: prev.ID, Label: "its profile run of " + prev.At.Local().Format("Jan 2 15:04")},
		runs.FilesDir(r.DataDir, req.Year, req.Day, prev.ID)
}

// latestProfile is the newest profile run of the part, solution and input
// that ok accepts and whose report is still there.
func latestProfile(dataDir string, recs []runs.Record, req ProfileRequest, input string, ok func(runs.Record) bool) (runs.Record, bool) {
	sol := solutionField(req.Solution)
	for i := len(recs) - 1; i >= 0; i-- {
		x := recs[i]
		if !x.Profiled() || x.Cancelled() || x.Part != req.Part || x.Solution != sol || x.Input != input || x.Profile == nil || !ok(x) {
			continue
		}
		dir := runs.FilesDir(dataDir, x.Year, x.Day, x.ID)
		if _, err := os.Stat(filepath.Join(dir, profile.JSONFile)); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, profile.CPUFile)); err != nil {
			continue
		}
		return x, true
	}
	return runs.Record{}, false
}

// profileBatch runs one profile run of c (the repo, or a snapshot) and
// records it.
func (r *Runner) profileBatch(ctx context.Context, req ProfileRequest, c *contract.Contract, commit string, dirty bool, code string, job *profileJob, e inputs.Entry) (*ProfileResult, error) {
	res := &ProfileResult{}
	job.result = res
	b := &batch{r: r, req: Request{Year: req.Year, Day: req.Day, Part: req.Part, Solution: req.Solution, RepoDir: c.Dir, Mode: contract.ModeSpeed},
		c: c, commit: commit, dirty: dirty, code: code, built: map[string]*executor.Result{}, prof: job}
	defer b.harness.Close()
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	rec := b.run(ctx, e)
	if ctx.Err() != nil {
		return nil, r.cancelled(ctx, rec)
	}
	if err := r.Runs.Append(rec); err != nil {
		return nil, err
	}
	r.recorded(rec)
	res.Record = rec
	return res, nil
}

func (r *Runner) timeoutOr() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return 10 * time.Minute
}

// where labels the environment: never a benchmark.
func (r *Runner) where() string {
	switch r.Exec.Name() {
	case "native":
		return "this machine (native), not a benchmark"
	case "vm-dev":
		return "dev VM, not a benchmark"
	}
	return r.Exec.Name() + ", not a benchmark"
}

func profileTitle(req ProfileRequest, e inputs.Entry) string {
	sol := req.Solution
	if sol == "" {
		sol = contract.Main
	}
	in := "your input"
	switch {
	case e.Answers.Kind == inputs.KindSample:
		in = "sample " + e.Short()
	case !e.Answers.Personal:
		in = "input " + e.Short()
	}
	return fmt.Sprintf("%d day %d part %d (%s) · %s", req.Year, req.Day, req.Part, sol, in)
}

// profileInput is the request's input entry.
func (r *Runner) profileInput(req ProfileRequest) (inputs.Entry, error) {
	if req.Input != "" && req.Input != "mine" {
		return r.Inputs.Find(req.Year, req.Day, req.Input)
	}
	e, ok, err := r.Inputs.Personal(req.Year, req.Day)
	if err != nil {
		return e, err
	}
	if !ok {
		return e, ErrNoInput
	}
	return e, nil
}

func orNone(s string) string {
	if s == "" {
		return "(no build command)"
	}
	return s
}

// checkSolution: an unknown solution is a usage error.
func checkSolution(c *contract.Contract, day int, solution string) error {
	if solution == "" || solution == contract.Main {
		return nil
	}
	ok, err := c.HasSolution(day, solution)
	if err != nil {
		return err
	}
	if !ok {
		all, _ := c.Solutions(day)
		return fmt.Errorf("day %d has no solution %q (declared: %s)", day, solution, strings.Join(all, ", "))
	}
	return nil
}

// headSnapshot copies HEAD's committed files (git archive) into a fresh
// temporary directory and loads the contract there, when HEAD has the
// day's solution. Without one, why says so.
func headSnapshot(c *contract.Contract, day int, solution string) (dir string, hc *contract.Contract, why string) {
	prefix, err := exec.Command("git", "-C", c.Dir, "rev-parse", "--show-prefix").Output()
	if err != nil {
		return "", nil, "not a git repository: no committed code"
	}
	tarball, err := exec.Command("git", "-C", c.Dir, "archive", "--format=tar", "HEAD").Output()
	if err != nil {
		return "", nil, "no commit yet: no committed code"
	}
	dir, err = os.MkdirTemp("", "aoc-profile-head-")
	if err != nil {
		return "", nil, err.Error()
	}
	if err := untar(dir, tarball); err != nil {
		return dir, nil, "HEAD could not be copied: " + err.Error()
	}
	root := filepath.Join(dir, filepath.FromSlash(strings.TrimSpace(string(prefix))))
	hc, err = contract.Load(root)
	if err != nil {
		return dir, nil, "HEAD has no contract: no committed code"
	}
	if st, err := os.Stat(filepath.Join(root, hc.SolutionDir(day, solution))); err != nil || !st.IsDir() {
		return dir, nil, fmt.Sprintf("HEAD has no %s: no committed code of this part", hc.SolutionDir(day, solution))
	}
	return dir, hc, ""
}

// untar writes a git archive's regular files and links under dir.
func untar(dir string, b []byte) error {
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if !filepath.IsLocal(name) {
			continue
		}
		p := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			if err := os.WriteFile(p, data, os.FileMode(h.Mode)&0o755|0o600); err != nil {
				return err
			}
		case tar.TypeSymlink:
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.Symlink(h.Linkname, p)
		}
	}
}
