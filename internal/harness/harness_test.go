package harness

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
)

// template is an invented solution shaped like the scaffolded Go day: a
// solve, and a main that reads the input, times solve and prints.
const template = `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func solve(part int, input string) (int, error) {
	sum := 0
	for _, f := range strings.Fields(input) {
		n, err := strconv.Atoi(f)
		if err != nil {
			return 0, err
		}
		sum += n
	}
	if part == 2 {
		sum *= 2
	}
	return sum, nil
}

func main() {
	part, _ := strconv.Atoi(os.Args[1])
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	answer, err := solve(part, string(input))
	fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	fmt.Println(answer)
}
`

const tomlHarness = "schema = 1\nexecutor = \"go\"\ntiming = \"harness\"\nbuild = 'go build -tags \"{tags}\" -o bin/{bin} ./{dir}'\nrun = \"bin/{bin} {part} {input}\"\n"

// repo writes an invented solutions repo: aoc.toml, go.mod and the files
// of day 1 (d01/<name>).
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("aoc.toml", tomlHarness)
	write("go.mod", "module example.com/invented\n\ngo 1.27\n")
	for n, s := range files {
		write("d01/"+n, s)
	}
	return dir
}

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
}

type outcome struct {
	applied Applied
	build   executor.Result
	run     executor.Result
}

// run applies the harness to day 1 in speed mode, builds and runs it
// natively with a report channel, as the runner does.
func run(t *testing.T, dir string, part int, input string) outcome {
	t.Helper()
	c, err := contract.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(t.TempDir(), "input.txt")
	os.WriteFile(in, []byte(input), 0o644)
	plan, err := c.Resolve(1, part, "", in, contract.ModeSpeed)
	if err != nil {
		t.Fatal(err)
	}
	var s Session
	t.Cleanup(s.Close)
	a := s.Apply(c, plan, 1, part, "", contract.ModeSpeed, in, Where{})
	ex := executor.Native{}
	ctx := context.Background()
	o := outcome{applied: a}
	o.build = ex.Run(ctx, executor.Spec{Executor: "go", Dir: dir, Command: a.Plan.Build, Timeout: 2 * time.Minute, Phase: "build"})
	if o.build.Err != nil {
		t.Fatalf("build: %v\n%s", o.build.Err, o.build.Stderr)
	}
	tok := ""
	if a.Active {
		tok = report.NewToken()
	}
	o.run = ex.Run(ctx, executor.Spec{Executor: "go", Dir: dir, Command: a.Plan.Run, Timeout: time.Minute, Phase: "run", Report: tok})
	return o
}

func TestHarnessTimesSolveOnly(t *testing.T) {
	needGo(t)
	dir := repo(t, map[string]string{"main.go": template})
	o := run(t, dir, 2, "1 2 3\n")
	if !o.applied.Active || o.applied.Note != "" {
		t.Fatalf("not applied: %+v", o.applied)
	}
	if o.run.Err != nil || executor.Answer(o.run.Stdout) != "12" {
		t.Fatalf("run: %v %q %s", o.run.Err, o.run.Stdout, o.run.Stderr)
	}
	if !o.run.HasSolve || o.run.Solve <= 0 || o.run.Solve >= o.run.Wall {
		t.Fatalf("solve %v (has %v), wall %v", o.run.Solve, o.run.HasSolve, o.run.Wall)
	}
	// The harness replaces the solution's main: its timing line is not printed.
	if strings.Contains(string(o.run.Stderr), "aoc_timing_ns") {
		t.Fatalf("the solution's main ran: %s", o.run.Stderr)
	}
	// Nothing was written into the repo but the solution's own build output.
	var extra []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if !d.IsDir() && !strings.HasPrefix(rel, "bin"+string(filepath.Separator)) && rel != "aoc.toml" && rel != "go.mod" && rel != filepath.Join("d01", "main.go") {
			extra = append(extra, rel)
		}
		return nil
	})
	if len(extra) > 0 {
		t.Fatalf("files written into the repo: %v", extra)
	}
}

func TestHarnessErrorExitsThree(t *testing.T) {
	needGo(t)
	dir := repo(t, map[string]string{"main.go": template})
	o := run(t, dir, 1, "1 x\n")
	if o.run.ExitCode != 3 || !strings.Contains(string(o.run.Stderr), "part 1: strconv.Atoi") {
		t.Fatalf("exit %d, stderr %q", o.run.ExitCode, o.run.Stderr)
	}
}

// Names a solution might use for itself never clash with the harness: a
// package-level start, answer, t0, harness, main2, an init, package-level
// variables named after the packages the harness imports (with none of
// those imported anywhere), a file named like the harness's pattern, and
// main called from elsewhere.
func TestHarnessNameCollisions(t *testing.T) {
	needGo(t)
	files := map[string]string{
		"main.go": `package main

var (
	fmt     = "not the package"
	os      = 7
	strconv = []int{1}
	strings = map[string]int{}
	time    = struct{ x int }{3}
	start   = 1
	answer  = 2
	t0      = 3
	harness = "mine"
	input   = "global"
	part    = 9
)

var inited bool

func init() { inited = true }

func main2() int { return start + answer + t0 }

func solve(part int, input string) (string, error) {
	if !inited {
		return "", nil
	}
	_ = fmt; _ = os; _ = strconv; _ = strings; _ = time; _ = harness
	return "ok-" + input[:1], nil
}

func main() {
	println(main2())
	again()
}
`,
		"again.go": `package main

var depth int

// again calls main from another file: main is renamed here too.
func again() {
	if depth++; depth < 2 {
		main()
	}
}
`,
		// A solution file that looks like the harness's (another hash).
		"zz_aocharness_0123456789ab.go": "package main\n\nfunc aocHarness_0123456789ab_main() {}\n",
	}
	dir := repo(t, files)
	o := run(t, dir, 1, "xyz\n")
	if !o.applied.Active || o.run.Err != nil || executor.Answer(o.run.Stdout) != "ok-x" || !o.run.HasSolve {
		t.Fatalf("applied %+v, run %v %q %q", o.applied, o.run.Err, o.run.Stdout, o.run.Stderr)
	}
}

// A file already named as the harness file would be (or any text naming
// its identifiers) makes the generator pick the next hash.
func TestHarnessIDAvoidsExistingNames(t *testing.T) {
	needGo(t)
	dir := repo(t, map[string]string{"main.go": template})
	pkg := filepath.Join(dir, "d01")
	tg := Target{Dir: pkg, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
	g1, err := Generate(tg)
	if err != nil {
		t.Fatal(err)
	}
	// Excluded from the build, so the sources (and their hash) stay the same.
	os.WriteFile(filepath.Join(pkg, g1.File), []byte("//go:build ignore\n\npackage main\n"), 0o644)
	g2, err := Generate(tg)
	if err != nil {
		t.Fatal(err)
	}
	if g2.ID == g1.ID {
		t.Fatalf("same ID %s although %s exists", g2.ID, g1.File)
	}
	// A test file mentioning the second name pushes it on again.
	os.WriteFile(filepath.Join(pkg, "x_test.go"), []byte("package main\n\n// see aocHarness_"+g2.ID+"_origMain\n"), 0o644)
	g3, err := Generate(tg)
	if err != nil {
		t.Fatal(err)
	}
	if g3.ID == g2.ID || g3.ID == g1.ID {
		t.Fatalf("IDs %s %s %s", g1.ID, g2.ID, g3.ID)
	}
	// The same sources give the same ID (the build cache can be reused).
	if g4, _ := Generate(tg); g4.ID != g3.ID {
		t.Fatalf("not deterministic: %s %s", g3.ID, g4.ID)
	}
	o := run(t, dir, 1, "4 5\n")
	if executor.Answer(o.run.Stdout) != "9" || !o.run.HasSolve {
		t.Fatalf("run %q %v", o.run.Stdout, o.run.HasSolve)
	}
}

func TestGeneratedNamesArePrefixed(t *testing.T) {
	dir := repo(t, map[string]string{"main.go": template})
	g, err := Generate(Target{Dir: filepath.Join(dir, "d01"), GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.ID) != 12 || g.File != "zz_aocharness_"+g.ID+".go" {
		t.Fatalf("id %q file %q", g.ID, g.File)
	}
	h := string(g.Sources[g.File])
	for _, imp := range []string{"fmt", "os", "strconv", "strings", "time"} {
		if !strings.Contains(h, "aocHarness_"+g.ID+"_"+imp+" \""+imp+"\"") {
			t.Errorf("import %s not aliased:\n%s", imp, h)
		}
	}
	m := string(g.Sources["main.go"])
	if !strings.Contains(m, "func aocHarness_"+g.ID+"_origMain() {") || strings.Contains(m, "func main()") {
		t.Fatalf("main not renamed:\n%s", m)
	}
	// Byte for byte the same apart from the name: line numbers hold.
	if strings.Count(m, "\n") != strings.Count(template, "\n") || strings.Replace(m, "aocHarness_"+g.ID+"_origMain", "main", 1) != template {
		t.Fatal("the rewritten file differs beyond the rename")
	}
	ov := string(g.Overlay("/work/d01", "/work/.aoc-harness-"+g.ID+"/src", nil))
	for _, want := range []string{`"/work/d01/main.go": "/work/.aoc-harness-` + g.ID + `/src/main.go"`, `"/work/d01/` + g.File + `"`} {
		if !strings.Contains(ov, want) {
			t.Fatalf("overlay lacks %s:\n%s", want, ov)
		}
	}
}

// A local variable named main is not the package's main.
func TestRenameLeavesLocalMain(t *testing.T) {
	src := strings.Replace(template, "func main() {", "func helper() int {\n\tmain := func() int { return 1 }\n\treturn main()\n}\n\nfunc main() {", 1)
	dir := repo(t, map[string]string{"main.go": src})
	g, err := Generate(Target{Dir: filepath.Join(dir, "d01"), GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	m := string(g.Sources["main.go"])
	if !strings.Contains(m, "\treturn main()") || strings.Count(m, "aocHarness_") != 1 {
		t.Fatalf("rewrote the local main:\n%s", m)
	}
}

func TestSolveSignature(t *testing.T) {
	ok := []string{
		"func solve(part int, input string) (int, error) { return 0, nil }",
		"func solve(p int, in string) (answer string, err error) { return \"\", nil }",
		"func solve(int, string) (struct{ A, B int }, error) { return struct{ A, B int }{}, nil }",
		"func solve(part int, input string) ([]int, error) { return nil, nil }",
	}
	bad := []string{
		"",
		"func solve(input string, part int) (int, error) { return 0, nil }",
		"func solve(part int, input string) int { return 0 }",
		"func solve(part int, input string) (error, int) { return nil, 0 }",
		"func solve(part int, input ...string) (int, error) { return 0, nil }",
		"func solve(part int, input []byte) (int, error) { return 0, nil }",
		"func solve[T any](part int, input string) (T, error) { var z T; return z, nil }",
		"var solve = func(part int, input string) (int, error) { return 0, nil }",
		"type T struct{}\n\nfunc (T) solve(part int, input string) (int, error) { return 0, nil }",
		"func solve(part int, input string) (int, error, bool) { return 0, nil, false }",
	}
	for i, s := range append(ok, bad...) {
		dir := repo(t, map[string]string{"main.go": "package main\n\n" + s + "\n\nfunc main() {}\n"})
		_, err := Generate(Target{Dir: filepath.Join(dir, "d01"), GOOS: "linux", GOARCH: "amd64"})
		if want := i < len(ok); (err == nil) != want {
			t.Errorf("%q: err %v", s, err)
		}
		if i >= len(ok) && !errors.Is(err, ErrNoSolve) {
			t.Errorf("%q: %v, want ErrNoSolve", s, err)
		}
	}
	// Go's own types redeclared: no harness.
	dir := repo(t, map[string]string{"main.go": "package main\n\ntype error = int\n\nfunc solve(part int, input string) (int, error) { return 0, 0 }\n\nfunc main() {}\n"})
	if _, err := Generate(Target{Dir: filepath.Join(dir, "d01"), GOOS: "linux", GOARCH: "amd64"}); err == nil {
		t.Error("a package redeclaring error got a harness")
	}
}

// Files are picked as go build picks them: build tags and _test files.
func TestBuildConstraints(t *testing.T) {
	files := map[string]string{
		"main.go":    "package main\n\nfunc main() {}\n",
		"speed.go":   "//go:build !DEBUG\n\npackage main\n\nfunc solve(part int, input string) (int, error) { return 1, nil }\n",
		"debug.go":   "//go:build DEBUG\n\npackage main\n\nfunc solve(part int, input string) (int, error) { return 2, nil }\n",
		"x_test.go":  "package main\n\nfunc solve() {}\n",
		"other.txt":  "func solve() {}",
		"windows.go": "//go:build windows\n\npackage main\n\nfunc solve() {}\n",
	}
	dir := repo(t, files)
	for _, tags := range []string{"", "DEBUG"} {
		if _, err := Generate(Target{Dir: filepath.Join(dir, "d01"), Tags: tags, GOOS: "linux", GOARCH: "amd64"}); err != nil {
			t.Errorf("tags %q: %v", tags, err)
		}
	}
}

func TestApplyFallsBack(t *testing.T) {
	cases := []struct {
		name, toml, mode, note string
		files                  map[string]string
		active                 bool
	}{
		{"harness", tomlHarness, contract.ModeSpeed, "", map[string]string{"main.go": template}, true},
		{"process contract", strings.Replace(tomlHarness, "timing = \"harness\"\n", "", 1), contract.ModeSpeed, "", map[string]string{"main.go": template}, false},
		{"debug mode", tomlHarness, contract.ModeDebug, "", map[string]string{"main.go": template}, false},
		{"no solve", tomlHarness, contract.ModeSpeed, "no func solve", map[string]string{"main.go": "package main\n\nfunc main() {}\n"}, false},
		{"node", strings.Replace(tomlHarness, `"go"`, `"node"`, 1), contract.ModeSpeed, "Go solutions only", map[string]string{"main.go": template}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := repo(t, tc.files)
			os.WriteFile(filepath.Join(dir, "aoc.toml"), []byte(tc.toml), 0o644)
			c, err := contract.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := c.Resolve(1, 1, "", "/in", tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			var s Session
			defer s.Close()
			a := s.Apply(c, plan, 1, 1, "", tc.mode, "/in", Where{Guest: "/work"})
			if a.Active != tc.active || !strings.Contains(a.Note, tc.note) || (tc.note == "" && a.Note != "") {
				t.Fatalf("active %v note %q", a.Active, a.Note)
			}
			if !a.Active && a.Plan != plan {
				t.Fatalf("plan changed: %+v", a.Plan)
			}
			if a.Active {
				// In a guest: everything under /work, through Spec.Aux.
				if !strings.Contains(a.Plan.Build, "/work/d01") || !strings.HasPrefix(a.Plan.Build, "( go build") ||
					a.Plan.BuildKey == plan.BuildKey || len(a.Aux) != 3 {
					t.Fatalf("plan %+v aux %d", a.Plan, len(a.Aux))
				}
				for n := range a.Aux {
					if !strings.HasPrefix(n, ".aoc-harness-") {
						t.Fatalf("aux %s", n)
					}
				}
				if !strings.HasSuffix(a.Plan.Run, "; "+plan.Run) {
					t.Fatalf("run %q does not fall back to %q", a.Plan.Run, plan.Run)
				}
			}
		})
	}
}

// A harness that does not compile (never expected; here a broken
// generator) leaves the solution's own binary to run, timed as a process.
func TestHarnessBuildFailureFallsBack(t *testing.T) {
	needGo(t)
	defer func(g func(string) []byte) { generate = g }(generate)
	generate = func(id string) []byte { return []byte("package main\n\nfunc main() { undefinedThing() }\n") }
	dir := repo(t, map[string]string{"main.go": template})
	o := run(t, dir, 1, "1 2\n")
	if !o.applied.Active || !strings.Contains(string(o.build.Stderr), BuildFailed) {
		t.Fatalf("applied %v, build stderr %s", o.applied.Active, o.build.Stderr)
	}
	if o.run.Err != nil || executor.Answer(o.run.Stdout) != "3" || o.run.HasSolve || !strings.Contains(string(o.run.Stderr), "aoc_timing_ns") {
		t.Fatalf("run %v %q %q solve %v", o.run.Err, o.run.Stdout, o.run.Stderr, o.run.HasSolve)
	}
}
