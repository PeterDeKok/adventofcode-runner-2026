package scaffold

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// The template's main has the harness's timing points: read, convert to a
// string, then start, solve and stop (internal/harness: harnessSource), and
// the comment above it says main is replaced.
func TestTemplateMainTimesSolveOnly(t *testing.T) {
	files, err := DayFiles(opts(t, "go"), 7)
	if err != nil {
		t.Fatal(err)
	}
	src := string(files["d07/main.go"])
	order := []string{
		"raw, err := os.ReadFile(os.Args[2])",
		"input := string(raw)",
		"start := time.Now()",
		"answer, err := solve(part, input)",
		"time.Since(start).Nanoseconds()",
	}
	at := 0
	for _, s := range order {
		i := strings.Index(src[at:], s)
		if i < 0 {
			t.Fatalf("main: %q missing or out of order:\n%s", s, src)
		}
		at += i + len(s)
	}
	if strings.Count(src, "string(raw)") != 1 || strings.Contains(src, "solve(part, string(") {
		t.Fatalf("the conversion belongs before start, once:\n%s", src)
	}
	doc := regexp.MustCompile(`(?m)((?:^//.*\n)+)func main\(\) \{`).FindStringSubmatch(src)
	if doc == nil {
		t.Fatalf("no comment directly above func main:\n%s", src)
	}
	for _, w := range []string{`timing = "harness"`, "do not use this", "only the solve call", "aoc warns when main differs from the template"} {
		if !strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(doc[1], "//", "")), " "), w) {
			t.Errorf("main's comment lacks %q:\n%s", w, doc[1])
		}
	}
	if st := CompareMain("main.go", files["d07/main.go"]); st != MainTemplate {
		t.Fatalf("the template's own main: %q", st)
	}
}

// A day's main as a source file around the template's helpers.
func dayMain(main string) []byte {
	return []byte("package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"strconv\"\n\t\"time\"\n)\n\n" +
		"func solve(part int, input string) (int, error) { return len(input) * part, nil }\n\n" + main + "\n")
}

// Invented mains in the shapes the 2026 days have: the older template, the
// string conversion moved before start (d04), start moved before the read
// (d06).
const (
	oldTemplateMain = `func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: d03 PART INPUT")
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
	// Optional: lets the runner separate algorithm time from process startup.
	_, _ = fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		// Shown by aoc as the run's reason (exit status 3: the solution said no).
		_, _ = fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	// The answer is the one write that matters: if it fails, say so by exit status.
	if _, err := fmt.Println(answer); err != nil {
		os.Exit(1)
	}
}`
	stringFirstMain = `func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: d04 PART INPUT")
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
	text := string(input)
	start := time.Now()
	answer, err := solve(part, text)
	_, _ = fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	if _, err := fmt.Println(answer); err != nil {
		os.Exit(1)
	}
}`
	readTimedMain = `func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: d06 PART INPUT")
		os.Exit(2)
	}
	part, err := strconv.Atoi(os.Args[1])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "part:", err)
		os.Exit(2)
	}
	start := time.Now()
	input, err := os.ReadFile(os.Args[2])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	answer, err := solve(part, string(input))
	_, _ = fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "part %d: %v\n", part, err)
		os.Exit(3)
	}
	if _, err := fmt.Println(answer); err != nil {
		os.Exit(1)
	}
}`
)

func TestCompareMain(t *testing.T) {
	files, err := DayFiles(opts(t, "go"), 12)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := string(files["d12/main.go"])
	// Only the day name differs: a solution directory's binary name.
	renamed := strings.Replace(tmpl, `"usage: d12 PART INPUT"`, `"usage: d12-fast PART INPUT"`, 1)
	if renamed == tmpl {
		t.Fatal("no usage line to rename")
	}
	// Comments and blank lines are not main's behaviour.
	stripped := regexp.MustCompile(`(?m)^\s*//.*\n|^\s*\n`).ReplaceAllString(tmpl, "")
	for _, c := range []struct {
		name string
		src  []byte
		want MainState
	}{
		{"identical", files["d12/main.go"], MainTemplate},
		{"day name only", []byte(renamed), MainTemplate},
		{"no comments", []byte(stripped), MainTemplate},
		{"older template", dayMain(oldTemplateMain), MainOlder},
		{"string before start (d04 shape)", dayMain(stringFirstMain), MainEdited},
		{"start before the read (d06 shape)", dayMain(readTimedMain), MainEdited},
		{"no main", []byte("package main\n"), MainUnknown},
	} {
		if got := CompareMain("main.go", c.src); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Every older template version is recognised as one.
	for i, m := range olderMains {
		if got := CompareMain("main.go", dayMain(strings.ReplaceAll(m, "{{.LayoutBin}}", "d02"))); got != MainOlder {
			t.Errorf("older template %d: %q", i, got)
		}
	}
}

// MainNote warns in a harness repo only, names the file, and is quiet for
// the template's main.
func TestMainNote(t *testing.T) {
	o := opts(t, "go")
	if _, err := InitRepo(o); err != nil {
		t.Fatal(err)
	}
	for _, d := range []int{3, 4, 6, 12} {
		if _, err := NewDay(o, d); err != nil {
			t.Fatal(err)
		}
	}
	for d, m := range map[string]string{"d03": oldTemplateMain, "d04": stringFirstMain, "d06": readTimedMain} {
		if err := os.WriteFile(filepath.Join(o.Repo, d, "main.go"), dayMain(m), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	notes := func() map[int]string {
		c, err := contract.Load(o.Repo)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int]string{}
		for _, d := range []int{3, 4, 6, 12, 13} {
			out[d] = MainNote(c, d, "")
		}
		return out
	}
	for d, n := range notes() {
		if n != "" {
			t.Errorf("process timing, day %d: %q (main is what runs there)", d, n)
		}
	}
	toml := filepath.Join(o.Repo, "aoc.toml")
	b, _ := os.ReadFile(toml)
	on := strings.Replace(string(b), `# timing = "harness"`, `timing = "harness"`, 1)
	if on == string(b) {
		t.Fatal("no timing line in the repo template")
	}
	os.WriteFile(toml, []byte(on), 0o644)
	want := map[int]string{
		3:  "d03/main.go: " + MainOlderNote,
		4:  "d04/main.go: " + MainEditedNote,
		6:  "d06/main.go: " + MainEditedNote,
		12: "",
		13: "", // no code yet
	}
	got := notes()
	for d, w := range want {
		if got[d] != w {
			t.Errorf("harness, day %d: %q, want %q", d, got[d], w)
		}
	}
}
