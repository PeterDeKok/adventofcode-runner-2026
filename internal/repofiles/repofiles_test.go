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
	write(t, dir, "lib/README.md", "# grid helpers\n")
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
	want := []string{"README.md", "aoc.toml", "d03/aoc.toml", "d03/fast/main.go", "d03/main.go", "d04/main.go", "go.mod", "lib/README.md", "lib/grid.go"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("%q", files)
	}
}

// A repo reached through a symlink lists the same files as the real
// directory; a symlink inside the repo is one file (its target is what
// counts, as in the VM's repo tar), never the tree it points to. With git
// and without.
func TestListSymlinks(t *testing.T) {
	for _, withGit := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "git"}[withGit], func(t *testing.T) {
			if _, err := exec.LookPath("git"); withGit && err != nil {
				t.Skip("git not available")
			}
			tmp := t.TempDir()
			real := filepath.Join(tmp, "repo")
			write(t, real, "aoc.toml", "schema = 1\n")
			write(t, real, "d01/main.go", "package main\n")
			write(t, tmp, "shared/x.go", "package shared\n")
			if err := os.Symlink(filepath.Join(tmp, "shared"), filepath.Join(real, "lib")); err != nil {
				t.Fatal(err)
			}
			if withGit {
				cmd := exec.Command("git", "-C", real, "init", "-q")
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v %s", err, out)
				}
			}
			link := filepath.Join(tmp, "repo-2026")
			if err := os.Symlink(real, link); err != nil {
				t.Fatal(err)
			}
			want := []string{"aoc.toml", "d01/main.go", "lib"}
			for _, dir := range []string{real, link} {
				if files, err := List(dir); err != nil || !reflect.DeepEqual(files, want) {
					t.Errorf("List(%s) = %q, %v; want %q", dir, files, err, want)
				}
			}
			if DayHash(link, 1) != DayHash(real, 1) || DayHash(link, 1) == "" {
				t.Error("the hash differs through the link")
			}
		})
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

// A day's code is everything but other days and Markdown at any depth; its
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
	write(t, dir, "lib/README.md", "# grid helpers, documented\n")
	write(t, dir, "lib/sub/NOTES.MD", "new docs\n")
	write(t, dir, "d03/notes.md", "day notes\n")
	if DayHash(dir, 3) != h {
		t.Fatal("Markdown in lib/ or the day changed day 3's hash")
	}
	if TemplateDayHash(c, 3, map[string][]byte{"d03/main.go": []byte("package main\n"), "d03/README.md": []byte("x")}) !=
		TemplateDayHash(c, 3, map[string][]byte{"d03/main.go": []byte("package main\n")}) {
		t.Fatal("Markdown in the template changed its hash")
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

// The day's own code is its directories without Markdown: shared code
// moves the day's hash but not its own hash.
func TestOwnHash(t *testing.T) {
	dir := repo(t)
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := List(dir)
	if got, want := OwnScope(c, 3, files), []string{"d03/aoc.toml", "d03/fast/main.go", "d03/main.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("own scope %q", got)
	}
	own, code := ContractOwnHash(c, 3), ContractDayHash(c, 3)
	write(t, dir, "lib/grid.go", "package lib // changed\n")
	write(t, dir, "d03/notes.md", "notes\n")
	if ContractOwnHash(c, 3) != own || ContractDayHash(c, 3) == code {
		t.Fatal("shared code moved the own hash, or not the day's hash")
	}
	write(t, dir, "d03/main.go", "package main // changed\n")
	if ContractOwnHash(c, 3) == own {
		t.Fatal("the day's own code did not move its own hash")
	}
}

// OwnChangedSince compares the day's directories with a commit: tracked
// changes and untracked files count, Markdown and other paths do not.
func TestOwnChangedSince(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := repo(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	c, err := contract.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		got, err := OwnChangedSince(c, 3, "HEAD")
		if err != nil || got != want {
			t.Fatalf("changed %v, %v; want %v", got, err, want)
		}
	}
	check(false)
	write(t, dir, "lib/grid.go", "package lib // changed\n")
	write(t, dir, "d03/notes.md", "notes\n")
	write(t, dir, "d04/main.go", "package main // changed\n")
	check(false)
	write(t, dir, "d03/fast/extra.go", "package main\n")
	check(true)
	os.Remove(filepath.Join(dir, "d03", "fast", "extra.go"))
	check(false)
	os.Remove(filepath.Join(dir, "d03", "main.go"))
	check(true)
	if _, err := OwnChangedSince(c, 3, "nosuchrev"); err == nil {
		t.Fatal("an unknown rev is not an error")
	}
}
