// Package teamtest builds invented stats repos (local bare git repos) for
// tests. Nothing here contacts a network.
package teamtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Isolate points git at an empty, test-owned configuration with a fixed
// identity, so tests neither read nor depend on the developer's git setup
// (signing, hooks, credential helpers).
func Isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(cfg, []byte("[init]\n\tdefaultBranch = main\n[advice]\n\tdetachedHead = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": cfg, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "aoc test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
		"GIT_COMMITTER_NAME": "aoc test", "GIT_COMMITTER_EMAIL": "test@example.invalid",
	} {
		t.Setenv(k, v)
	}
}

// Git runs git in dir and returns trimmed stdout, failing the test on error.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// NewRepo creates a bare stats repo with files as its first commit and
// returns its path (usable as the remote URL).
func NewRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "stats.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if len(files) > 0 {
		Commit(t, bare, "seed", files)
	}
	return bare
}

// Commit adds a commit to the bare repo writing files ("" content deletes
// a file), as a maintainer would.
func Commit(t *testing.T, bare, msg string, files map[string]string) string {
	t.Helper()
	work := filepath.Join(t.TempDir(), "work")
	if out, err := exec.Command("git", "clone", "--quiet", bare, work).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	for name, body := range files {
		p := filepath.Join(work, filepath.FromSlash(name))
		if body == "" {
			os.Remove(p)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	Git(t, work, "add", "-A")
	Git(t, work, "commit", "--quiet", "-m", msg)
	Git(t, work, "push", "--quiet", "origin", "HEAD:refs/heads/main")
	return Git(t, work, "rev-parse", "HEAD")
}

// Read returns a file's content at the bare repo's main branch.
func Read(t *testing.T, bare, name string) string {
	t.Helper()
	return Git(t, bare, "show", "main:"+name)
}
