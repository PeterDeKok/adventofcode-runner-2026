package harness

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// BuildFailed is what a harness build prints on stderr when the harness
// did not compile: the solution's own build succeeded, so the run goes on
// with the solution's binary and is timed as a process.
const BuildFailed = "aoc: the timing harness did not build; runs are timed as a process"

// Where says where a build happens.
type Where struct {
	// Guest is the executor's copy of the repo (executor.Workspace: a VM's
	// /work); "" for native builds in the repo itself. A guest gets the
	// harness files through executor.Spec.Aux, inside its copy; native
	// builds read them from a temporary directory the session owns.
	Guest string
}

// Applied is a plan with the timing harness, or the reason it has none.
type Applied struct {
	Plan contract.Plan
	// Active: the plan builds the harness next to the solution and runs
	// it (falling back to the solution's own binary if it did not build).
	Active bool
	// Note says why the contract's harness timing does not apply ("" when
	// it does, or when the contract did not ask for it).
	Note string
	// Aux are the files the build needs in the guest's workspace
	// (executor.Spec.Aux); nil for native builds.
	Aux map[string][]byte
}

// Session prepares harness builds for one batch of runs: each package and
// mode once, and its temporary files removed by Close.
type Session struct {
	mu    sync.Mutex
	preps map[string]*prep
	dirs  []string
}

type prep struct {
	err  error
	gen  *Gen
	pkg  string // the package directory, as builds see it
	aux  string // the harness's own directory, as builds and runs see it
	join func(...string) string
	// files are the build's aux files (executor.Spec.Aux) for a guest,
	// relative to its workspace; nil for native builds, which read them
	// from aux on the host.
	files  map[string][]byte
	auxRel string // aux relative to the guest's workspace ("" natively)
}

// Close removes the session's temporary files.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.dirs {
		os.RemoveAll(d)
	}
	s.dirs = nil
}

// Apply returns the plan for one run with the harness when the contract
// asks for it (plan.Timing) and the run can have it: speed mode, a Go
// solution, and a package with solve. input is the run's input argument,
// as the plan's run command has it (contract.Resolve's inputPath).
func (s *Session) Apply(c *contract.Contract, plan contract.Plan, day, part int, solution, mode, input string, w Where) Applied {
	a := Applied{Plan: plan}
	if plan.Timing != contract.TimingHarness || contract.RunMode(mode) != contract.ModeSpeed {
		return a // the harness times speed runs only; others are about output
	}
	if plan.Executor != "go" {
		a.Note = fmt.Sprintf("timing harness: Go solutions only (executor %q); timed as a process", plan.Executor)
		return a
	}
	rel := c.SolutionDir(day, solution)
	tags := contract.Tags(contract.RunMode(mode))
	p := s.prepare(filepath.Join(c.Dir, rel), rel, tags, false, w)
	if p.err != nil {
		a.Note = fmt.Sprintf("timing harness: %s in %s; timed as a process", p.err, rel)
		return a
	}
	a.Active, a.Aux = true, p.files
	q := contract.ShellQuote
	bin := p.join(p.aux, "bin")
	harness := fmt.Sprintf(`cd %s && go build -overlay %s -tags %s -o %s . || { echo %s >&2; rm -f %s; }`,
		q(p.pkg), q(p.join(p.aux, "overlay.json")), q(tags), q(bin), q(BuildFailed), q(bin))
	a.Plan.Build = afterUserBuild(plan.Build, harness)
	a.Plan.BuildKey = contract.BuildKey(a.Plan.Build, mode)
	a.Plan.Run = fmt.Sprintf("[ -x %s ] && exec %s %d %s; %s", q(bin), q(bin), part, q(input), plan.Run)
	return a
}

// afterUserBuild runs the harness's build after the contract's own.
func afterUserBuild(userBuild, harness string) string {
	if strings.TrimSpace(userBuild) == "" {
		return harness
	}
	return "( " + userBuild + " ) || exit $?; " + harness
}

// prepare generates a package's harness (the profile variant or the
// timing one) once per session and puts its files where the build reads
// them: natively a temporary directory, in a guest the workspace's hidden
// .aoc-harness-<id> (the build's aux files).
func (s *Session) prepare(hostDir, rel, tags string, profiled bool, w Where) *prep {
	key := strings.Join([]string{hostDir, rel, tags, fmt.Sprint(profiled), w.Guest}, "\x00")
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.preps[key]; ok {
		return p
	}
	p := &prep{}
	if s.preps == nil {
		s.preps = map[string]*prep{}
	}
	s.preps[key] = p
	goos, goarch := runtime.GOOS, runtime.GOARCH
	if w.Guest != "" {
		goos, goarch = "linux", "amd64" // the executor images
	}
	g, err := Generate(Target{Dir: hostDir, Tags: tags, GOOS: goos, GOARCH: goarch, Profile: profiled})
	if err != nil {
		p.err = err
		return p
	}
	p.gen = g
	p.join = filepath.Join
	if w.Guest != "" {
		// Inside the guest's copy of the repo, so the binary goes along
		// to the run VMs with the rest of the build's workspace.
		p.join = path.Join
		p.auxRel = ".aoc-harness-" + g.ID
		p.pkg, p.aux = path.Join(w.Guest, filepath.ToSlash(rel)), path.Join(w.Guest, p.auxRel)
		p.files = map[string][]byte{path.Join(p.auxRel, "overlay.json"): g.Overlay(p.pkg, path.Join(p.aux, "src"), p.join)}
		for n, b := range g.Sources {
			p.files[path.Join(p.auxRel, "src", n)] = b
		}
		return p
	}
	dir, err := os.MkdirTemp("", "aoc-harness-"+g.ID+"-")
	if err != nil {
		p.err = err
		return p
	}
	s.dirs = append(s.dirs, dir)
	p.pkg, p.aux = hostDir, dir
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		p.err = err
		return p
	}
	for n, b := range g.Sources {
		if err := os.WriteFile(filepath.Join(dir, "src", n), b, 0o644); err != nil {
			p.err = err
			return p
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.json"), g.Overlay(p.pkg, filepath.Join(dir, "src"), p.join), 0o644); err != nil {
		p.err = err
	}
	return p
}
