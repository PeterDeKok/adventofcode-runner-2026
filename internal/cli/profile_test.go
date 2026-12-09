package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// profileRepo is an invented Go solutions repo for the fake puzzle, with
// a solve heavy enough for the CPU profiler.
func profileRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"aoc.toml": "schema = 1\nexecutor = \"go\"\nbuild = 'go build -o bin/{bin} ./{dir}'\nrun = \"bin/{bin} {part} {input}\"\n",
		"go.mod":   "module example.com/invented\n\ngo 1.27\n",
		"d02/main.go": `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func parse(input string) []int {
	var out []int
	for _, f := range strings.Fields(input) {
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

func solve(part int, input string) (int, error) {
	sum := 0
	for range 200 {
		sum = 0
		for _, n := range parse(input) {
			sum += n
		}
	}
	if part == 2 {
		sum *= 2
	}
	return sum, nil
}

func main() {
	part, _ := strconv.Atoi(os.Args[1])
	b, _ := os.ReadFile(os.Args[2])
	a, _ := solve(part, string(b))
	fmt.Println(a)
}
`,
	}
	for n, s := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	return dir
}

func TestProfileCommand(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	repo := profileRepo(t)
	if _, _, code := h.run("fetch", "2"); code != 0 {
		t.Fatal("fetch")
	}
	out, e, code := h.run("run", "2", "-repo", repo, "-q")
	if code != 0 {
		t.Fatalf("run: %s %s", out, e)
	}
	answer := strings.Fields(strings.TrimPrefix(out, "day 2 part 1: "))[0]

	out, e, code = h.run("profile", "2", "-repo", repo, "-samples", "10")
	if code != 0 {
		t.Fatalf("profile: %d\n%s\n%s", code, out, e)
	}
	for _, want := range []string{
		"profile of 2026 day 2 part 1 (main) · your input — this machine (native), not a benchmark",
		"repeatability  consistent", "profiled, not a benchmark", "heaviest paths:", "solve",
		"baseline: none: not a git repository: no committed code; no earlier profile run of this part", "report: /",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	// Never the answer, never the input.
	if regexp.MustCompile(`\b` + regexp.QuoteMeta(answer) + `\b`).MatchString(out + e) {
		t.Fatalf("the answer %s was printed:\n%s\n%s", answer, out, e)
	}
	report := strings.TrimSpace(out[strings.LastIndex(out, "report: ")+len("report: "):])
	if st, err := os.Stat(report); err != nil || !filepath.IsAbs(report) || st.Size() == 0 {
		t.Fatalf("report %q: %v", report, err)
	}
	// The run list shows it as a profile run.
	if out, _, _ := h.run("runs", "2"); !strings.Contains(out, "profile") {
		t.Fatalf("runs:\n%s", out)
	}
	// The second profile is compared with the first.
	out, _, code = h.run("profile", "2", "-repo", repo, "-samples", "10", "-p", "1")
	if code != 0 || !strings.Contains(out, "baseline: the previous profile run of the part") || !strings.Contains(out, "diff: solve per call") {
		t.Fatalf("second profile:\n%s", out)
	}
	if _, e, code := h.run("profile", "2", "-repo", repo, "-samples", "0"); code != 2 || !strings.Contains(e, "-samples") {
		t.Fatalf("-samples 0: %d %s", code, e)
	}
}

func TestProfileRefusesNode(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Minute))
	repo, _ := filepath.Abs(filepath.Join("..", "..", "examples", "node-toml"))
	if _, _, code := h.run("fetch", "2"); code != 0 {
		t.Fatal("fetch")
	}
	if _, e, code := h.run("profile", "2", "-repo", repo); code == 0 || !strings.Contains(e, "profiling is not supported for executor node") {
		t.Fatalf("node: %d %s", code, e)
	}
}

// The daemon runs it like run (its dev VM, the command slot; the
// dashboard's command bar can send it), and it completes like one.
func TestProfileIsARunCommand(t *testing.T) {
	if !RunsCode([]string{"profile", "3"}) {
		t.Fatal("profile does not run code")
	}
	var names, flags []string
	for _, c := range Complete("prof", CompleteCtx{}) {
		names = append(names, c.Text)
	}
	for _, c := range Complete("profile -sa", CompleteCtx{}) {
		flags = append(flags, c.Text)
	}
	if strings.Join(names, ",") != "profile " || strings.Join(flags, ",") != "profile -samples " {
		t.Fatalf("completion %v %v", names, flags)
	}
}
