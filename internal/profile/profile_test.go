package profile

import (
	"encoding/json"
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures are invented: an invented solution (testdata/repo) and
// go tool pprof output shaped like the real thing for it.

func traces(t *testing.T, name string) *Traces {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr, err := ParseTraces(f)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func meta(t *testing.T) Meta {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const module = "example.com/invented"

func TestParseTraces(t *testing.T) {
	tr := traces(t, "cpu-traces.txt")
	if tr.Type != "cpu" || tr.Total != 10_000_000_000 {
		t.Fatalf("header: %q %d", tr.Type, tr.Total)
	}
	// Two stacks that differ only in addresses are one.
	if len(tr.Traces) != 7 {
		t.Fatalf("%d traces", len(tr.Traces))
	}
	first := tr.Traces[0]
	want := []string{"runtime.main", "main.main", "main.solve", "example.com/invented/lib.Neighbors", "runtime.mapaccess1_fast64", "runtime.mapaccess2_fast64"}
	if strings.Join(first.Frames, "|") != strings.Join(want, "|") || first.Value != 5_000_000_000 {
		t.Fatalf("first trace %v %d", first.Frames, first.Value)
	}
	objs := traces(t, "allocs-objects.txt")
	if objs.Type != "alloc_objects" || objs.Total != 420 || len(objs.Traces) != 4 {
		t.Fatalf("allocs: %q %d %d", objs.Type, objs.Total, len(objs.Traces))
	}
	if space := traces(t, "allocs-space.txt"); space.Traces[1].Value != 240480 {
		t.Fatalf("bytes %d", space.Traces[1].Value)
	}
}

func TestCodeOwnAndNames(t *testing.T) {
	c := Code{Module: module}
	for fn, own := range map[string]bool{
		"main.solve": true, "main.(*grid).at": true, "main.main": false, "main.aocHarness_0123456789ab_report": false,
		"example.com/invented/lib.Neighbors": true, "example.com/inventedx.F": false, "runtime.mallocgc": false, "strings.Fields": false,
	} {
		if c.Own(fn) != own {
			t.Errorf("Own(%s) = %v", fn, !own)
		}
	}
	if d := c.Display("example.com/invented/lib.Neighbors"); d != "lib.Neighbors" {
		t.Fatal(d)
	}
	for in, want := range map[string]string{
		"main.solve.func1":                   "main.solve",
		"main.solve.func1.2":                 "main.solve",
		"main.(*grid).at":                    "main.(*grid).at",
		"main.(*Grid[go.shape.int]).At":      "main.(*Grid[...]).At",
		"main.walk.gowrap1":                  "main.walk",
		"example.com/invented/lib.Neighbors": "example.com/invented/lib.Neighbors",
	} {
		if got := parentFunc(in); got != want {
			t.Errorf("parentFunc(%s) = %s, want %s", in, got, want)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func analyzed(t *testing.T) *Report {
	return Analyze(Code{Module: module}, meta(t), traces(t, "cpu-traces.txt"), traces(t, "allocs-objects.txt"), traces(t, "allocs-space.txt"))
}

func TestAnalyze(t *testing.T) {
	r := analyzed(t)
	if r.Samples != 1000 || !near(r.GCShare, 0.12) {
		t.Fatalf("samples %d gc %v", r.Samples, r.GCShare)
	}
	// Heaviest paths through the solution's code, root first; stacks
	// outside it by what they are.
	var paths []string
	for _, p := range r.Paths {
		paths = append(paths, p.Text()+" "+pct(p.Share))
	}
	want := []string{"solve → lib.Neighbors 65.0%", "[GC] 12.0%", "solve → (*grid).at 10.0%", "solve 8.0%", "[aoc harness: loop and answer check] 5.0%"}
	if strings.Join(paths, "\n") != strings.Join(want, "\n") {
		t.Fatalf("paths:\n%s", strings.Join(paths, "\n"))
	}
	// Hot functions, by cumulative CPU, with per-call facts.
	if len(r.Hot) != 3 || r.Hot[0].Display != "solve" || r.Hot[1].Display != "lib.Neighbors" || r.Hot[2].Display != "(*grid).at" {
		t.Fatalf("hot %+v", r.Hot)
	}
	solve := r.Hot[0]
	if !near(solve.Cum, 0.83) || !near(solve.Flat, 0.05) || solve.PerCallNS != 8_300_000 {
		t.Fatalf("solve %+v", solve)
	}
	// 360 objects under solve in 30 calls; the harness's own are not counted.
	if !r.HasAllocs || !near(r.AllocsPerCall, 12) || !near(r.BytesPerCall, (1440+240480+96000)/30.0) || !near(solve.Allocs, 12) {
		t.Fatalf("allocs %v %v %v", r.AllocsPerCall, r.BytesPerCall, solve.Allocs)
	}
	var pats []string
	for _, p := range r.Patterns {
		pats = append(pats, p.Text())
	}
	want = []string{
		"map access in a hot function in lib.Neighbors 65.0% (runtime.mapaccess1_fast64, runtime.mapaccess2_fast64, internal/runtime/maps.memHash64AES)",
		"hashing in a hot function in lib.Neighbors 15.0% (internal/runtime/maps.memHash64AES)",
		"GC pressure 12.0% (runtime.gcBgMarkWorker, runtime.gcAssistAlloc)",
		"allocation in a hot function in solve 3.0% (runtime.mallocgc)",
		"fmt/slog in a hot path in solve 3.0% (fmt.Sprint)",
	}
	if strings.Join(pats, "\n") != strings.Join(want, "\n") {
		t.Fatalf("patterns:\n%s", strings.Join(pats, "\n"))
	}
	// Labels describe; they never say what to do.
	for _, p := range pats {
		for _, advice := range []string{"use ", "avoid", "should", "consider", "try "} {
			if strings.Contains(strings.ToLower(p), advice) {
				t.Fatalf("advice in %q", p)
			}
		}
	}
}

func source(t *testing.T) *Source {
	root, _ := filepath.Abs(filepath.Join("testdata", "repo"))
	r, m := FindModule(filepath.Join(root, "d04"))
	if r != root || m != module {
		t.Fatalf("module %q %q", r, m)
	}
	return &Source{PkgDir: filepath.Join(root, "d04"), ModRoot: r, Module: m}
}

func TestDiagFilteredToHotFunctions(t *testing.T) {
	r := analyzed(t)
	raw, _ := os.ReadFile(filepath.Join("testdata", "diag.txt"))
	out := string(Diag(raw, source(t), r))
	solve, nb, at := r.Hot[0], r.Hot[1], r.Hot[2]
	if !solve.NotInlined || solve.InlineCost != 349 || solve.Escapes != 2 || solve.BoundsChecks != 1 || solve.File != "d04/main.go" {
		t.Fatalf("solve facts %+v", solve)
	}
	if nb.NotInlined || nb.Escapes != 0 || nb.File != "lib/lib.go" || at.BoundsChecks != 1 {
		t.Fatalf("facts %+v %+v", nb, at)
	}
	for _, s := range []string{"== solve", "./main.go:14:6: cannot inline solve", "../lib/lib.go:3:6: can inline Neighbors", "== (*grid).at", "./main.go:12:46: Found IsInBounds"} {
		if !strings.Contains(out, s) {
			t.Fatalf("diag lacks %q:\n%s", s, out)
		}
	}
	for _, s := range []string{"can inline main", "/usr/local/go/src", "# example.com"} {
		if strings.Contains(out, s) {
			t.Fatalf("diag keeps %q:\n%s", s, out)
		}
	}
	if f := r.Funcs[0]; f.Name != "main.solve" || f.InlineCost != 349 {
		t.Fatalf("funcs not updated: %+v", f)
	}
}

func TestFlameIsSelfContainedSVG(t *testing.T) {
	svg := Flame(traces(t, "cpu-traces.txt"), Code{Module: module}, "CPU <test>", Dur)
	if err := xml.Unmarshal(svg, new(struct{ XMLName xml.Name })); err != nil {
		t.Fatalf("not XML: %v\n%s", err, svg)
	}
	s := string(svg)
	for _, bad := range []string{"<script", "http://", "https://", "href"} {
		if strings.Contains(strings.ReplaceAll(s, `xmlns="http://www.w3.org/2000/svg"`, ""), bad) {
			t.Fatalf("flame graph has %q", bad)
		}
	}
	for _, want := range []string{"CPU &lt;test&gt;", "<title>main.solve\n8.3s (83.0%)\nyour code</title>", "lib.Neighbors", "#257de0", "your code", "Go runtime"} {
		if !strings.Contains(s, want) {
			t.Fatalf("flame graph lacks %q", want)
		}
	}
}

func TestCompare(t *testing.T) {
	base := analyzed(t)
	cur := analyzed(t)
	// The new code: Neighbors takes a third of the time.
	// worth of loop (per call is what is compared).
	cur.Meta.MedianNS = 4_000_000
	for i := range cur.Funcs {
		if cur.Funcs[i].Display == "lib.Neighbors" {
			cur.Funcs[i].CumNS /= 3
		}
	}
	cur.AllocsPerCall = 3
	d := Compare(base, cur)
	if got := d.Headline(); got != "solve per call 9ms → 4ms (−56%) · allocations 12 → 3 per call" {
		t.Fatalf("headline %q", got)
	}
	if len(d.Funcs) == 0 || d.Funcs[0].Text() != "lib.Neighbors −67% (6.5ms → 2.17ms per call)" {
		t.Fatalf("funcs %+v", d.Funcs)
	}
}

func TestProcessWritesTheReport(t *testing.T) {
	dir := t.TempDir()
	base := t.TempDir()
	copyTo := func(dst, from, to string) {
		b, err := os.ReadFile(filepath.Join("testdata", from))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dst, to), b, 0o644)
	}
	for _, d := range []string{dir, base} {
		copyTo(d, "meta.json", MetaFile)
		copyTo(d, "cpu-traces.txt", RawCPU)
		copyTo(d, "allocs-objects.txt", RawAllocObjects)
		copyTo(d, "allocs-space.txt", RawAllocSpace)
		copyTo(d, "diag.txt", RawDiag)
		os.WriteFile(filepath.Join(d, CPUFile), []byte("pprof"), 0o644)
	}
	h := Header{Title: "2026 day 4 part 1 · your input", Where: "dev VM, not a benchmark"}
	if _, err := Process(base, Options{Header: h, Source: source(t)}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, RawDiffCPU), []byte("      flat  flat%\n -1.20s 12% main.solve\n"), 0o644)
	r, err := Process(dir, Options{Header: h, Source: source(t), BaseDir: base,
		Baseline: Baseline{Kind: BaselineCommitted, Run: "20261209T140000-aa", Label: "HEAD 1a2b3c4"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Diff == nil {
		t.Fatalf("no diff: %+v", r.Baseline)
	}
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	want := []string{BaselineFile, CPUFile, DiagFile, FlameAllocsFile, FlameCPUFile, JSONFile, ReportFile, SummaryFile}
	if strings.Join(names, " ") != strings.Join(want, " ") || strings.Join(r.Files, " ") != strings.Join(want, " ") {
		t.Fatalf("files %v (report says %v)", names, r.Files)
	}
	sum, _ := os.ReadFile(filepath.Join(dir, SummaryFile))
	for _, s := range []string{"profile of 2026 day 4 part 1", "consistent", "solve → lib.Neighbors", "not inlined (cost 349)", "baseline: the last committed code (HEAD 1a2b3c4)", "diff: solve per call 9ms → 9ms (+0%)"} {
		if !strings.Contains(string(sum), s) {
			t.Fatalf("summary lacks %q:\n%s", s, sum)
		}
	}
	bl, _ := os.ReadFile(filepath.Join(dir, BaselineFile))
	if !strings.Contains(string(bl), "go tool pprof -top -diff_base, CPU") || !strings.Contains(string(bl), "baseline run: 20261209T140000-aa") {
		t.Fatalf("baseline.txt:\n%s", bl)
	}
	page, _ := os.ReadFile(filepath.Join(dir, ReportFile))
	p := string(page)
	for _, bad := range []string{"<script", "<link", "src=", "https://", "@import"} {
		if strings.Contains(strings.ReplaceAll(p, `xmlns="http://www.w3.org/2000/svg"`, ""), bad) {
			t.Fatalf("report.html is not self-contained: %q", bad)
		}
	}
	if strings.Count(p, "<svg") != 2 || !strings.Contains(p, "Compiler diagnostics") {
		t.Fatal("report.html lacks the flame graphs or the diagnostics")
	}
	var back Report
	jb, _ := os.ReadFile(filepath.Join(dir, JSONFile))
	if err := json.Unmarshal(jb, &back); err != nil || back.Schema != Schema || back.Baseline.Run != "20261209T140000-aa" || len(back.Hot) != 3 {
		t.Fatalf("profile.json: %v %+v", err, back.Baseline)
	}
}

// Without a Go toolchain where the run was, the profiles are kept and the
// report says why there are no facts.
func TestProcessWithoutPprofOutput(t *testing.T) {
	dir := t.TempDir()
	b, _ := os.ReadFile(filepath.Join("testdata", "meta.json"))
	os.WriteFile(filepath.Join(dir, MetaFile), b, 0o644)
	os.WriteFile(filepath.Join(dir, CPUFile), []byte("pprof"), 0o644)
	r, err := Process(dir, Options{Header: Header{Title: "x"}, Baseline: Baseline{Note: "the working tree equals HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Notes) == 0 || !strings.Contains(r.Notes[0], "go tool pprof") || r.Diff != nil {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, CPUFile)); err != nil {
		t.Fatal("cpu.pprof removed")
	}
	if _, err := Process(t.TempDir(), Options{}); err == nil {
		t.Fatal("no meta, no error")
	}
}
