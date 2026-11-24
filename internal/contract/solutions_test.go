package contract

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSolutionsAndLayers(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "aoc.toml"), `schema = 1
executor = "go"
build = "go build -o bin/{bin} ./{dir}"
run = "bin/{bin} {part} {input}"
test = "go test ./{dir}"
[day.03]
test = "go test -short ./{dir}"
run = "root-day-run {part}"
[day.03.solution.bitset]
`)
	writeFile(t, filepath.Join(dir, "d03", "aoc.toml"), `schema = 1
run = "bin/{bin} {part} {input}"
bench = "fast"
[part.2]
executor = "node"
[solution.fast]
[solution.fast.part.2]
run = "bin/{bin} --two {input}"
`)
	os.MkdirAll(filepath.Join(dir, "d03", "fast"), 0o755)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Solutions(3); !slices.Equal(got, []string{"main", "bitset", "fast"}) {
		t.Fatalf("solutions: %v", got)
	}
	if got, _ := c.Solutions(4); !slices.Equal(got, []string{"main"}) {
		t.Fatalf("a day without declarations: %v", got)
	}

	// main: the day file's run wins over root [day.03]'s (both exist).
	p, err := c.Resolve(3, 1, "", "/in put", "")
	if err != nil || p.Build != "go build -o bin/d03 ./d03" || p.Run != "bin/d03 1 '/in put'" {
		t.Fatalf("main: %+v %v", p, err)
	}
	// fast part 2: its own directory, the solution part's run, the day part's executor.
	p, err = c.Resolve(3, 2, "fast", "/in", "")
	if err != nil || p.Build != "go build -o bin/d03-fast ./d03/fast" || p.Run != "bin/d03-fast --two /in" || p.Executor != "node" {
		t.Fatalf("fast: %+v %v", p, err)
	}
	r, _ := c.Settings(3, 2, "fast")
	want := map[string]string{"executor": "d03/aoc.toml [part.2]", "build": "aoc.toml", "run": "d03/aoc.toml [solution.fast.part.2]", "test": "aoc.toml [day.03]"}
	for k, v := range want {
		if r.From[k] != v {
			t.Errorf("%s from %q, want %q", k, r.From[k], v)
		}
	}
	if b, _ := c.BenchSolution(3); b != "fast" {
		t.Fatalf("bench: %s", b)
	}
	if b, _ := c.BenchSolution(4); b != "main" {
		t.Fatalf("bench default: %s", b)
	}
	tp, _ := c.TestPlan(3, "fast", "")
	if tp.Run != "go test -short ./d03/fast" {
		t.Fatalf("test plan: %+v", tp)
	}

	// Declared but its directory is missing; not declared at all.
	if _, err := c.Resolve(3, 1, "bitset", "/in", ""); err == nil || !strings.Contains(err.Error(), "d03/bitset does not exist") {
		t.Fatalf("missing dir: %v", err)
	}
	if _, err := c.Resolve(3, 1, "nope", "/in", ""); err == nil || !strings.Contains(err.Error(), "declared: main, bitset, fast") {
		t.Fatalf("unknown: %v", err)
	}
}

// An older managed repo hard-codes d{dd}: an extra solution would run main.
func TestExtraSolutionMustNotRunMain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "aoc.toml"), "schema = 1\nexecutor = \"go\"\nbuild = \"go build -o bin/d{dd} ./d{dd}\"\nrun = \"bin/d{dd} {part} {input}\"\n")
	writeFile(t, filepath.Join(dir, "d01", "aoc.toml"), "schema = 1\n[solution.fast]\n")
	c, _ := Load(dir)
	if _, err := c.Resolve(1, 1, "fast", "/in", ""); !errors.Is(err, ErrSameAsMain) {
		t.Fatalf("got %v", err)
	}
	// Its own commands fix it.
	writeFile(t, filepath.Join(dir, "d01", "aoc.toml"), "schema = 1\n[solution.fast]\nbuild = \"go build -o bin/d01-fast ./d01/fast\"\nrun = \"bin/d01-fast {part} {input}\"\n")
	c, _ = Load(dir)
	if p, err := c.Resolve(1, 1, "fast", "/in", ""); err != nil || p.Run != "bin/d01-fast 1 /in" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestSolutionNamesAndBenchPin(t *testing.T) {
	for _, bad := range []string{"main", "all", "Fast", "a b", "-x", strings.Repeat("a", 33)} {
		if CheckSolutionName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "aoc.toml"), "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n[day.02]\nbench = \"ghost\"\n[day.02.solution.Bad]\n")
	c, _ := Load(dir)
	if _, err := c.Solutions(2); err == nil {
		t.Fatal("bad name accepted")
	}
	writeFile(t, filepath.Join(dir, "aoc.toml"), "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n[day.02]\nbench = \"ghost\"\n")
	c, _ = Load(dir)
	if _, err := c.BenchSolution(2); err == nil {
		t.Fatal("undeclared bench pin accepted")
	}
	// A day file needs a schema.
	writeFile(t, filepath.Join(dir, "d02", "aoc.toml"), "[solution.x]\n")
	c, _ = Load(dir)
	if _, err := c.Solutions(2); err == nil {
		t.Fatal("day file without schema accepted")
	}
}

func TestMakefileSolutions(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Makefile"), "AOC_EXECUTOR := go\nrun-d05-p1 run-d05-p2:\n\ttrue\nrun-d05-p1-fast:\n\ttrue\nbuild-d05-fast:\n\ttrue\n")
	c, _ := Load(dir)
	if got, _ := c.Solutions(5); !slices.Equal(got, []string{"main", "fast"}) {
		t.Fatalf("%v", got)
	}
	p, err := c.Resolve(5, 1, "fast", "/in", "")
	if err != nil || !strings.Contains(p.Run, "run-d05-p1-fast") || !strings.Contains(p.Build, "build-d05-fast") {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := c.Resolve(5, 2, "fast", "/in", ""); err == nil {
		t.Fatal("missing target accepted")
	}
}

func TestDayFilesStayInsideTheRepo(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{`layout = "../x{dd}"`, `layout = "/etc/d{dd}"`, `solution_dir = "{daydir}/../../{solution}"`} {
		writeFile(t, filepath.Join(dir, "aoc.toml"), "schema = 1\nrun = \"x\"\n"+bad+"\n")
		if _, err := Load(dir); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	// Untrusted checkouts: a linked day directory is refused.
	writeFile(t, filepath.Join(dir, "aoc.toml"), "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "aoc.toml"), "schema = 1\n[solution.x]\n")
	if err := os.Symlink(outside, filepath.Join(dir, "d01")); err != nil {
		t.Fatal(err)
	}
	c, _ := Load(dir)
	c.NoLinks = true
	if _, err := c.Solutions(1); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("linked day dir: %v", err)
	}
}
