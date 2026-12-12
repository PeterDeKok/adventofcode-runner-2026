package scaffold

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// MainState is how a Go day's func main compares with the day template's.
type MainState string

const (
	// MainUnknown: no verdict (no single func main, or it does not parse).
	MainUnknown MainState = ""
	// MainTemplate: the current template's main.
	MainTemplate MainState = "template"
	// MainOlder: an older template version's main (update suggested).
	MainOlder MainState = "older"
	// MainEdited: none of the template versions (a hand edit).
	MainEdited MainState = "edited"
)

// olderMains are the Go day template's earlier mains, newest first, so a
// day scaffolded before a template change reads as "older template", not
// as a hand edit. Add the outgoing main here whenever the template's main
// changes. {{.LayoutBin}} is normalised away like the day name.
var olderMains = []string{
	// Until 2026-12-12: the string conversion inside the timing.
	`func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: {{.LayoutBin}} PART INPUT")
		os.Exit(2)
	}
	part, err := strconv.Atoi(os.Args[1])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "part:", err)
		os.Exit(2)
	}
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	answer, err := solve(part, string(input))
	_, _ = fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	if _, err := fmt.Println(answer); err != nil {
		os.Exit(1)
	}
}`,
	// solve without an error result, the answer write checked.
	`func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: {{.LayoutBin}} PART INPUT")
		os.Exit(2)
	}
	part, err := strconv.Atoi(os.Args[1])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "part:", err)
		os.Exit(2)
	}
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	answer := solve(part, string(input))
	_, _ = fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if _, err := fmt.Println(answer); err != nil {
		os.Exit(1)
	}
}`,
	// The first template.
	`func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: {{.LayoutBin}} PART INPUT")
		os.Exit(2)
	}
	part, err := strconv.Atoi(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "part:", err)
		os.Exit(2)
	}
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	answer := solve(part, string(input))
	fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	fmt.Println(answer)
}`,
}

// The day name in the usage line ("usage: d07 PART INPUT", a solution's
// "d07-fast"), the only per-day text of main.
var usageRe = regexp.MustCompile(`"usage: [^"\s]* PART INPUT"`)

// normalMain is a func main as compared: gofmt's layout without comments
// or blank lines, and the day name in the usage line replaced.
func normalMain(fset *token.FileSet, d *ast.FuncDecl) string {
	c := *d
	c.Doc = nil
	var buf bytes.Buffer
	if err := (&printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}).Fprint(&buf, fset, &c); err != nil {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return usageRe.ReplaceAllString(strings.Join(lines, "\n"), `"usage: BIN PART INPUT"`)
}

// mainOf parses src and returns its normalised func main ("" none).
func mainOf(name string, src []byte) string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "main" {
			return normalMain(fset, fd)
		}
	}
	return ""
}

// templateMains are the normalised mains: the current template's first,
// then the older ones (embedded, so worked out once).
var templateMains = sync.OnceValues(func() (current string, older []string) {
	files, err := renderFiles("templates/go/day", data{Year: 2000, Day: 1, DD: "01", Layout: "d01", LayoutBin: "d01"})
	if err == nil {
		for _, f := range files {
			if f.rel == "main.go" {
				current = mainOf(f.rel, f.body)
			}
		}
	}
	for _, m := range olderMains {
		if n := mainOf("older.go", []byte("package main\n\n"+m+"\n")); n != "" {
			older = append(older, n)
		}
	}
	return current, older
})

// CompareMain compares one func main's source file with the template
// versions.
func CompareMain(name string, src []byte) MainState {
	m := mainOf(name, src)
	if m == "" {
		return MainUnknown
	}
	current, older := templateMains()
	if m == current {
		return MainTemplate
	}
	for _, o := range older {
		if m == o {
			return MainOlder
		}
	}
	return MainEdited
}

// GoMainState compares the func main of the Go package in dir with the
// template versions, and names the file that declares it. A package with
// no main, or more than one (files for other build tags), gets no verdict.
func GoMainState(dir string) (MainState, string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return MainUnknown, ""
	}
	var file string
	var src []byte
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || mainOf(n, b) == "" {
			continue
		}
		if file != "" {
			return MainUnknown, ""
		}
		file, src = n, b
	}
	if file == "" {
		return MainUnknown, ""
	}
	return CompareMain(file, src), file
}

// The warnings MainNote words, after the file's path.
const (
	MainEditedNote = "main differs from the template: with timing = harness it is not used for timing"
	MainOlderNote  = "main is from an older template (update suggested): with timing = harness it is not used for timing"
)

// MainNote is the warning for a solution's func main in a repo that times
// Go solutions with the harness (aoc.toml timing = "harness"): there aoc
// replaces main for speed runs and benchmarks, so a main that differs
// from the template's suggests a timing change that does nothing. "" when
// main is the template's, when the harness does not apply (not Go, other
// timing: main is then what runs) or when there is no verdict. Never a
// block: the views and aoc run show it as a warning.
func MainNote(c *contract.Contract, day int, solution string) string {
	if c == nil || !goHarness(c, day, solution) {
		return ""
	}
	rel := c.SolutionDir(day, solution)
	st, file := GoMainState(filepath.Join(c.Dir, rel))
	where := path.Join(filepath.ToSlash(rel), file) + ": "
	switch st {
	case MainEdited:
		return where + MainEditedNote
	case MainOlder:
		return where + MainOlderNote
	}
	return ""
}

// goHarness reports whether either part of the solution is a Go solution
// the contract times with the harness.
func goHarness(c *contract.Contract, day int, solution string) bool {
	for part := 1; part <= 2; part++ {
		p, err := c.Resolve(day, part, solution, "input", contract.ModeSpeed)
		if err == nil && p.Timing == contract.TimingHarness && p.Executor == "go" {
			return true
		}
	}
	return false
}
