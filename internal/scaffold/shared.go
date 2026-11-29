package scaffold

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// Shared code: aoc knows that a repo has some, and where ([shared] in
// aoc.toml), never what it looks like. These write that section, let git
// keep the code, and copy last year's into a new year's repo.

// CheckSharedPath validates one [shared] path: relative, inside the repo.
func CheckSharedPath(p string) error {
	c := path.Clean(filepath.ToSlash(strings.TrimSpace(p)))
	if c == "" || c == "." || strings.HasPrefix(c, "/") || strings.HasPrefix(c, "~") || c == ".." || strings.HasPrefix(c, "../") || strings.Contains(c, "/../") {
		return fmt.Errorf("%q: a relative path inside the repo, e.g. lib", p)
	}
	return nil
}

// SharedTest is the [shared] test command for a language's shared code:
// the language's own test tool over the paths, in the run's mode.
func SharedTest(lang string, paths []string) string {
	var args []string
	for _, p := range paths {
		if lang == "node" {
			args = append(args, strconv.Quote(p+"/**/*.test.ts"))
		} else {
			args = append(args, "./"+p+"/...")
		}
	}
	if lang == "node" {
		return "node --disable-warning=ExperimentalWarning --test " + strings.Join(args, " ")
	}
	return `go test -tags "{tags}" ` + strings.Join(args, " ")
}

// sharedRe finds the [shared] table header.
var sharedRe = regexp.MustCompile(`(?m)^[ \t]*\[shared\][ \t]*(#.*)?$`)

// WriteShared declares the repo's shared code in aoc.toml: a [shared]
// table with paths (and test, when it gets one) appended when there is
// none; an existing table only gets its paths line replaced. The rest of
// the file stays as it was. It reports whether it changed the file.
func WriteShared(repo string, paths []string, test string) (bool, error) {
	p := filepath.Join(repo, "aoc.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	var f contract.File
	if err := tomlx.Unmarshal(b, &f); err != nil {
		return false, err
	}
	if f.Shared != nil && slices.Equal(f.Shared.Paths, paths) {
		return false, nil
	}
	quoted := make([]string, len(paths))
	for i, x := range paths {
		quoted[i] = strconv.Quote(x)
	}
	line := "paths = [" + strings.Join(quoted, ", ") + "]"
	src := string(b)
	if loc := sharedRe.FindStringIndex(src); loc == nil {
		if !strings.HasSuffix(src, "\n") {
			src += "\n"
		}
		src += "\n# Shared code: aoc test shared runs test; a new year's repo can start with a copy.\n[shared]\n" + line + "\n"
		if test != "" {
			src += "test  = " + tomlString(test) + "\n"
		}
	} else {
		// Within the table: up to the next [table].
		body := src[loc[1]:]
		end := len(body)
		if m := regexp.MustCompile(`(?m)^[ \t]*\[`).FindStringIndex(body); m != nil {
			end = m[0]
		}
		table := body[:end]
		pathsRe := regexp.MustCompile(`(?m)^[ \t]*paths[ \t]*=.*$`)
		if pathsRe.MatchString(table) {
			table = pathsRe.ReplaceAllLiteralString(table, line)
		} else {
			table = "\n" + line + table
		}
		src = src[:loc[1]] + table + body[end:]
	}
	var check contract.File
	if err := tomlx.Unmarshal([]byte(src), &check); err != nil {
		return false, fmt.Errorf("aoc.toml with [shared]: %w", err) // never write what aoc could not read
	}
	return true, writeAtomic(p, []byte(src))
}

// tomlString quotes s for TOML: a literal string when it can be one, so a
// command keeps its own quotes readable.
func tomlString(s string) string {
	if !strings.ContainsAny(s, "'\n") {
		return "'" + s + "'"
	}
	return strconv.Quote(s)
}

// AllowShared makes sure git keeps the shared code's source files and its
// Markdown (a lib/README.md): a repo whose .gitignore is an allow-list
// (aoc's own) would otherwise leave a new lib/ out of commits, the code
// hash and the watcher. It appends rules for each path git ignores now,
// and reports the paths it allowed. A path whose source files are kept
// but whose Markdown is not (allowed before Markdown was) gets only the
// Markdown rule. Outside git there is nothing to do.
func AllowShared(repo, lang string, paths []string) ([]string, error) {
	if _, err := exec.LookPath("git"); err != nil || exec.Command("git", "-C", repo, "rev-parse", "--git-dir").Run() != nil {
		return nil, nil
	}
	ext := "*.go"
	if lang == "node" {
		ext = "*.ts"
	}
	ignored := func(p, ext string) bool {
		probe := p + "/probe" + strings.TrimPrefix(ext, "*")
		return exec.Command("git", "-C", repo, "check-ignore", "-q", "--", probe).Run() == nil
	}
	var rules strings.Builder
	var allowed []string
	for _, p := range paths {
		dir := "/" + strings.Trim(path.Clean(p), "/")
		switch {
		case ignored(p, ext):
			fmt.Fprintf(&rules, "!%s/\n%s/**\n!%s/**/\n!%s/**/%s\n!%s/**/*.md\n", dir, dir, dir, dir, ext, dir)
		case ignored(p, "*.md"):
			fmt.Fprintf(&rules, "!%s/**/*.md\n", dir)
		default:
			continue // kept already
		}
		allowed = append(allowed, p)
	}
	if len(allowed) == 0 {
		return nil, nil
	}
	gi := filepath.Join(repo, ".gitignore")
	b, err := os.ReadFile(gi)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	b = append(b, []byte("\n# Shared code ([shared] in aoc.toml): source files only, added by aoc.\n"+rules.String())...)
	return allowed, os.WriteFile(gi, b, 0o644)
}

// PreviousShared is what a year's repo carries forward: the shared paths
// and test command the repo at prev declares ([shared]); nothing when it
// has no aoc.toml or no paths.
func PreviousShared(prev string) (paths []string, test string) {
	b, err := os.ReadFile(filepath.Join(prev, "aoc.toml"))
	if err != nil {
		return nil, ""
	}
	var f contract.File
	if tomlx.Unmarshal(b, &f) != nil || f.Shared == nil {
		return nil, ""
	}
	for _, p := range f.Shared.Paths {
		if CheckSharedPath(p) == nil {
			paths = append(paths, path.Clean(filepath.ToSlash(p)))
		}
	}
	if len(paths) == 0 {
		return nil, ""
	}
	return paths, f.Shared.Test
}

// CopyShared copies the shared code under paths from last year's repo
// into a new one: only files git keeps there (repofiles.List: tracked, or
// untracked and not ignored), regular files only, and never over a file
// that exists. It returns the files it copied and the ones it left alone
// because they existed, relative to the repos.
func CopyShared(from, to string, paths []string) (copied, kept []string, err error) {
	files, err := repofiles.List(from)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		inside := false
		for _, p := range paths {
			inside = inside || f == p || strings.HasPrefix(f, p+"/")
		}
		if !inside {
			continue
		}
		src := filepath.Join(from, filepath.FromSlash(f))
		st, err := os.Lstat(src)
		if err != nil || !st.Mode().IsRegular() {
			continue // gone meanwhile, or a link: not copied
		}
		dst := filepath.Join(to, filepath.FromSlash(f))
		if _, err := os.Lstat(dst); err == nil {
			kept = append(kept, f)
			continue
		}
		if err := copyNew(src, dst, st.Mode().Perm()); err != nil {
			return copied, kept, err
		}
		copied = append(copied, f)
	}
	return copied, kept, nil
}

// copyNew copies a file to a path that must not exist yet.
func copyNew(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
