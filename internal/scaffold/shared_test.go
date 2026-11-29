package scaffold

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// [shared] is appended once, then only its paths change; the rest of the
// file, and a test command of the owner's, stay.
func TestWriteShared(t *testing.T) {
	o := opts(t, "go")
	if _, err := InitRepo(o); err != nil {
		t.Fatal(err)
	}
	if ok, err := WriteShared(o.Repo, []string{"lib"}, SharedTest("go", []string{"lib"})); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	c, err := contract.Load(o.Repo)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := c.SharedTestPlan("debug"); !slices.Equal(c.SharedPaths(), []string{"lib"}) || p.Run != `go test -tags "DEBUG" ./lib/...` {
		t.Fatalf("%q %q", c.SharedPaths(), p.Run)
	}
	if ok, _ := WriteShared(o.Repo, []string{"lib"}, "other"); ok {
		t.Fatal("the same paths again changed the file")
	}
	toml := filepath.Join(o.Repo, "aoc.toml")
	b, _ := os.ReadFile(toml)
	os.WriteFile(toml, append(b, []byte("\n[day.07]\nrun = \"x\"\n")...), 0o644)
	if ok, err := WriteShared(o.Repo, []string{"pkg", "tools"}, "ignored"); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	c, _ = contract.Load(o.Repo)
	if p, _ := c.SharedTestPlan(""); !slices.Equal(c.SharedPaths(), []string{"pkg", "tools"}) || !strings.Contains(p.Run, "./lib/...") {
		t.Fatalf("updated: %q %q", c.SharedPaths(), p.Run)
	}
	if r, err := c.Resolve(7, 1, "", "/in", ""); err != nil || r.Run != "x" {
		t.Fatalf("the rest of the file: %+v %v", r, err)
	}
	if SharedTest("node", []string{"lib"}) != `node --disable-warning=ExperimentalWarning --test "lib/**/*.test.ts"` {
		t.Fatal(SharedTest("node", []string{"lib"}))
	}
	for _, bad := range []string{"", ".", "/abs", "../up", "a/../../b", "~/x"} {
		if CheckSharedPath(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// aoc's allow-list .gitignore would leave a new lib/ out of git, the hash
// and the watcher: its source files are allowed when declared.
func TestAllowShared(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	o := opts(t, "go")
	InitRepo(o)
	git(t, o.Repo, "init", "-q")
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/grid.go").Run() != nil {
		t.Fatal("expected the allow-list to ignore lib/ at first")
	}
	got, err := AllowShared(o.Repo, "go", []string{"lib", "internal"})
	if err != nil || !slices.Equal(got, []string{"lib"}) {
		t.Fatalf("%v %v (internal is allowed already)", got, err)
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/grid/grid.go").Run() == nil {
		t.Fatal("lib/grid/grid.go still ignored")
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/README.md").Run() == nil {
		t.Fatal("lib/README.md still ignored")
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/grid/NOTES.md").Run() == nil {
		t.Fatal("lib/grid/NOTES.md still ignored")
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "internal/README.md").Run() == nil {
		t.Fatal("internal/README.md ignored by the template")
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/input.txt").Run() != nil {
		t.Fatal("non-source files in lib/ must stay ignored")
	}
	if got, err := AllowShared(o.Repo, "go", []string{"lib"}); err != nil || got != nil {
		t.Fatalf("allowed again: %v %v", got, err)
	}
}

// A repo whose lib/ was allowed before Markdown was gets only the Markdown
// rule; its source rules are not repeated.
func TestAllowSharedMarkdownMigration(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	o := opts(t, "go")
	InitRepo(o)
	git(t, o.Repo, "init", "-q")
	gi := filepath.Join(o.Repo, ".gitignore")
	b, _ := os.ReadFile(gi)
	old := "\n# Shared code ([shared] in aoc.toml): source files only, added by aoc.\n!/lib/\n/lib/**\n!/lib/**/\n!/lib/**/*.go\n"
	os.WriteFile(gi, append(b, old...), 0o644)
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/README.md").Run() != nil {
		t.Fatal("expected the old rules to ignore lib/README.md")
	}
	got, err := AllowShared(o.Repo, "go", []string{"lib"})
	if err != nil || !slices.Equal(got, []string{"lib"}) {
		t.Fatalf("%v %v", got, err)
	}
	after, _ := os.ReadFile(gi)
	added := strings.TrimPrefix(string(after), string(b)+old)
	if !strings.HasSuffix(added, "\n!/lib/**/*.md\n") || strings.Count(string(after), "!/lib/**/*.go") != 1 {
		t.Fatalf("appended %q", added)
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", "lib/README.md").Run() == nil {
		t.Fatal("lib/README.md still ignored")
	}
}

// Last year's shared code comes over: only what git keeps there, only
// under the declared paths, and never over a file that exists.
func TestCopyShared(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	prev := t.TempDir()
	for name, body := range map[string]string{
		"aoc.toml":   "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n[shared]\npaths = [\"lib\"]\ntest = \"go test ./lib/...\"\n",
		".gitignore": "lib/*.out\n", "lib/grid.go": "package lib // 2025\n", "lib/sub/x.go": "package sub\n",
		"lib/build.out": "ignored", "d01/main.go": "package main\n", "other/y.go": "package other\n",
	} {
		writeFileT(t, prev, name, body)
	}
	git(t, prev, "init", "-q")
	paths, test := PreviousShared(prev)
	if !slices.Equal(paths, []string{"lib"}) || test != "go test ./lib/..." {
		t.Fatalf("%q %q", paths, test)
	}
	next := t.TempDir()
	writeFileT(t, next, "lib/sub/x.go", "package sub // mine already\n")
	copied, kept, err := CopyShared(prev, next, paths)
	if err != nil || !slices.Equal(copied, []string{"lib/grid.go"}) || !slices.Equal(kept, []string{"lib/sub/x.go"}) {
		t.Fatalf("copied %q kept %q %v", copied, kept, err)
	}
	if b, _ := os.ReadFile(filepath.Join(next, "lib", "sub", "x.go")); string(b) != "package sub // mine already\n" {
		t.Fatal("overwrote an existing file")
	}
	for _, not := range []string{"lib/build.out", "d01/main.go", "other/y.go"} {
		if _, err := os.Stat(filepath.Join(next, not)); err == nil {
			t.Errorf("copied %s", not)
		}
	}
	empty := t.TempDir()
	writeFileT(t, empty, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n")
	if p, _ := PreviousShared(empty); p != nil {
		t.Fatal("no [shared]: nothing to carry")
	}
}

func writeFileT(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
