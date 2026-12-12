package commit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// Git runs git in the solutions repo, as the user: their environment and
// config (signing, hooks) apply, which is the point of committing through
// git itself. Dir is the contract's directory, which may be below the
// repository's top level.
type Git struct {
	Dir string
	// Env is git's environment (nil: this process's). Tests isolate git
	// from the developer's config through it or the process environment.
	Env []string
}

// GitError is a failed git command with what git said.
type GitError struct {
	Args   []string
	Output string
	Err    error
}

func (e *GitError) Error() string {
	out := strings.TrimSpace(e.Output)
	if out == "" {
		out = e.Err.Error()
	}
	return fmt.Sprintf("git %s: %s", e.Args[0], out)
}

func (e *GitError) Unwrap() error { return e.Err }

func (g Git) run(ctx context.Context, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", g.Dir}, args...)...)
	cmd.Env = g.Env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		return out.String(), &GitError{Args: args, Output: errb.String() + out.String(), Err: err}
	}
	return out.String(), nil
}

// ErrNotGit means the solutions repo is not a git repository.
var ErrNotGit = errors.New("the solutions repo is not a git repository (git init it first)")

// Change is one changed path, as git status sees it, relative to the
// contract's directory (slash-separated); Outside paths are elsewhere in the
// repository.
type Change struct {
	Path    string // relative to Dir; for Outside, relative to the top level
	Outside bool
	// Staged: the index differs from HEAD for it; Worktree: the working
	// tree differs from the index (untracked files too).
	Staged, Worktree bool
	Status           string // added | modified | deleted
}

// Status is the repository's state as far as committing goes.
type Status struct {
	Top     string   // the repository's top level
	Prefix  string   // Dir relative to Top, slash-separated with a trailing "/" ("" at the top)
	Changes []Change // every changed path, untracked files included, ignored ones not
	// Busy is a merge, rebase, cherry-pick or revert in progress ("" none):
	// a commit now would become part of it.
	Busy string
	// Unmerged paths: a conflict waiting to be resolved.
	Unmerged []string
	// Born: HEAD exists (false in a repository without commits).
	Born bool
}

// Status reads git status (untracked files one by one, renames as a delete
// and an add, so every path is plain).
func (g Git) Status(ctx context.Context) (Status, error) {
	top, err := g.run(ctx, "", "rev-parse", "--show-toplevel")
	if err != nil {
		return Status{}, ErrNotGit
	}
	prefix, err := g.run(ctx, "", "rev-parse", "--show-prefix")
	if err != nil {
		return Status{}, err
	}
	st := Status{Top: strings.TrimSpace(top), Prefix: strings.TrimSpace(prefix)}
	_, err = g.run(ctx, "", "rev-parse", "--verify", "-q", "HEAD")
	st.Born = err == nil
	st.Busy = g.busy(ctx)
	// No optional locks: a status read for the dashboard never rewrites
	// the index under the user's own git.
	out, err := g.run(ctx, "", "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return Status{}, err
	}
	for _, e := range strings.Split(out, "\x00") {
		if len(e) < 4 {
			continue
		}
		x, y, p := e[0], e[1], e[3:]
		if x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D') {
			st.Unmerged = append(st.Unmerged, p)
			continue
		}
		c := Change{Staged: x != ' ' && x != '?', Worktree: y != ' ', Status: "modified"}
		switch {
		case x == '?' || x == 'A':
			c.Status = "added"
		case x == 'D' || y == 'D':
			c.Status = "deleted"
		}
		if rel, ok := strings.CutPrefix(p, st.Prefix); ok {
			c.Path = rel
		} else {
			c.Path, c.Outside = p, true
		}
		st.Changes = append(st.Changes, c)
	}
	return st, nil
}

// busy names an operation in progress, from the files git keeps for it.
func (g Git) busy(ctx context.Context) string {
	for _, b := range []struct{ file, what string }{
		{"MERGE_HEAD", "a merge"}, {"rebase-merge", "a rebase"}, {"rebase-apply", "a rebase or am"},
		{"CHERRY_PICK_HEAD", "a cherry-pick"}, {"REVERT_HEAD", "a revert"},
	} {
		p, err := g.run(ctx, "", "rev-parse", "--git-path", b.file)
		if err != nil {
			continue
		}
		if _, err := os.Stat(g.abs(strings.TrimSpace(p))); err == nil {
			return b.what
		}
	}
	return ""
}

// abs resolves a path git printed relative to Dir.
func (g Git) abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(g.Dir, p)
}

// History is the current branch's commits, newest first (none in a repo
// without commits).
func (g Git) History(ctx context.Context) ([]Logged, error) {
	if _, err := g.run(ctx, "", "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return nil, nil
	}
	out, err := g.run(ctx, "", "log", "-z", "--format="+logFormat)
	if err != nil {
		return nil, err
	}
	return ParseLog(out), nil
}

// HeadFile is path (relative to Dir, slash-separated) as HEAD has it; ok
// false when HEAD has no such file (or there is no HEAD).
func (g Git) HeadFile(ctx context.Context, path string) (string, bool) {
	out, err := g.run(ctx, "", "cat-file", "blob", "HEAD:./"+path)
	if err != nil {
		return "", false
	}
	return out, true
}

// HeadTree is every file HEAD has below Dir (relative to Dir,
// slash-separated) with its git mode ("100644", "100755", "120000"); empty
// in a repository without commits. Submodules are left out.
func (g Git) HeadTree(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if _, err := g.run(ctx, "", "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return out, nil
	}
	ls, err := g.run(ctx, "", "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	for _, e := range strings.Split(ls, "\x00") {
		meta, p, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		if f := strings.Fields(meta); len(f) == 3 && f[1] == "blob" {
			out[p] = f[0]
		}
	}
	return out, nil
}

// HeadSum is a file as HEAD has it (path relative to Dir, mode from
// HeadTree), hashed the way repofiles hashes a working-tree file: content
// and executable bit, a link's target instead of content.
func (g Git) HeadSum(ctx context.Context, path, mode string) repofiles.Sum {
	content, ok := g.HeadFile(ctx, path)
	switch {
	case !ok:
		return repofiles.Sum{Name: path, Sum: sha256.Sum256([]byte("missing"))}
	case mode == "120000":
		return repofiles.Sum{Name: path, Sum: sha256.Sum256([]byte("link:" + content))}
	case mode == "100755":
		return repofiles.Sum{Name: path, Sum: sha256.Sum256([]byte(content)), Mode: 0o111}
	}
	return repofiles.Sum{Name: path, Sum: sha256.Sum256([]byte(content))}
}

// StatsReadme is readme (relative to Dir) when its only change since HEAD
// is inside the stats section (StatsOnly), else "": the README the planner
// lets ride along (Facts.Stats). It compares the working tree's file,
// which is what a commit of it takes, with HEAD's.
func (g Git) StatsReadme(ctx context.Context, st Status, readme string) string {
	for _, c := range st.Changes {
		if c.Outside || c.Path != readme || c.Status != "modified" {
			continue
		}
		head, ok := g.HeadFile(ctx, readme)
		if !ok {
			return ""
		}
		work, err := os.ReadFile(filepath.Join(g.Dir, filepath.FromSlash(readme)))
		if err != nil || !StatsOnly(head, string(work)) {
			return ""
		}
		return readme
	}
	return ""
}

// Made is a commit that was made.
type Made struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
}

// Make commits c: it stages exactly c's files (git add -A, so deletions and
// new files too) and runs `git commit --only` on them, so anything else in
// the index stays out of this commit. The message goes in on stdin. When
// git refuses (a hook, a signature that was not given), the index is put
// back exactly as it was, byte for byte, and git's own words are the error.
func (g Git) Make(ctx context.Context, st Status, c Commit) (Made, error) {
	restore, err := g.saveIndex(ctx)
	if err != nil {
		return Made{}, err
	}
	paths := make([]string, len(c.Files))
	for i, f := range c.Files {
		paths[i] = path.Join(st.Prefix, f.Path)
	}
	// Pathspecs are literal, relative to the top level: a file named "*"
	// is that file.
	top := Git{Dir: st.Top, Env: g.Env}
	fail := func(err error) (Made, error) {
		if rerr := restore(); rerr != nil {
			return Made{}, fmt.Errorf("%w (and putting the index back failed: %v)", err, rerr)
		}
		return Made{}, err
	}
	// The stats README this commit carries (Commit.Stats): its content goes
	// into the working tree, where `git commit --only` takes it from; the
	// caller puts the working tree's own README back afterwards
	// (app.MakeCommits).
	if c.Stats != nil {
		if err := os.WriteFile(filepath.Join(g.Dir, filepath.FromSlash(c.Stats.Path)), []byte(c.Stats.Content), 0o644); err != nil {
			return fail(err)
		}
	}
	args := []string{"commit", "-F", "-"}
	if len(paths) > 0 {
		if _, err := top.run(ctx, "", append([]string{"--literal-pathspecs", "add", "-A", "--"}, paths...)...); err != nil {
			return fail(err)
		}
		args = append([]string{"--literal-pathspecs"}, append(args, append([]string{"--only", "--"}, paths...)...)...)
	} else {
		// --only without paths commits nothing from the index.
		args = append(args, "--only", "--allow-empty")
	}
	if _, err := top.run(ctx, c.Message(), args...); err != nil {
		return fail(err)
	}
	h, err := top.run(ctx, "", "rev-parse", "--short", "HEAD")
	if err != nil {
		return Made{}, err
	}
	return Made{Hash: strings.TrimSpace(h), Subject: c.Subject()}, nil
}

// saveIndex copies the index file aside and returns what puts it back
// (removing it again when there was none).
func (g Git) saveIndex(ctx context.Context) (func() error, error) {
	p, err := g.run(ctx, "", "rev-parse", "--git-path", "index")
	if err != nil {
		return nil, err
	}
	idx := g.abs(strings.TrimSpace(p))
	saved, err := os.ReadFile(idx)
	if errors.Is(err, os.ErrNotExist) {
		return func() error {
			if err := os.Remove(idx); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return func() error {
		tmp := idx + ".aoc-restore"
		if err := os.WriteFile(tmp, saved, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, idx)
	}, nil
}
