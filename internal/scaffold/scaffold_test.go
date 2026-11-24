package scaffold

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

func opts(t *testing.T, lang string) Options {
	return Options{Repo: filepath.Join(t.TempDir(), "adventofcode-2026"), Lang: lang, Layout: "d{dd}", Year: 2026}
}

func TestInitRepoAndNewDayNeverOverwrite(t *testing.T) {
	for _, lang := range Langs {
		t.Run(lang, func(t *testing.T) {
			o := opts(t, lang)
			files, err := InitRepo(o)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string][]string{
				"go":   {".gitignore", "README.md", "aoc.toml", "go.mod"},
				"node": {".gitignore", "README.md", "aoc.toml", "package.json"},
			}[lang]
			if strings.Join(files, " ") != strings.Join(want, " ") {
				t.Fatalf("created %v, want %v", files, want)
			}
			c, err := contract.Load(o.Repo)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Resolve(5, 1, "", "/tmp/in", ""); err != nil {
				t.Fatalf("contract does not resolve: %v", err)
			}
			if _, err := c.TestPlan(5, "", ""); err != nil {
				t.Fatalf("no test plan: %v", err)
			}
			day, err := NewDay(o, 5)
			if err != nil || len(day) != 2 || !strings.HasPrefix(day[0], "d05/") {
				t.Fatalf("day: %v %v", day, err)
			}
			// Edits survive a second run of both.
			edited := filepath.Join(o.Repo, day[0])
			os.WriteFile(edited, []byte("mine"), 0o644)
			os.WriteFile(filepath.Join(o.Repo, "aoc.toml"), []byte("mine"), 0o644)
			if f, err := InitRepo(o); err != nil || len(f) != 0 {
				t.Fatalf("second InitRepo: %v %v", f, err)
			}
			if f, err := NewDay(o, 5); err != nil || len(f) != 0 {
				t.Fatalf("second NewDay: %v %v", f, err)
			}
			for _, p := range []string{edited, filepath.Join(o.Repo, "aoc.toml")} {
				if b, _ := os.ReadFile(p); string(b) != "mine" {
					t.Fatalf("%s overwritten", p)
				}
			}
		})
	}
}

// The .gitignore lets code through and keeps puzzle data out, checked by git
// itself (also for a nested custom layout).
func TestGitignoreBlocksPuzzleData(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, c := range []struct{ lang, layout, day, ext string }{
		{"go", "d{dd}", "d05", "go"},
		{"node", "d{dd}", "d05", "ts"},
		{"go", "days/{day}", "days/5", "go"},
	} {
		o := opts(t, c.lang)
		o.Layout = c.layout
		if _, err := InitRepo(o); err != nil {
			t.Fatal(err)
		}
		if _, err := NewDay(o, 5); err != nil {
			t.Fatal(err)
		}
		git := func(args ...string) (string, error) {
			cmd := exec.Command("git", append([]string{"-C", o.Repo}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
			out, err := cmd.CombinedOutput()
			return string(out), err
		}
		if out, err := git("init", "-q"); err != nil {
			t.Fatal(out)
		}
		for _, f := range []string{"input.txt", c.day + "/input.txt", c.day + "/puzzle.html", c.day + "/notes.md", "story.md", "internal/x/sample.txt"} {
			p := filepath.Join(o.Repo, filepath.FromSlash(f))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("x"), 0o644)
		}
		os.WriteFile(filepath.Join(o.Repo, "internal", "x", "util."+c.ext), []byte("x"), 0o644)
		out, _ := git("status", "--porcelain", "-uall")
		got := strings.Fields(strings.ReplaceAll(out, "??", ""))
		for _, f := range got {
			if strings.Contains(f, "input") || strings.HasSuffix(f, ".html") || strings.HasSuffix(f, ".md") && f != "README.md" || strings.HasSuffix(f, ".txt") {
				t.Errorf("%s/%s: %s is committable", c.lang, c.layout, f)
			}
		}
		for _, want := range []string{c.day + "/main." + c.ext, "internal/x/util." + c.ext, "aoc.toml", ".gitignore", "README.md"} {
			if !strings.Contains(" "+strings.Join(got, " ")+" ", " "+want+" ") {
				t.Errorf("%s/%s: %s is not committable (have %v)", c.lang, c.layout, want, got)
			}
		}
	}
}

// The scaffolded day builds, runs with the runtime contract (answer on
// stdout, timing on stderr) and its sample test passes and skips correctly.
func TestScaffoldedDayRunsAndTests(t *testing.T) {
	for _, lang := range Langs {
		t.Run(lang, func(t *testing.T) {
			if _, err := exec.LookPath(lang); err != nil {
				t.Skipf("%s not installed", lang)
			}
			o := opts(t, lang)
			if _, err := InitRepo(o); err != nil {
				t.Fatal(err)
			}
			if _, err := NewDay(o, 5); err != nil {
				t.Fatal(err)
			}
			c, _ := contract.Load(o.Repo)
			input := filepath.Join(t.TempDir(), "in.txt")
			os.WriteFile(input, []byte("1\n2\n"), 0o644)
			p, _ := c.Resolve(5, 1, "", input, "")
			sh := func(cmd string, env ...string) (string, string) {
				x := exec.Command("/bin/sh", "-c", cmd)
				x.Dir = o.Repo
				x.Env = append(os.Environ(), env...)
				var out, errb strings.Builder
				x.Stdout, x.Stderr = &out, &errb
				if err := x.Run(); err != nil {
					t.Fatalf("%s: %v\n%s%s", cmd, err, out.String(), errb.String())
				}
				return out.String(), errb.String()
			}
			want := "0" // the node stub answers 0
			if lang == "go" {
				// The Go stub says "not solved yet" (exit 3); then make it answer.
				x := exec.Command("/bin/sh", "-c", p.Build+" && "+p.Run)
				x.Dir = o.Repo
				out, err := x.CombinedOutput()
				var ee *exec.ExitError
				if !errors.As(err, &ee) || ee.ExitCode() != 3 || !strings.Contains(string(out), "part 1: not solved yet") {
					t.Fatalf("stub: %v\n%s", err, out)
				}
				main := filepath.Join(o.Repo, "d05", "main.go")
				src, _ := os.ReadFile(main)
				os.WriteFile(main, []byte(strings.Replace(string(src), `return 0, errors.New("not solved yet") // TODO: part 1`, `return len(lines), nil`, 1)), 0o644)
				want = "2"
			}
			if p.Build != "" {
				sh(p.Build)
			}
			out, errOut := sh(p.Run)
			if strings.TrimSpace(out) != want || !strings.Contains(errOut, `"aoc_timing_ns"`) {
				t.Fatalf("run: stdout %q stderr %q", out, errOut)
			}
			tp, _ := c.TestPlan(5, "", "")
			_, _ = sh(tp.Run) // no samples: skips, passes
			samples := filepath.Join(t.TempDir(), "samples.json")
			b, _ := json.Marshal([]map[string]any{{"part": 1, "input": input, "answer": want}})
			os.WriteFile(samples, b, 0o644)
			sh(tp.Run, "PUZZLE_SAMPLES="+samples)
			b, _ = json.Marshal([]map[string]any{{"part": 1, "input": input, "answer": "3"}})
			os.WriteFile(samples, b, 0o644)
			x := exec.Command("/bin/sh", "-c", tp.Run)
			x.Dir, x.Env = o.Repo, append(os.Environ(), "PUZZLE_SAMPLES="+samples, "GOFLAGS=-count=1")
			if out, err := x.CombinedOutput(); err == nil {
				t.Fatalf("a wrong sample answer passed the test:\n%s", out)
			}
		})
	}
}

func TestCheckLayout(t *testing.T) {
	for _, ok := range []string{"d{dd}", "days/{day}", "2026/d{dd}"} {
		if err := CheckLayout(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "days", "/abs/{dd}", "../x/{dd}", "d {dd}", "d{dd};rm"} {
		if err := CheckLayout(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
