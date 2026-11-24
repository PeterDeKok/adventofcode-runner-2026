package scaffold

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// SolutionOptions describe a new solution for a day.
type SolutionOptions struct {
	Name  string // the new solution
	From  string // copy this solution ("" : main)
	Blank bool   // the day template instead of a copy
}

// SolutionResult is what NewSolution did.
type SolutionResult struct {
	Dir      string   // the solution's directory, relative to the repo
	Files    []string // created, relative to the repo
	DayFile  string   // the day file, relative to the repo
	Commands bool     // the day file got commands of its own (the root ones would run main)
	Ignore   bool     // .gitignore got the rule that lets day files be committed
}

// commands are a language's per-solution commands, for repos whose root
// commands predate {dir}.
var commands = map[string][3]string{ // build, run, test
	"go":   {`go build -tags "{tags}" -o bin/{bin} ./{dir}`, "bin/{bin} {part} {input}", `go test -tags "{tags}" ./{dir}`},
	"node": {"", "node --disable-warning=ExperimentalWarning {dir}/main.ts {part} {input}", "node --disable-warning=ExperimentalWarning --test {dir}/main.test.ts"},
}

// NewSolution adds a solution to a day: its directory (a copy of another
// solution's files, or the day template) and its declaration in the day
// file. It refuses an existing solution or directory.
func NewSolution(o Options, day int, so SolutionOptions) (SolutionResult, error) {
	var res SolutionResult
	if err := o.check(); err != nil {
		return res, err
	}
	if err := contract.CheckSolutionName(so.Name); err != nil {
		return res, err
	}
	c, err := contract.Load(o.Repo)
	if err != nil {
		return res, err
	}
	if c.Form != contract.FormTOML {
		return res, errors.New("solutions are declared in aoc.toml; this repo uses a Makefile (add run-dDD-pP-NAME targets)")
	}
	if ok, err := c.HasSolution(day, so.Name); err != nil {
		return res, err
	} else if ok {
		return res, fmt.Errorf("day %d already has a solution %q", day, so.Name)
	}
	from := so.From
	if from == "" {
		from = contract.Main
	}
	if !so.Blank {
		if ok, err := c.HasSolution(day, from); err != nil {
			return res, err
		} else if !ok {
			return res, fmt.Errorf("day %d has no solution %q to copy", day, from)
		}
	}
	res.Dir = c.SolutionDir(day, so.Name)
	dst := filepath.Join(o.Repo, filepath.FromSlash(res.Dir))
	if _, err := os.Stat(dst); err == nil {
		return res, fmt.Errorf("%s already exists", res.Dir)
	}

	if so.Blank {
		d := data{Year: o.Year, Day: day, DD: fmt.Sprintf("%02d", day), Layout: res.Dir, LayoutBin: strings.ReplaceAll(res.Dir, "/", "-")}
		files, err := render(dst, "templates/"+o.Lang+"/day", d)
		if err != nil {
			return res, err
		}
		for _, f := range files {
			res.Files = append(res.Files, path.Join(res.Dir, f))
		}
	} else {
		files, err := copyFiles(filepath.Join(o.Repo, filepath.FromSlash(c.SolutionDir(day, from))), dst)
		if err != nil {
			return res, err
		}
		if len(files) == 0 {
			return res, fmt.Errorf("%s has no files to copy (use -blank for the template)", c.SolutionDir(day, from))
		}
		for _, f := range files {
			res.Files = append(res.Files, path.Join(res.Dir, f))
		}
	}

	// Declare it. Root commands without {dir} would build main again, so the
	// solution then gets the language's commands in the day file.
	block := "\n[solution." + so.Name + "]\n"
	if _, err := c.Resolve(day, 1, contract.Main, "x", ""); err == nil {
		if needsOwn(c, day) {
			cmd, ok := commands[o.Lang]
			if !ok {
				return res, fmt.Errorf("the root commands in aoc.toml do not use {dir}; give [solution.%s] its own commands", so.Name)
			}
			for i, k := range []string{"build", "run", "test"} {
				if cmd[i] != "" {
					block += fmt.Sprintf("%s = %q\n", k, cmd[i])
				}
			}
			res.Commands = true
		}
	}
	res.DayFile = filepath.ToSlash(filepath.Join(c.DayDir(day), "aoc.toml"))
	if err := appendDayFile(filepath.Join(o.Repo, filepath.FromSlash(res.DayFile)), day, block); err != nil {
		return res, err
	}
	res.Ignore, err = allowDayFiles(o, res.DayFile)
	return res, err
}

// needsOwn reports whether the root/day commands would run main's code for
// another solution (they do not use {dir} or {bin}).
func needsOwn(c *contract.Contract, day int) bool {
	r, err := c.Settings(day, 1, contract.Main)
	if err != nil {
		return false
	}
	uses := func(s string) bool { return strings.Contains(s, "{dir}") || strings.Contains(s, "{bin}") }
	return !uses(r.Run) || (r.Build != "" && !uses(r.Build))
}

// copyFiles copies the regular files of src (not its subdirectories: those
// are other solutions, and not the day file) into a new dst.
func copyFiles(src, dst string) ([]string, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.Type().IsRegular() || e.Name() == "aoc.toml" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return nil, err
		}
		if ok, err := writeNew(filepath.Join(dst, e.Name()), b); err != nil {
			return nil, err
		} else if ok {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// appendDayFile adds a block to the day file, creating it when missing (text
// is appended, so comments and layout in the file stay).
func appendDayFile(p string, day int, block string) error {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		b = []byte(fmt.Sprintf(`# Day %d's contract file: layers over the repo's aoc.toml (aoc contract %d shows how).
# Declares the day's extra solutions; bench = "NAME" picks the one the team benchmarks.
schema = %d
`, day, day, contract.Schema))
	} else if err != nil {
		return err
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, append(b, block...), 0o644)
}

// allowDayFiles makes sure git does not ignore the day file: repos scaffolded
// before day files existed have an allow-list without them.
func allowDayFiles(o Options, dayFile string) (bool, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return false, nil
	}
	if exec.Command("git", "-C", o.Repo, "rev-parse", "--git-dir").Run() != nil {
		return false, nil // not a git repo
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", dayFile).Run() != nil {
		return false, nil // not ignored
	}
	gi := filepath.Join(o.Repo, ".gitignore")
	b, err := os.ReadFile(gi)
	if err != nil {
		return false, err
	}
	glob := strings.NewReplacer("{dd}", "[0-9][0-9]", "{day}", "[0-9]*").Replace(o.Layout)
	line := "!/" + glob + "/**/aoc.toml"
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	b = append(b, []byte("\n# Day files (solutions, overrides, bench pin), added by aoc new.\n"+line+"\n")...)
	if err := os.WriteFile(gi, b, 0o644); err != nil {
		return false, err
	}
	if exec.Command("git", "-C", o.Repo, "check-ignore", "-q", dayFile).Run() == nil {
		return true, fmt.Errorf("%s is still ignored by git after adding %q to .gitignore; check your ignore rules", dayFile, line)
	}
	return true, nil
}
