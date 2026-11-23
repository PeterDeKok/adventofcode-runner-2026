package repofiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A repo with two days, an extra solution, shared code and a README.
func repo(t *testing.T) string {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir} {input}\"\n")
	write(t, dir, "go.mod", "module x\n")
	write(t, dir, "README.md", "# stats\n")
	write(t, dir, "lib/grid.go", "package lib\n")
	write(t, dir, "d03/main.go", "package main\n")
	write(t, dir, "d03/aoc.toml", "[solution.fast]\n")
	write(t, dir, "d03/fast/main.go", "package main\n")
	write(t, dir, "d04/main.go", "package main\n")
	return dir
}

func TestListWithoutGitIsEveryFileButGit(t *testing.T) {
	dir := repo(t)
	write(t, dir, ".git/HEAD", "x")
	files, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"README.md", "aoc.toml", "d03/aoc.toml", "d03/fast/main.go", "d03/main.go", "d04/main.go", "go.mod", "lib/grid.go"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("%q", files)
	}
}

// In a git repo, ignored files (build output, inputs) are not code.
func TestListLeavesIgnoredFilesOut(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := repo(t)
	cmd := exec.Command("git", "-C", dir, "init", "-q")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	write(t, dir, ".gitignore", "bin/\n*.swp\n")
	write(t, dir, "bin/solve", "ELF")
	write(t, dir, "d03/.main.go.swp", "x")
	files, _ := List(dir)
	for _, f := range files {
		if f == "bin/solve" || f == "d03/.main.go.swp" {
			t.Fatalf("ignored file listed: %q", files)
		}
	}
}

// A day's code is everything but other days and top-level Markdown; its
// hash moves with the day's files and shared code only.
func TestDayHashScope(t *testing.T) {
	dir := repo(t)
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := List(dir)
	got := DayScope(c, 3, files)
	want := []string{"aoc.toml", "d03/aoc.toml", "d03/fast/main.go", "d03/main.go", "go.mod", "lib/grid.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scope %q", got)
	}
	h := DayHash(dir, 3)
	if h == "" || len(h) != 16 || DayHash(dir, 3) != h {
		t.Fatalf("hash %q is not stable", h)
	}
	write(t, dir, "d04/main.go", "package main // day 4 moved on\n")
	write(t, dir, "README.md", "# stats, rewritten\n")
	if DayHash(dir, 3) != h {
		t.Fatal("another day or the README changed day 3's hash")
	}
	for _, f := range []string{"d03/fast/main.go", "lib/grid.go", "go.mod"} {
		write(t, dir, f, "changed\n")
		if n := DayHash(dir, 3); n == h {
			t.Fatalf("%s did not change the hash", f)
		} else {
			h = n
		}
	}
	if err := os.Chmod(filepath.Join(dir, "d03", "main.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if DayHash(dir, 3) == h {
		t.Fatal("the executable bit did not change the hash")
	}
	if DayHash(t.TempDir(), 3) != "" {
		t.Fatal("a directory without a contract has a hash")
	}
}

func TestFileSum(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a", "x")
	a := FileSum(filepath.Join(dir, "a"))
	write(t, dir, "a", "x")
	if a == "" || FileSum(filepath.Join(dir, "a")) != a {
		t.Fatal("same content, different sum")
	}
	write(t, dir, "a", "y")
	if FileSum(filepath.Join(dir, "a")) == a || FileSum(filepath.Join(dir, "missing")) != "" {
		t.Fatal("FileSum")
	}
}
