// Package harness builds the timing harness: for timing = "harness" in
// aoc.toml, a Go solution's package is built a second time with a main of
// aoc's own that reads the input, calls the solution's
//
//	func solve(part int, input string) (R, error)
//
// exactly once between two monotonic clock reads, prints the answer as the
// template's main does, and reports the solve time on a private channel
// (package harness/report). Nothing in the solution repo is written: the
// build uses go build -overlay, which swaps in a copy of each file that
// declares or calls main with main renamed, and adds the harness file. Both
// live outside the repo (natively a temporary directory; in a VM a hidden
// directory of the VM's own copy of the repo).
//
// Every name the harness adds carries a unique prefix and a suffix hashed
// from the package's sources (Gen.ID), and is checked against the package
// before use: the file zz_aocharness_<id>.go, the renamed main
// aocHarness_<id>_origMain, the report helper aocHarness_<id>_report and
// the imports, aliased aocHarness_<id>_os and so on. A solution's own
// os, fmt, start or harness cannot clash with any of them.
//
// The profile variant (Target.Profile, Session.ApplyProfile; aoc profile)
// is built the same way with another main: solve in a loop with
// runtime/pprof on, every answer compared with the first, the profiles
// written to $AOC_OUT (see profile.go).
package harness

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
)

// version changes whenever the generated code changes, so its hash (the
// ID, hence the build key) does too.
const version = "aoc-harness/3"

// Name prefixes: the file is FilePrefix+ID+".go", identifiers IdentPrefix+ID+"_...".
const (
	FilePrefix  = "zz_aocharness_"
	IdentPrefix = "aocHarness_"
)

// Target is the package to build a harness for.
type Target struct {
	Dir          string // the package's directory on the host (sources are read here)
	Tags         string // build tags, comma-separated (contract.Tags)
	GOOS, GOARCH string // the platform the build is for (files are picked as go build picks them)
	// Profile generates the profile variant (aoc profile): solve in a
	// loop with runtime/pprof on, instead of one timed call.
	Profile bool
}

// Gen is a generated harness: the sources the overlay swaps in or adds.
type Gen struct {
	ID string // 12 hex digits, in every generated name
	// File is the harness file's name in the package directory.
	File string
	// Sources are the overlay's files by name in the package directory:
	// the harness file, and each solution file with main renamed.
	Sources map[string][]byte
}

// ErrNoSolve is the fallback reason for a package without a usable solve.
var ErrNoSolve = errors.New("no func solve(part int, input string) (R, error)")

// builtins the harness and the signature check rely on: a package that
// declares one of these at package level is not given a harness.
var builtins = []string{"int", "int64", "string", "error", "len", "uintptr", "nil", "true", "false", "append", "byte", "bool"}

// Generate inspects the package and generates its harness. An error says
// why the package gets none (the run is then timed as a process).
func Generate(t Target) (*Gen, error) {
	ents, err := os.ReadDir(t.Dir)
	if err != nil {
		return nil, err
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = t.GOOS, t.GOARCH, false
	ctx.BuildTags = nil
	for _, tag := range strings.Split(t.Tags, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			ctx.BuildTags = append(ctx.BuildTags, tag)
		}
	}
	type file struct {
		name string
		src  []byte
		ast  *ast.File
	}
	var files []file
	var names []string // every entry of the directory
	var everything [][]byte
	fset := token.NewFileSet()
	for _, e := range ents {
		names = append(names, e.Name())
		n := e.Name()
		// Regular files only: a link in a teammate's checkout could point at host files.
		if !e.Type().IsRegular() || !strings.HasSuffix(n, ".go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(t.Dir, n))
		if err != nil {
			return nil, err
		}
		everything = append(everything, src)
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		if ok, err := ctx.MatchFile(t.Dir, n); err != nil || !ok {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(t.Dir, n), src, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", n, err)
		}
		files = append(files, file{n, src, f})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no Go files in %s", filepath.Base(t.Dir))
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	top := map[string]bool{}
	var mains, solves []*ast.FuncDecl
	for _, f := range files {
		if f.ast.Name.Name != "main" {
			return nil, fmt.Errorf("%s is package %s, not main", f.name, f.ast.Name.Name)
		}
		for _, d := range f.ast.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					continue
				}
				top[d.Name.Name] = true
				switch d.Name.Name {
				case "main":
					mains = append(mains, d)
				case "solve":
					solves = append(solves, d)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						top[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, n := range s.Names {
							top[n.Name] = true
						}
					}
				}
			}
		}
	}
	if len(mains) != 1 {
		return nil, errors.New("no func main")
	}
	for _, b := range builtins {
		if top[b] {
			return nil, fmt.Errorf("the package declares %s, which the harness needs as Go's own", b)
		}
	}
	if len(solves) != 1 || !solveShape(solves[0]) {
		return nil, ErrNoSolve
	}

	// The ID: hashed from the sources, so the same code builds the same
	// harness (and hits the build cache); the next hash when anything in
	// the directory already uses the name.
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%v\x00", version, strings.Join(ctx.BuildTags, ","), t.Profile)
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%d\x00", f.name, len(f.src))
		h.Write(f.src)
	}
	seed := h.Sum(nil)
	id := ""
	for i := 0; ; i++ {
		s := sha256.Sum256(append(append([]byte{}, seed...), byte(i), byte(i>>8)))
		id = hex.EncodeToString(s[:6])
		if !taken(id, names, everything) {
			break
		}
		if i > 1000 {
			return nil, errors.New("no free harness name") // never: 48-bit names
		}
	}

	g := &Gen{ID: id, File: FilePrefix + id + ".go", Sources: map[string][]byte{}}
	orig := IdentPrefix + id + "_origMain"
	mainObj := mains[0].Name.Obj
	for _, f := range files {
		var at []int // offsets of identifiers to rename
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n == mains[0] {
					at = append(at, fset.Position(n.Name.Pos()).Offset)
				}
			case *ast.CallExpr:
				// A call of the package's main (recursion, or from
				// another file): unresolved here, or resolved to it. A
				// local variable named main resolves to itself.
				if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "main" && (id.Obj == nil || id.Obj == mainObj) {
					at = append(at, fset.Position(id.Pos()).Offset)
				}
			}
			return true
		})
		if len(at) == 0 {
			continue
		}
		sort.Sort(sort.Reverse(sort.IntSlice(at)))
		src := append([]byte{}, f.src...)
		for _, off := range at {
			if !bytes.HasPrefix(src[off:], []byte("main")) {
				return nil, fmt.Errorf("%s: main is not where the parser put it", f.name)
			}
			src = append(src[:off], append([]byte(orig), src[off+len("main"):]...)...)
		}
		g.Sources[f.name] = src
	}
	if t.Profile {
		g.Sources[g.File] = profileSource(id)
	} else {
		g.Sources[g.File] = generate(id)
	}
	return g, nil
}

// taken reports whether a name with this ID could clash with anything in
// the package's directory: a file name, or any text of any Go file in it
// (identifiers, strings, comments; generated names are unique only if
// nothing mentions them).
func taken(id string, names []string, sources [][]byte) bool {
	needle := strings.ToLower("aocharness_" + id)
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), needle) {
			return true
		}
	}
	for _, s := range sources {
		if bytes.Contains(bytes.ToLower(s), []byte(needle)) {
			return true
		}
	}
	return false
}

// solveShape checks solve's signature: (int, string) -> (R, error), not
// generic, not variadic.
func solveShape(d *ast.FuncDecl) bool {
	ft := d.Type
	if ft.TypeParams != nil && len(ft.TypeParams.List) > 0 {
		return false
	}
	params, results := fieldTypes(ft.Params), fieldTypes(ft.Results)
	return len(params) == 2 && isIdent(params[0], "int") && isIdent(params[1], "string") &&
		len(results) == 2 && isIdent(results[1], "error")
}

// generate makes the harness file (tests swap it to break the build).
var generate = harnessSource

// fieldTypes lists a field list's types, one per parameter.
func fieldTypes(fl *ast.FieldList) []ast.Expr {
	if fl == nil {
		return nil
	}
	var out []ast.Expr
	for _, f := range fl.List {
		n := max(len(f.Names), 1)
		for range n {
			out = append(out, f.Type)
		}
	}
	return out
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// harnessSource is the harness file. Its only package-level names are
// main and aocHarness_<id>_report, its imports are aliased with the
// prefix, and it refers to the solution's solve and nothing else of it.
func harnessSource(id string) []byte {
	p := IdentPrefix + id + "_"
	r := strings.NewReplacer("PFX_", p, "ENVNAME", report.Env)
	return []byte(r.Replace(`// Code generated by aoc (timing harness); DO NOT EDIT.
// Built next to the solution with go build -overlay; never in the repo.

package main

import (
	PFX_fmt "fmt"
	PFX_os "os"
	PFX_strconv "strconv"
	PFX_strings "strings"
	PFX_time "time"
)

// main reads the input (not timed), calls solve exactly once between two
// monotonic clock reads, reports the time on aoc's private channel, and
// prints the answer as the template's main does.
func main() {
	if len(PFX_os.Args) != 3 {
		_, _ = PFX_fmt.Fprintln(PFX_os.Stderr, "usage: PART INPUT (aoc timing harness)")
		PFX_os.Exit(2)
	}
	PFX_part, PFX_err := PFX_strconv.Atoi(PFX_os.Args[1])
	if PFX_err != nil {
		_, _ = PFX_fmt.Fprintln(PFX_os.Stderr, "part:", PFX_err)
		PFX_os.Exit(2)
	}
	PFX_raw, PFX_err := PFX_os.ReadFile(PFX_os.Args[2])
	if PFX_err != nil {
		_, _ = PFX_fmt.Fprintln(PFX_os.Stderr, PFX_err)
		PFX_os.Exit(1)
	}
	PFX_input := string(PFX_raw)
	PFX_channel := PFX_os.Getenv("ENVNAME")
	_ = PFX_os.Unsetenv("ENVNAME")

	PFX_t0 := PFX_time.Now()
	PFX_answer, PFX_err := solve(PFX_part, PFX_input)
	PFX_ns := PFX_time.Since(PFX_t0).Nanoseconds()

	PFX_report(PFX_channel, PFX_ns)
	if PFX_err != nil {
		_, _ = PFX_fmt.Fprintf(PFX_os.Stderr, "part %d: %v\n", PFX_part, PFX_err)
		PFX_os.Exit(3)
	}
	if _, PFX_err := PFX_fmt.Println(PFX_answer); PFX_err != nil {
		PFX_os.Exit(1)
	}
}

// PFX_report writes "TOKEN:NS" to the descriptor ENVNAME names ("FD:TOKEN").
func PFX_report(PFX_channel string, PFX_ns int64) {
	PFX_fd, PFX_token, PFX_ok := PFX_strings.Cut(PFX_channel, ":")
	if !PFX_ok || PFX_token == "" {
		return
	}
	PFX_n, PFX_err := PFX_strconv.Atoi(PFX_fd)
	if PFX_err != nil || PFX_n < 3 {
		return
	}
	PFX_f := PFX_os.NewFile(uintptr(PFX_n), "aoc-report")
	_, _ = PFX_f.WriteString(PFX_token + ":" + PFX_strconv.FormatInt(PFX_ns, 10) + "\n")
	_ = PFX_f.Close()
}
`))
}

// Overlay is the go build -overlay file for g: each of g's sources, by its
// name in pkgDir, read from srcDir (both as the build sees them).
func (g *Gen) Overlay(pkgDir, srcDir string, join func(...string) string) []byte {
	if join == nil {
		join = path.Join
	}
	rep := map[string]string{}
	for n := range g.Sources {
		rep[join(pkgDir, n)] = join(srcDir, n)
	}
	b, _ := json.MarshalIndent(struct {
		Replace map[string]string
	}{rep}, "", "\t")
	return append(b, '\n')
}
