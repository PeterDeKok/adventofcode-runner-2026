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
	err   error
	build string // the harness build command (after the solution's)
	bin   string // the harness binary, as builds and runs see it
	aux   map[string][]byte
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
	p := s.prepare(filepath.Join(c.Dir, rel), rel, contract.Tags(contract.RunMode(mode)), plan.Build, w)
	if p.err != nil {
		a.Note = fmt.Sprintf("timing harness: %s in %s; timed as a process", p.err, rel)
		return a
	}
	a.Active, a.Aux = true, p.aux
	a.Plan.Build = p.build
	a.Plan.BuildKey = contract.BuildKey(p.build, mode)
	q := contract.ShellQuote
	a.Plan.Run = fmt.Sprintf("[ -x %s ] && exec %s %d %s; %s", q(p.bin), q(p.bin), part, q(input), plan.Run)
	return a
}

func (s *Session) prepare(hostDir, rel, tags, userBuild string, w Where) *prep {
	key := strings.Join([]string{hostDir, rel, tags, userBuild, w.Guest}, "\x00")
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
	g, err := Generate(Target{Dir: hostDir, Tags: tags, GOOS: goos, GOARCH: goarch})
	if err != nil {
		p.err = err
		return p
	}
	var pkg, aux string
	join := filepath.Join
	if w.Guest != "" {
		// Inside the guest's copy of the repo, so the binary goes along
		// to the run VMs with the rest of the build's workspace.
		join = path.Join
		auxRel := ".aoc-harness-" + g.ID
		pkg, aux = path.Join(w.Guest, filepath.ToSlash(rel)), path.Join(w.Guest, auxRel)
		p.aux = map[string][]byte{path.Join(auxRel, "overlay.json"): g.Overlay(pkg, path.Join(aux, "src"), join)}
		for n, b := range g.Sources {
			p.aux[path.Join(auxRel, "src", n)] = b
		}
	} else {
		dir, err := os.MkdirTemp("", "aoc-harness-"+g.ID+"-")
		if err != nil {
			p.err = err
			return p
		}
		s.dirs = append(s.dirs, dir)
		pkg, aux = hostDir, dir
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
		if err := os.WriteFile(filepath.Join(dir, "overlay.json"), g.Overlay(pkg, filepath.Join(dir, "src"), join), 0o644); err != nil {
			p.err = err
			return p
		}
	}
	p.bin = join(aux, "bin")
	q := contract.ShellQuote
	harness := fmt.Sprintf(`cd %s && go build -overlay %s -tags %s -o %s . || { echo %s >&2; rm -f %s; }`,
		q(pkg), q(join(aux, "overlay.json")), q(tags), q(p.bin), q(BuildFailed), q(p.bin))
	if strings.TrimSpace(userBuild) == "" {
		p.build = harness
	} else {
		p.build = "( " + userBuild + " ) || exit $?; " + harness
	}
	return p
}
