// Package profile turns what a profile run (aoc profile) collected into
// its report: the timing harness's profile variant loops solve with
// runtime/pprof on and writes cpu.pprof, allocs.pprof and trace.out to
// $AOC_OUT; where the Go toolchain is (the dev VM, or natively) the run
// then dumps them as `go tool pprof -traces` text and copies the compiler
// diagnostics of a -gcflags=-m=2 rebuild next to them. This package reads
// those text files on the host (standard library only, no pprof parser of
// its own) and writes the facts: the heaviest call paths, the hot
// functions of the solution's own module with their compiler facts, named
// patterns (neutral labels for known causes, never advice), flame graphs
// as SVG, the diff against a baseline, summary.txt and one self-contained
// report.html.
//
// Everything is deterministic: the same files give the same report.
package profile

import "strings"

// Files in a profile run's files directory (runs/<y>/dDD/<id>.files/).
const (
	CPUFile         = "cpu.pprof"        // CPU profile of the loop
	AllocsFile      = "allocs.pprof"     // allocations, runtime.MemProfileRate = 1
	TraceFile       = "trace.out"        // runtime/trace of a bounded window
	DiagFile        = "diag.txt"         // compiler diagnostics of the hot functions
	FlameCPUFile    = "flame-cpu.svg"    // CPU flame graph
	FlameAllocsFile = "flame-allocs.svg" // allocations flame graph (objects)
	SummaryFile     = "summary.txt"      // the facts, plain text
	ReportFile      = "report.html"      // everything in one self-contained page
	BaselineFile    = "baseline.txt"     // the baseline and the diff against it
	JSONFile        = "profile.json"     // the report as data (the dashboard's profile tab)
	// MetaFile is what the harness writes about its loop; folded into
	// profile.json and removed.
	MetaFile = "profile-meta.json"
)

// Intermediate files the run writes for the host to read; removed once
// the report is written.
const (
	RawCPU          = "raw-cpu-traces.txt"     // go tool pprof -traces -unit=ns cpu.pprof
	RawAllocObjects = "raw-allocs-objects.txt" // -traces -sample_index=alloc_objects allocs.pprof
	RawAllocSpace   = "raw-allocs-space.txt"   // -traces -sample_index=alloc_space -unit=B allocs.pprof
	RawDiag         = "raw-diag.txt"           // the -m=2 rebuild's output
	RawDiffCPU      = "raw-diff-cpu.txt"       // -top -diff_base, CPU
	RawDiffAllocs   = "raw-diff-allocs.txt"    // -top -diff_base, allocated objects
)

// Base names of the baseline's profiles where the run reads them (next
// to the harness: a VM gets them with the build's files).
const (
	BaseCPU    = "base-cpu.pprof"
	BaseAllocs = "base-allocs.pprof"
)

// Schema is profile.json's format version.
const Schema = 1

// Meta is profile-meta.json, written by the harness's profile variant.
type Meta struct {
	Harness    string `json:"harness"`               // the harness version
	Go         string `json:"go,omitempty"`          // runtime.Version() of the build
	Calls      int    `json:"calls"`                 // solve calls in all
	CPUCalls   int    `json:"cpu_calls"`             // in the CPU loop
	AllocCalls int    `json:"alloc_calls"`           // in the allocation window
	TraceCalls int    `json:"trace_calls"`           // in the trace window
	MedianNS   int64  `json:"median_ns"`             // median call of the CPU loop
	MinNS      int64  `json:"min_ns"`                // fastest call of the CPU loop
	LoopNS     int64  `json:"loop_ns"`               // the CPU loop's wall time
	Target     int    `json:"target"`                // the CPU sample target
	Stop       string `json:"stop"`                  // why the loop stopped: samples | time limit
	Repeatable string `json:"repeatable"`            // consistent | unchecked
	AllocNote  string `json:"alloc_note,omitempty"`  // why the allocation window was skipped
	TraceNote  string `json:"trace_note,omitempty"`  // why the trace window was skipped or cut
	TraceBytes int64  `json:"trace_bytes,omitempty"` // trace.out's size
}

// Repeatability values (Meta.Repeatable).
const (
	Consistent = "consistent"
	Unchecked  = "unchecked"
)

// RepeatableText is how a repeatability value is shown.
func RepeatableText(m Meta) string {
	switch m.Repeatable {
	case Consistent:
		return "consistent (every call gave the first call's answer)"
	case Unchecked:
		return "repeatability not checked (1 call)"
	}
	return m.Repeatable
}

// HarnessPrefix starts every name the timing harness adds to a package
// (harness.IdentPrefix; a test keeps them equal): its frames are aoc's,
// not the solution's.
const HarnessPrefix = "aocHarness_"

// Code tells the solution's own functions from everything else: the
// package main's (except the harness's main) and the module's packages.
type Code struct {
	Module string // the module path ("" when unknown: package main only)
}

// Own reports whether a frame is the solution's own code.
func (c Code) Own(fn string) bool {
	if strings.Contains(fn, HarnessPrefix) {
		return false
	}
	if strings.HasPrefix(fn, "main.") {
		return fn != "main.main"
	}
	return c.Module != "" && (strings.HasPrefix(fn, c.Module+".") || strings.HasPrefix(fn, c.Module+"/"))
}

// Display is a function's short name: without "main." and without the
// module path ("lib.Neighbors", "(*grid).at").
func (c Code) Display(fn string) string {
	if s, ok := strings.CutPrefix(fn, "main."); ok {
		return s
	}
	if c.Module != "" {
		if s, ok := strings.CutPrefix(fn, c.Module+"/"); ok {
			return s
		}
		if s, ok := strings.CutPrefix(fn, c.Module+"."); ok {
			return s
		}
	}
	return fn
}

// Kind is a frame's category in the flame graphs.
func (c Code) Kind(fn string) string {
	switch {
	case fn == "main.main" || strings.Contains(fn, HarnessPrefix):
		return KindHarness
	case c.Own(fn):
		return KindOwn
	case strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "internal/runtime/") || strings.HasPrefix(fn, "runtime/internal/"):
		return KindRuntime
	}
	return KindOther
}

// Frame categories.
const (
	KindOwn     = "own"     // the solution's module
	KindRuntime = "runtime" // the Go runtime
	KindOther   = "other"   // the standard library and other modules
	KindHarness = "harness" // aoc's harness: the loop around solve
)

// parentFunc is the function a closure belongs to: main.solve.func1.2 is
// main.solve's (the compiler diagnostics name positions, not closures).
// Type arguments are folded first (generics), so their dots do not count.
func parentFunc(fn string) string {
	fn = generics(fn)
	for {
		i := strings.LastIndex(fn, ".")
		if i < 0 || !closureSuffix(fn[i+1:]) {
			return fn
		}
		fn = fn[:i]
	}
}

// closureSuffix: func1, gowrap2, deferwrap1 or a bare number.
func closureSuffix(s string) bool {
	for _, p := range []string{"func", "gowrap", "deferwrap", ""} {
		if rest, ok := strings.CutPrefix(s, p); ok && rest != "" && strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}

// generics folds a function name's type arguments, which the profile and
// the source spell differently: main.(*Grid[go.shape.int]).At and
// main.(*Grid[T]).At are both main.(*Grid[...]).At.
func generics(fn string) string {
	if !strings.Contains(fn, "[") {
		return fn
	}
	var b strings.Builder
	depth := 0
	for _, r := range fn {
		switch {
		case r == '[':
			if depth == 0 {
				b.WriteString("[...]")
			}
			depth++
		case r == ']':
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}
