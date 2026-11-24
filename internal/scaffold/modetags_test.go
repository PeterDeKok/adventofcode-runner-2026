package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// New Go repos build with the mode's tags; their commands resolve per mode.
func TestGoTemplateTakesTheMode(t *testing.T) {
	o := opts(t, "go")
	if _, err := InitRepo(o); err != nil {
		t.Fatal(err)
	}
	c, err := contract.Load(o.Repo)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Resolve(5, 1, "", "/in", contract.ModeDraw)
	if err != nil || p.Build != `go build -tags "DEBUG,DRAW" -o bin/d05 ./d05` {
		t.Fatalf("draw build: %q %v", p.Build, err)
	}
	if tp, _ := c.TestPlan(5, "", contract.ModeDebug); tp.Run != `go test -tags "DEBUG" ./d05` {
		t.Fatalf("test: %q", tp.Run)
	}
	if NeedsModeTags(o.Repo) {
		t.Fatal("a new repo needs nothing")
	}
}

// An older repo's go build gets -tags "{tags}" only when asked, in either
// TOML string style, keeping the rest of the file (comments, tables, other
// commands) as it was.
func TestAddModeTags(t *testing.T) {
	repo := t.TempDir()
	orig := `# my repo
schema = 1
executor = "go"
build = "go build -o bin/{bin} ./{dir}"   # fast enough
run = "bin/{bin} {part} {input}"
test = 'go test ./{dir}'

[day.07]
build = "go build -o bin/x ./x"
`
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte(orig), 0o644)
	if !NeedsModeTags(repo) {
		t.Fatal("an older go build needs the tags")
	}
	changed, err := AddModeTags(repo)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, "aoc.toml"))
	want := strings.NewReplacer(
		`build = "go build -o bin/{bin} ./{dir}"`, `build = "go build -tags \"{tags}\" -o bin/{bin} ./{dir}"`,
		`test = 'go test ./{dir}'`, `test = 'go test -tags "{tags}" ./{dir}'`,
	).Replace(orig)
	if string(b) != want {
		t.Fatalf("got\n%s\nwant\n%s", b, want)
	}
	c, err := contract.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := c.Resolve(1, 1, "", "/in", contract.ModeDebug); p.Build != `go build -tags "DEBUG" -o bin/d01 ./d01` {
		t.Fatalf("resolved: %q", p.Build)
	}
	if NeedsModeTags(repo) {
		t.Fatal("still needs tags")
	}
	if changed, err := AddModeTags(repo); changed || err != nil {
		t.Fatalf("twice: %v %v", changed, err)
	}
	// Not Go, or tags of its own: nothing to offer.
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"node\"\nrun = \"node {dir}/main.ts\"\n"), 0o644)
	if NeedsModeTags(repo) {
		t.Fatal("node has no build")
	}
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"go\"\nbuild = \"go build -tags fast -o x .\"\nrun = \"x\"\n"), 0o644)
	if changed, _ := AddModeTags(repo); changed || NeedsModeTags(repo) {
		t.Fatal("a build with its own -tags is left alone")
	}
}
