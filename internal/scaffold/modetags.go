package scaffold

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// Repos scaffolded before run modes build without {tags}: the mode then
// reaches the code only as AOC_MODE, at run time, and nothing behind a
// DEBUG or DRAW build tag is ever compiled. aoc setup offers to add the
// tags (never silently: it is the owner's file); these find and make that
// edit.

// rootKeyRe matches a root-level `key = "value"` or `key = 'value'` line.
var rootKeyRe = regexp.MustCompile(`^(\s*(build|test)\s*=\s*)("(?:[^"\\]|\\.)*"|'[^']*')(\s*(?:#.*)?)$`)

// NeedsModeTags reports whether the repo's aoc.toml builds Go code without
// passing the mode: its root build command runs `go build` and has neither
// {tags} nor {mode}, nor tags of its own (AddModeTags leaves those alone).
func NeedsModeTags(repo string) bool {
	b, err := os.ReadFile(filepath.Join(repo, "aoc.toml"))
	if err != nil {
		return false
	}
	var f contract.File
	if tomlx.Unmarshal(b, &f) != nil {
		return false
	}
	return strings.Contains(f.Build, "go build ") && !contract.UsesMode(f.Build) && !strings.Contains(f.Build, "-tags")
}

// AddModeTags adds -tags "{tags}" after `go build` in the root build
// command, and after `go test` in the root test command when it has no
// tags yet (aoc test runs in debug), keeping everything else in the file as
// it was. It reports whether it changed the file.
func AddModeTags(repo string) (bool, error) {
	p := filepath.Join(repo, "aoc.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	lines := strings.Split(string(b), "\n")
	changed := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break // the root table ends at the first [table]
		}
		m := rootKeyRe.FindStringSubmatch(l)
		if m == nil || contract.UsesMode(m[3]) {
			continue
		}
		tool := "go build"
		if m[2] == "test" {
			tool = "go test"
		}
		if !strings.Contains(m[3], tool+" ") || strings.Contains(m[3], "-tags") {
			continue
		}
		tags := ` -tags "{tags}"`
		if m[3][0] == '"' {
			tags = ` -tags \"{tags}\"`
		}
		lines[i] = m[1] + strings.Replace(m[3], tool, tool+tags, 1) + m[4]
		changed = true
	}
	if !changed {
		return false, nil
	}
	out := []byte(strings.Join(lines, "\n"))
	var f contract.File
	if err := tomlx.Unmarshal(out, &f); err != nil {
		return false, err // never write a file aoc could not read
	}
	return true, writeAtomic(p, out)
}

// writeAtomic replaces a file through a temporary one next to it.
func writeAtomic(p string, b []byte) error {
	st, err := os.Stat(p)
	mode := os.FileMode(0o644)
	if err == nil {
		mode = st.Mode().Perm()
	}
	tmp := p + ".aoc-tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
