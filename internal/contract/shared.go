package contract

import (
	"errors"
	"path/filepath"
	"strings"
)

// SharedPaths are the repo's shared code paths ([shared] paths; none
// without the section, or for a Makefile), cleaned and slash-separated.
func (c *Contract) SharedPaths() []string {
	if c.toml == nil || c.toml.Shared == nil {
		return nil
	}
	var out []string
	for _, p := range c.toml.Shared.Paths {
		out = append(out, filepath.ToSlash(filepath.Clean(p)))
	}
	return out
}

// ErrNoSharedTest means aoc.toml declares no [shared] test command.
var ErrNoSharedTest = errors.New("no [shared] test command in aoc.toml")

// SharedTestPlan is the command aoc test shared runs, in a mode: [shared]
// test, with the repo's executor.
func (c *Contract) SharedTestPlan(mode string) (Plan, error) {
	if c.toml == nil || c.toml.Shared == nil || c.toml.Shared.Test == "" {
		return Plan{}, ErrNoSharedTest
	}
	mode = RunMode(mode)
	p := Plan{Executor: c.toml.Executor, Run: strings.NewReplacer("{tags}", Tags(mode), "{mode}", mode).Replace(c.toml.Shared.Test)}
	if p.Executor == "" {
		return p, ErrNoExecutor
	}
	return p, nil
}
