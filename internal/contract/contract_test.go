package contract

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const toml = `schema = 1
executor = "go"
build = "go build -o bin/aoc ./cmd/aoc"
run = "bin/aoc {day} {part} {input}"

[day.07]
executor = "node"
build = "npm ci && npx tsc"
run = "node dist/d{dd}.js {input} {part}"

[day.12.part.2]
run = "bin/aoc-fast 12 2 {input}"
`

func TestTOMLLayering(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", toml)
	write(t, dir, "Makefile", "ignored:\n")
	c, err := Load(dir)
	if err != nil || c.Form != FormTOML {
		t.Fatal(err)
	}
	cases := []struct {
		day, part        int
		exec, build, run string
	}{
		{1, 1, "go", "go build -o bin/aoc ./cmd/aoc", "bin/aoc 1 1 /in/put.txt"},
		{7, 2, "node", "npm ci && npx tsc", "node dist/d07.js /in/put.txt 2"},
		{12, 1, "go", "go build -o bin/aoc ./cmd/aoc", "bin/aoc 12 1 /in/put.txt"},
		{12, 2, "go", "go build -o bin/aoc ./cmd/aoc", "bin/aoc-fast 12 2 /in/put.txt"},
	}
	for _, tc := range cases {
		p, err := c.Resolve(tc.day, tc.part, "", "/in/put.txt", "")
		if err != nil || p.Executor != tc.exec || p.Build != tc.build || p.Run != tc.run {
			t.Errorf("day %d part %d: %+v %v", tc.day, tc.part, p, err)
		}
	}
	p, _ := c.Resolve(1, 1, "", "/a b/it's.txt", "")
	if p.Run != `bin/aoc 1 1 '/a b/it'\''s.txt'` {
		t.Errorf("quoting: %s", p.Run)
	}
}

func TestTOMLNoExecutor(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", "schema = 1\nrun = \"x\"\n")
	c, _ := Load(dir)
	if _, err := c.Resolve(1, 1, "", "i", ""); !errors.Is(err, ErrNoExecutor) {
		t.Fatal(err)
	}
	write(t, dir, "aoc.toml", "schema = 7\nrun = \"x\"\n")
	if _, err := Load(dir); err == nil {
		t.Fatal("newer schema accepted")
	}
}

func TestMakefileFallback(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Makefile", "AOC_EXECUTOR := go\n\nbuild-d05:\n\tgo build ./d05\n\nrun-d05-p1 run-d05-p2:\n\tgo run ./d05 $(INPUT)\n")
	c, err := Load(dir)
	if err != nil || c.Form != FormMakefile {
		t.Fatal(err)
	}
	p, err := c.Resolve(5, 2, "", "/x/input.txt", "")
	if err != nil || p.Executor != "go" || p.Build != "make --no-print-directory -s build-d05" ||
		p.Run != "make --no-print-directory -s run-d05-p2 INPUT=/x/input.txt" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := c.Resolve(6, 1, "", "i", ""); err == nil {
		t.Fatal("missing target accepted")
	}
	write(t, dir, "Makefile", "run-d01-p1:\n\techo 1\n")
	c, _ = Load(dir)
	if _, err := c.Resolve(1, 1, "", "i", ""); !errors.Is(err, ErrNoExecutor) {
		t.Fatal(err)
	}
}

func TestFindWalksUpForAocToml(t *testing.T) {
	root := t.TempDir()
	write(t, root, "aoc.toml", toml)
	sub := filepath.Join(root, "d05")
	os.MkdirAll(sub, 0o755)
	write(t, sub, "Makefile", "run-d05-p1:\n")
	c, err := Find(sub)
	if err != nil || c.Form != FormTOML || c.Dir != root {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Find(t.TempDir()); !errors.Is(err, ErrNoContract) {
		t.Fatal(err)
	}
}

func TestMakefilePatternRules(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Makefile", "AOC_EXECUTOR := node\n\nbuild-d%:\n\ttrue\n\nrun-d%-p1:\n\t@node x $* $(INPUT)\n")
	c, _ := Load(dir)
	p, err := c.Resolve(9, 1, "", "i", "")
	if err != nil || p.Executor != "node" || p.Build == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := c.Resolve(9, 2, "", "i", ""); err == nil {
		t.Fatal("run-d09-p2 does not exist")
	}
}

// Milestone 4: the optional test stage layers like the other settings and
// falls back to a test-dDD Makefile target.
func TestTestPlan(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", `schema = 1
executor = "go"
run = "bin/d{dd} {part} {input}"
test = "go test ./d{dd}"

[day.07]
executor = "node"
test = "node --test d07/"
`)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := c.TestPlan(3, "", ""); err != nil || p.Run != "go test ./d03" || p.Executor != "go" {
		t.Fatalf("day 3: %+v %v", p, err)
	}
	if p, err := c.TestPlan(7, "", ""); err != nil || p.Run != "node --test d07/" || p.Executor != "node" {
		t.Fatalf("day 7: %+v %v", p, err)
	}

	write(t, dir, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"x\"\n")
	c, _ = Load(dir)
	if _, err := c.TestPlan(3, "", ""); !errors.Is(err, ErrNoTest) {
		t.Fatalf("no test command: %v", err)
	}

	mk := t.TempDir()
	write(t, mk, "Makefile", "AOC_EXECUTOR := go\nrun-d%-p1:\n\ttrue\ntest-d%:\n\tgo test ./...\n")
	c, _ = Load(mk)
	if p, err := c.TestPlan(4, "", ""); err != nil || p.Run != "make --no-print-directory -s test-d04" {
		t.Fatalf("makefile: %+v %v", p, err)
	}
}
