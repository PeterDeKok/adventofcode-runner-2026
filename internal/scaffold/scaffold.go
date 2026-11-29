// Package scaffold creates solution repos and days from embedded templates
// (the "managed" handholding level). It only ever creates files: anything
// that already exists is left alone, so it is safe to run again.
package scaffold

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

//go:embed templates
var templates embed.FS

// Langs are the languages with templates.
var Langs = []string{"go", "node"}

// Options describe the repo.
type Options struct {
	Repo   string // solution repo directory
	Lang   string // go | node
	Layout string // day directory pattern, e.g. d{dd}
	Year   int
	GitHub string // account: module path github.com/<account>/<repo name> ("" a plain name)
}

// data is what templates see.
type data struct {
	Year      int
	Day       int
	DD        string
	Layout    string // pattern (repo files) or expanded directory (day files)
	LayoutBin string // Layout with "/" as "-": the binary name
	Module    string // Go module path
	GoVersion string
	Name      string // package name
}

var layoutRe = regexp.MustCompile(`^[A-Za-z0-9_.{}/-]+$`)

// CheckLayout validates a day directory pattern: relative, no "..", and it
// must contain {dd} or {day} so days do not collide.
func CheckLayout(l string) error {
	switch {
	case !layoutRe.MatchString(l) || strings.HasPrefix(l, "/") || strings.Contains(l, ".."):
		return fmt.Errorf("layout %q: use a relative path of letters, digits, - _ . / and {dd} or {day}", l)
	case !strings.Contains(l, "{dd}") && !strings.Contains(l, "{day}"):
		return fmt.Errorf("layout %q must contain {dd} or {day}", l)
	}
	return nil
}

func (o Options) check() error {
	if o.Lang != "go" && o.Lang != "node" {
		return fmt.Errorf("no templates for language %q (have: %s)", o.Lang, strings.Join(Langs, ", "))
	}
	if o.Repo == "" {
		return errors.New("no repo directory")
	}
	return CheckLayout(o.Layout)
}

func expandLayout(l string, day int) string {
	return strings.NewReplacer("{day}", strconv.Itoa(day), "{dd}", fmt.Sprintf("%02d", day)).Replace(l)
}

// InitRepo creates the repo directory and its files: aoc.toml, the
// language's module file, an allow-list .gitignore and a README. It returns
// the files it created (relative to the repo).
func InitRepo(o Options) ([]string, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	name := filepath.Base(filepath.Clean(o.Repo))
	d := data{
		Year: o.Year, Layout: o.Layout, LayoutBin: strings.ReplaceAll(o.Layout, "/", "-"),
		Module: modulePath(o.GitHub, name), GoVersion: goVersion(), Name: packageName(name),
	}
	created, err := render(o.Repo, "templates/"+o.Lang+"/repo", d)
	if err != nil {
		return created, err
	}
	extra := map[string]string{
		".gitignore": gitignore(o.Lang, o.Layout),
		"README.md":  readme(name, o),
	}
	for _, f := range []string{".gitignore", "README.md"} {
		ok, err := writeNew(filepath.Join(o.Repo, f), []byte(extra[f]))
		if err != nil {
			return created, err
		}
		if ok {
			created = append(created, f)
		}
	}
	sort.Strings(created)
	return created, nil
}

// NewDay creates a day's directory from the templates and returns the files
// it created; existing files are kept.
func NewDay(o Options, day int) ([]string, error) {
	files, err := dayFiles(o, day)
	if err != nil {
		return nil, err
	}
	return write(o.Repo, files)
}

// DayFiles is what NewDay writes for a day (paths relative to the repo,
// slash-separated), without writing anything: the untouched templates. The
// watcher hashes them to tell a day nobody has touched yet from one that
// needs a run; NewDay writes from the same function, so the two agree.
func DayFiles(o Options, day int) (map[string][]byte, error) {
	files, err := dayFiles(o, day)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(files))
	for _, f := range files {
		out[f.rel] = f.body
	}
	return out, nil
}

func dayFiles(o Options, day int) ([]file, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	dir := expandLayout(o.Layout, day)
	d := data{
		Year: o.Year, Day: day, DD: fmt.Sprintf("%02d", day),
		Layout: dir, LayoutBin: strings.ReplaceAll(dir, "/", "-"),
	}
	files, err := renderFiles("templates/"+o.Lang+"/day", d)
	for i := range files {
		files[i].rel = path.Join(dir, files[i].rel)
	}
	return files, err
}

// WriteContract writes aoc.toml from command templates (the "assisted"
// level) unless the repo already has one. It reports whether it wrote.
func WriteContract(repo string, f contract.File) (bool, error) {
	f.Schema = contract.Schema
	b, err := tomlx.Marshal(f)
	if err != nil {
		return false, err
	}
	return writeNew(filepath.Join(repo, "aoc.toml"), b)
}

// file is one rendered template: its path and content.
type file struct {
	rel  string
	body []byte
}

// render executes every *.tmpl under root into dst, without the suffix.
func render(dst, root string, d data) ([]string, error) {
	files, err := renderFiles(root, d)
	if err != nil {
		return nil, err
	}
	return write(dst, files)
}

// renderFiles executes every *.tmpl under root, in walk order, without
// writing.
func renderFiles(root string, d data) ([]file, error) {
	var out []file
	err := fs.WalkDir(templates, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".tmpl")
		src, err := templates.ReadFile(p)
		if err != nil {
			return err
		}
		t, err := template.New(rel).Option("missingkey=error").Parse(string(src))
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, d); err != nil {
			return err
		}
		out = append(out, file{rel, buf.Bytes()})
		return nil
	})
	return out, err
}

// write creates each file under dst that does not exist yet and returns
// the ones it created.
func write(dst string, files []file) ([]string, error) {
	var created []string
	for _, f := range files {
		ok, err := writeNew(filepath.Join(dst, filepath.FromSlash(f.rel)), f.body)
		if ok {
			created = append(created, f.rel)
		}
		if err != nil {
			return created, err
		}
	}
	return created, nil
}

// writeNew creates path with content unless it exists.
func writeNew(p string, content []byte) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return false, err
	}
	return true, f.Close()
}

// gitignore allows only code and config, so puzzle text, inputs and answers
// cannot be committed by accident, wherever they are saved.
func gitignore(lang, layout string) string {
	var b strings.Builder
	b.WriteString(`# Allow-list: only code and config are ever committed. Puzzle text, inputs and
# answers (Advent of Code asks that they not be shared) stay out by default;
# the aoc runner keeps them outside this repo.
/*
!/.gitignore
!/README.md
!/aoc.toml
`)
	ext := "*.go"
	switch lang {
	case "go":
		b.WriteString("!/go.mod\n!/go.sum\n")
	case "node":
		ext = "*.ts"
		b.WriteString("!/package.json\n!/package-lock.json\n!/tsconfig.json\n")
	}
	glob := strings.NewReplacer("{dd}", "[0-9][0-9]", "{day}", "[0-9]*").Replace(layout)
	parts := strings.Split(glob, "/")
	b.WriteString("\n# Day directories (" + layout + ") and shared code: source files only.\n")
	for i := range parts {
		dir := "/" + strings.Join(parts[:i+1], "/")
		b.WriteString("!" + dir + "/\n")
		if i < len(parts)-1 {
			b.WriteString(dir + "/*\n")
		}
	}
	b.WriteString("!/" + glob + "/**/aoc.toml\n") // day files: solutions, overrides, bench pin
	for _, dir := range []string{"/" + glob, "/internal"} {
		if dir == "/internal" {
			b.WriteString("!/internal/\n")
		}
		fmt.Fprintf(&b, "%s/**\n!%s/**/\n!%s/**/%s\n", dir, dir, dir, ext)
		if dir == "/internal" {
			b.WriteString("!/internal/**/*.md\n") // shared code's docs, as AllowShared allows them
		}
	}
	b.WriteString(`
# Belt and braces, wherever they appear.
input*.txt
*.input
answers.toml
answers.jsonl
*.html
`)
	return b.String()
}

func readme(name string, o Options) string {
	day := strings.NewReplacer("{dd}", "NN", "{day}", "N").Replace(o.Layout)
	main := "main.go"
	if o.Lang == "node" {
		main = "main.ts"
	}
	return fmt.Sprintf(`# Advent of Code %d

Advent of Code %d solutions, run with the [aoc runner](https://github.com/PeterDeKok/adventofcode-runner-2026).

**No puzzle text, inputs or answers in this repo.** The runner keeps them
outside it, and .gitignore allows only code and config.

- aoc.toml: how the runner builds, runs and tests a day.
- %s/%s: one day; `+"`solve`"+` returns the answer; main scaffolds it.
`, o.Year, o.Year, day, main)
}

// modulePath is a new repo's Go module path: github.com/<account>/<name>
// with an account, else the name made valid.
func modulePath(account, name string) string {
	if account != "" {
		return "github.com/" + account + "/" + name
	}
	return moduleName(name)
}

// moduleName turns a directory name into a valid Go module path.
func moduleName(name string) string {
	m := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return '-'
	}, name)
	m = strings.Trim(m, "-.")
	if m == "" {
		return "solutions"
	}
	return m
}

func packageName(name string) string { return moduleName(name) }

// goVersion is the installed Go's major.minor (for go.mod), else a default.
func goVersion() string {
	out, err := exec.Command("go", "env", "GOVERSION").Output()
	if err == nil {
		if m := regexp.MustCompile(`^go(\d+\.\d+)`).FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
			return m[1]
		}
	}
	return "1.22"
}
