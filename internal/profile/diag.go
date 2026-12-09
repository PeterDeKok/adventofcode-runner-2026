package profile

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Source finds the functions of the solution's own packages on the host,
// so compiler diagnostics (which name positions) can be matched with the
// profile (which names functions).
type Source struct {
	// PkgDir is the solution's package directory on the host: the
	// diagnostics' relative paths are relative to it (the build's
	// directory).
	PkgDir string
	// ModRoot and Module are the module's directory and path (go.mod).
	ModRoot, Module string

	files map[string][]span
}

type span struct {
	name       string // as the profile names it, type arguments folded
	start, end int
}

// FindModule walks up from dir to the go.mod above it and returns its
// directory and module path ("" and "" when there is none).
func FindModule(dir string) (root, module string) {
	for d := dir; ; d = filepath.Dir(d) {
		if b, err := os.ReadFile(filepath.Join(d, "go.mod")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if f := strings.Fields(l); len(f) >= 2 && f[0] == "module" {
					return d, strings.Trim(f[1], `"`)
				}
			}
			return d, ""
		}
		if filepath.Dir(d) == d {
			return "", ""
		}
	}
}

// funcAt is the function declared around a line of a file (path as the
// diagnostics give it), "" when none or when the file is not the
// solution's own.
func (s *Source) funcAt(rel string, line int) (string, string) {
	if filepath.IsAbs(rel) || s.PkgDir == "" {
		return "", "" // the toolchain's own sources
	}
	p := filepath.Clean(filepath.Join(s.PkgDir, filepath.FromSlash(rel)))
	if s.ModRoot != "" {
		if r, err := filepath.Rel(s.ModRoot, p); err != nil || !filepath.IsLocal(r) {
			return "", ""
		}
	}
	if s.files == nil {
		s.files = map[string][]span{}
	}
	spans, ok := s.files[p]
	if !ok {
		spans = s.parse(p)
		s.files[p] = spans
	}
	for _, sp := range spans {
		if line >= sp.start && line <= sp.end {
			return sp.name, p
		}
	}
	return "", p
}

func (s *Source) parse(p string) []span {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	pkg := "main"
	if f.Name.Name != "main" {
		pkg = s.Module
		if r, err := filepath.Rel(s.ModRoot, filepath.Dir(p)); err == nil && r != "." {
			pkg += "/" + filepath.ToSlash(r)
		}
	}
	var out []span
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) == 1 {
			name = recvName(fd.Recv.List[0].Type) + "." + name
		}
		out = append(out, span{name: generics(pkg + "." + name), start: fset.Position(fd.Pos()).Line, end: fset.Position(fd.End()).Line})
	}
	return out
}

// recvName spells a receiver as the profile does: (*T) or T, with type
// parameters folded to [...].
func recvName(e ast.Expr) string {
	ptr := false
	if s, ok := e.(*ast.StarExpr); ok {
		ptr, e = true, s.X
	}
	name := "?"
	switch t := e.(type) {
	case *ast.Ident:
		name = t.Name
	case *ast.IndexExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			name = id.Name + "[...]"
		}
	case *ast.IndexListExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			name = id.Name + "[...]"
		}
	}
	if ptr {
		return "(*" + name + ")"
	}
	return name
}

var (
	diagPos     = regexp.MustCompile(`^(.+?\.go):(\d+):(\d+): (.*)$`)
	cannotRE    = regexp.MustCompile(`^cannot inline .*cost (\d+) exceeds budget`)
	boundsRE    = regexp.MustCompile(`^Found Is(Slice)?InBounds`)
	maxDiagLine = 400 // lines kept per function
)

// Diag filters the raw -m=2 output to the hot functions, adds their
// compiler facts to r.Hot (and r.Funcs), and returns diag.txt.
func Diag(raw []byte, src *Source, r *Report) []byte {
	hot := map[string]int{} // folded parent name -> index in r.Hot
	for i, f := range r.Hot {
		if _, ok := hot[parentFunc(f.Name)]; !ok {
			hot[parentFunc(f.Name)] = i
		}
	}
	lines := map[int][]string{}
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		m := diagPos.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		name, file := src.funcAt(m[1], ln)
		i, ok := hot[name]
		if !ok {
			continue
		}
		f := &r.Hot[i]
		if f.File == "" && src.ModRoot != "" {
			if rel, err := filepath.Rel(src.ModRoot, file); err == nil {
				f.File = filepath.ToSlash(rel)
			}
		}
		msg := m[4]
		if !strings.HasPrefix(msg, " ") { // explanation lines are indented
			switch {
			case cannotRE.MatchString(msg):
				c, _ := strconv.Atoi(cannotRE.FindStringSubmatch(msg)[1])
				f.NotInlined, f.InlineCost = true, c
			case boundsRE.MatchString(msg):
				f.BoundsChecks++
			case strings.HasSuffix(msg, "escapes to heap") || strings.HasPrefix(msg, "moved to heap:"):
				f.Escapes++
			}
		}
		if len(lines[i]) < maxDiagLine {
			lines[i] = append(lines[i], sc.Text())
		} else if len(lines[i]) == maxDiagLine {
			lines[i] = append(lines[i], "… (more lines left out)")
		}
	}
	for i := range r.Funcs {
		for _, h := range r.Hot {
			if r.Funcs[i].Name == h.Name {
				r.Funcs[i].NotInlined, r.Funcs[i].InlineCost, r.Funcs[i].Escapes, r.Funcs[i].BoundsChecks, r.Funcs[i].File =
					h.NotInlined, h.InlineCost, h.Escapes, h.BoundsChecks, h.File
			}
		}
	}

	var b strings.Builder
	b.WriteString("Compiler diagnostics of the hot functions: a rebuild of the profiled code with\n")
	b.WriteString("-gcflags='<module>/...=-m=2 -d=ssa/check_bce/debug=1' (inlining, escape analysis,\n")
	b.WriteString("bounds checks kept), filtered to the functions above " + pct(HotShare) + " of CPU.\n")
	idx := make([]int, 0, len(lines))
	for i := range lines {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	if len(idx) == 0 {
		b.WriteString("\n(no diagnostics for the hot functions)\n")
	}
	seen := map[string]bool{}
	for _, i := range idx {
		f := r.Hot[i]
		if seen[parentFunc(f.Name)] {
			continue
		}
		seen[parentFunc(f.Name)] = true
		fmt.Fprintf(&b, "\n== %s  (cum %s)\n", f.Display, pct(f.Cum))
		for _, l := range lines[i] {
			b.WriteString(l + "\n")
		}
	}
	return []byte(b.String())
}
