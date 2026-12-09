package profile

import (
	"sort"
	"strings"
)

// Report is a profile run's facts: profile.json, and what summary.txt,
// report.html and the CLI show.
type Report struct {
	Schema int  `json:"schema"`
	Meta   Meta `json:"meta"`
	// Samples are the CPU samples (100 per second of CPU), TotalNS their
	// CPU time.
	Samples int   `json:"samples"`
	TotalNS int64 `json:"total_ns"`
	// GCShare is the share of CPU in the garbage collector (background
	// marking, assists, sweeping), 0..1.
	GCShare float64 `json:"gc_share"`
	// Paths are the heaviest call paths through the solution's own code,
	// heaviest first.
	Paths []Path `json:"paths"`
	// Hot are the hot functions with their facts, by cumulative CPU.
	Hot []Func `json:"hot"`
	// Funcs are every own function with CPU or allocations (the diff's
	// input), by cumulative CPU.
	Funcs    []Func    `json:"funcs"`
	Patterns []Pattern `json:"patterns"`
	// AllocsPerCall and BytesPerCall are what one solve call allocates
	// (the allocation window; HasAllocs false when it was skipped).
	HasAllocs     bool    `json:"has_allocs"`
	AllocsPerCall float64 `json:"allocs_per_call"`
	BytesPerCall  float64 `json:"bytes_per_call"`
	// Baseline and Diff: what the run was compared with (Diff nil: no
	// diff; Baseline says why).
	Baseline Baseline `json:"baseline"`
	Diff     *Diff    `json:"diff,omitempty"`
	// Notes are things that went missing (no pprof, no diagnostics, ...).
	Notes []string `json:"notes,omitempty"`
	// Files are the report's files present in the directory, by name.
	Files []string `json:"files"`
}

// Path is one call path through the solution's own code, from solve down
// to the deepest own function ("solve → part2 → neighbors"), or a stack
// outside it ("[GC]", "[aoc harness]").
type Path struct {
	Frames []string `json:"frames"` // display names, root first
	NS     int64    `json:"ns"`     // CPU in the whole loop
	Share  float64  `json:"share"`  // of all CPU, 0..1
}

// Text is the path as one line.
func (p Path) Text() string { return strings.Join(p.Frames, " → ") }

// Func is one function of the solution's own module.
type Func struct {
	Name    string  `json:"name"`    // as the profile names it (main.solve)
	Display string  `json:"display"` // Code.Display
	FlatNS  int64   `json:"flat_ns"` // CPU in the function itself, whole loop
	CumNS   int64   `json:"cum_ns"`  // CPU in it and what it calls, whole loop
	Flat    float64 `json:"flat"`    // shares of all CPU, 0..1
	Cum     float64 `json:"cum"`
	// PerCallNS is the cumulative CPU per solve call.
	PerCallNS int64 `json:"per_call_ns"`
	// Allocs and Bytes are allocated per solve call by it and what it
	// calls (allocation window).
	Allocs float64 `json:"allocs,omitempty"`
	Bytes  float64 `json:"bytes,omitempty"`
	// Compiler facts (diag.txt): not inlined (with the inline cost),
	// values escaping to the heap, bounds checks the compiler kept.
	NotInlined   bool `json:"not_inlined,omitempty"`
	InlineCost   int  `json:"inline_cost,omitempty"`
	Escapes      int  `json:"escapes,omitempty"`
	BoundsChecks int  `json:"bounds_checks,omitempty"`
	// File and lines of its declaration (when the diagnostics found it).
	File string `json:"file,omitempty"`
	// depth is how close to the root it first appears (ties of cum go
	// to the caller).
	depth int
}

// Pattern is a named pattern seen in a hot function: a neutral label for
// a known cause, with the runtime functions it was recognised by.
type Pattern struct {
	Label string   `json:"label"`
	Func  string   `json:"func,omitempty"` // display name ("" for the whole profile: GC pressure)
	Share float64  `json:"share"`          // of all CPU, 0..1
	Via   []string `json:"via"`            // the frames it was recognised by, heaviest first
}

// Text is the pattern as one line.
func (p Pattern) Text() string {
	s := p.Label
	if p.Func != "" {
		s += " in " + p.Func
	}
	return s + " " + pct(p.Share) + " (" + strings.Join(p.Via, ", ") + ")"
}

// Thresholds.
const (
	HotShare     = 0.02 // a function is hot from 2% cumulative CPU
	MaxHot       = 15   // ... and at most this many are
	PatternShare = 0.02 // a pattern is named from 2% of CPU
	GCPressure   = 0.10 // GC from 10% of CPU is "GC pressure"
	MaxPaths     = 8    // heaviest paths shown
	MaxFuncs     = 200  // functions kept for the diff
)

// pattern recognisers: the label, and frame prefixes (functions the
// runtime or standard library run for it).
var patterns = []struct {
	label    string
	prefixes []string
}{
	{"map access", []string{"runtime.mapaccess", "runtime.mapassign", "runtime.mapdelete", "runtime.mapiter", "runtime.mapclear", "internal/runtime/maps."}},
	{"allocation", []string{"runtime.mallocgc", "runtime.newobject", "runtime.makeslice", "runtime.makemap", "runtime.newarray"}},
	{"slice growth", []string{"runtime.growslice"}},
	{"string building or conversion", []string{"runtime.concatstring", "runtime.slicebytetostring", "runtime.stringtoslicebyte", "runtime.stringtoslicerune", "runtime.slicerunetostring", "runtime.intstring", "strings.(*Builder)", "strconv.Itoa", "strconv.FormatInt"}},
	{"hashing", []string{"runtime.memhash", "runtime.aeshash", "runtime.strhash", "runtime.nilinterhash", "runtime.interhash", "runtime.typehash", "internal/runtime/maps.memHash", "hash/"}},
	{"interface conversion or assertion", []string{"runtime.convT", "runtime.assertE2I", "runtime.assertI2I", "runtime.typeAssert", "runtime.efaceeq", "runtime.ifaceeq"}},
	{"fmt/slog in a hot path", []string{"fmt.", "log/slog.", "log."}},
	{"defer", []string{"runtime.deferreturn", "runtime.deferproc"}},
	{"channel operations", []string{"runtime.chansend", "runtime.chanrecv", "runtime.selectgo", "runtime.closechan"}},
	{"sorting through an interface", []string{"sort.Sort", "sort.Stable", "sort.Slice", "sort.insertionSort", "sort.pdqsort", "sort.heapSort", "sort.stable", "internal/reflectlite.Swapper"}},
}

// gcFrames are the garbage collector's.
var gcFrames = []string{"runtime.gcBgMarkWorker", "runtime.gcDrain", "runtime.gcAssistAlloc", "runtime.markroot", "runtime.scanobject", "runtime.bgsweep", "runtime.sweepone", "runtime.gcMarkDone", "runtime.gcStart"}

func hasPrefix(s string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Analyze computes the report's facts from the parsed profiles (allocs
// may be nil: no allocation window) and the harness's meta.
func Analyze(code Code, meta Meta, cpu, allocObjects, allocSpace *Traces) *Report {
	r := &Report{Schema: Schema, Meta: meta}
	if cpu == nil {
		return r
	}
	var total int64
	for _, t := range cpu.Traces {
		total += t.Value
	}
	if cpu.Total > total {
		total = cpu.Total
	}
	r.TotalNS = total
	r.Samples = int(total / 10_000_000) // runtime/pprof samples at 100 Hz
	share := func(ns int64) float64 {
		if total == 0 {
			return 0
		}
		return float64(ns) / float64(total)
	}

	funcs := map[string]*Func{}
	get := func(name string) *Func {
		f := funcs[name]
		if f == nil {
			f = &Func{Name: name, Display: code.Display(name), depth: 1 << 30}
			funcs[name] = f
		}
		return f
	}
	paths := map[string]*Path{}
	type pkey struct{ label, fn string }
	pat := map[pkey]int64{}
	via := map[pkey]map[string]int64{}
	var gc int64
	for _, t := range cpu.Traces {
		seen := map[string]bool{}
		var ownPath []string
		lastOwn := ""
		isGC := false
		hit := map[pkey]bool{}
		for fi, fr := range t.Frames {
			if hasPrefix(fr, gcFrames) {
				isGC = true
			}
			if code.Own(fr) {
				if !seen[fr] {
					seen[fr] = true
					f := get(fr)
					f.CumNS += t.Value
					f.depth = min(f.depth, fi)
				}
				d := code.Display(fr)
				if n := len(ownPath); n == 0 || ownPath[n-1] != d {
					ownPath = append(ownPath, d)
				}
				lastOwn = fr
				continue
			}
			if lastOwn == "" {
				continue
			}
			for _, p := range patterns {
				if hasPrefix(fr, p.prefixes) {
					k := pkey{p.label, lastOwn}
					if !hit[k] {
						hit[k] = true
						pat[k] += t.Value
					}
					if via[k] == nil {
						via[k] = map[string]int64{}
					}
					via[k][fr] += t.Value
				}
			}
		}
		if n := len(t.Frames); n > 0 && code.Own(t.Frames[n-1]) {
			get(t.Frames[n-1]).FlatNS += t.Value
		}
		if isGC {
			gc += t.Value
		}
		if len(ownPath) == 0 {
			ownPath = []string{outside(t.Frames, isGC)}
		}
		k := strings.Join(ownPath, "\x00")
		if paths[k] == nil {
			paths[k] = &Path{Frames: ownPath}
		}
		paths[k].NS += t.Value
	}
	r.GCShare = share(gc)

	for _, p := range paths {
		p.Share = share(p.NS)
		r.Paths = append(r.Paths, *p)
	}
	sort.Slice(r.Paths, func(i, j int) bool {
		if r.Paths[i].NS != r.Paths[j].NS {
			return r.Paths[i].NS > r.Paths[j].NS
		}
		return r.Paths[i].Text() < r.Paths[j].Text()
	})
	if len(r.Paths) > MaxPaths {
		r.Paths = r.Paths[:MaxPaths]
	}

	// Allocations per call, per function and in all (stacks under solve).
	if allocObjects != nil && meta.AllocCalls > 0 {
		r.HasAllocs = true
		calls := float64(meta.AllocCalls)
		add := func(tr *Traces, bytes bool) {
			if tr == nil {
				return
			}
			for _, t := range tr.Traces {
				seen := map[string]bool{}
				under := false
				for _, fr := range t.Frames {
					if !code.Own(fr) || seen[fr] {
						continue
					}
					seen[fr], under = true, true
					f := get(fr)
					if bytes {
						f.Bytes += float64(t.Value) / calls
					} else {
						f.Allocs += float64(t.Value) / calls
					}
				}
				if under {
					if bytes {
						r.BytesPerCall += float64(t.Value) / calls
					} else {
						r.AllocsPerCall += float64(t.Value) / calls
					}
				}
			}
		}
		add(allocObjects, false)
		add(allocSpace, true)
	}

	for _, f := range funcs {
		f.Flat, f.Cum = share(f.FlatNS), share(f.CumNS)
		if meta.CPUCalls > 0 {
			f.PerCallNS = f.CumNS / int64(meta.CPUCalls)
		}
		r.Funcs = append(r.Funcs, *f)
	}
	sort.Slice(r.Funcs, func(i, j int) bool {
		a, b := r.Funcs[i], r.Funcs[j]
		if a.CumNS != b.CumNS {
			return a.CumNS > b.CumNS
		}
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		if a.Allocs != b.Allocs {
			return a.Allocs > b.Allocs
		}
		return a.Name < b.Name
	})
	if len(r.Funcs) > MaxFuncs {
		r.Funcs = r.Funcs[:MaxFuncs]
	}
	for _, f := range r.Funcs {
		if f.Cum >= HotShare && len(r.Hot) < MaxHot {
			r.Hot = append(r.Hot, f)
		}
	}

	// Named patterns: in hot functions only, from PatternShare of CPU.
	hot := map[string]bool{}
	for _, f := range r.Hot {
		hot[f.Name] = true
	}
	for k, ns := range pat {
		if !hot[k.fn] || share(ns) < PatternShare {
			continue
		}
		label := k.label
		if label != "fmt/slog in a hot path" {
			label += " in a hot function"
		}
		r.Patterns = append(r.Patterns, Pattern{Label: label, Func: code.Display(k.fn), Share: share(ns), Via: heaviest(via[k], 3)})
	}
	if r.GCShare >= GCPressure {
		r.Patterns = append(r.Patterns, Pattern{Label: "GC pressure", Share: r.GCShare, Via: []string{"runtime.gcBgMarkWorker", "runtime.gcAssistAlloc"}})
	}
	sort.Slice(r.Patterns, func(i, j int) bool {
		a, b := r.Patterns[i], r.Patterns[j]
		if a.Share != b.Share {
			return a.Share > b.Share
		}
		return a.Text() < b.Text()
	})
	return r
}

// outside names a stack without the solution's code.
func outside(frames []string, gc bool) string {
	switch {
	case gc:
		return "[GC]"
	case len(frames) > 1 && frames[0] == "runtime.main" && frames[1] == "main.main":
		return "[aoc harness: loop and answer check]"
	}
	for _, f := range frames {
		if f != "runtime.goexit" && f != "runtime.main" {
			return "[" + f + "]"
		}
	}
	return "[runtime]"
}

// heaviest are the n heaviest names of m, ties by name.
func heaviest(m map[string]int64, n int) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if m[names[i]] != m[names[j]] {
			return m[names[i]] > m[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > n {
		names = names[:n]
	}
	return names
}
