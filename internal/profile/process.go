package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Options are what Process needs besides the run's files.
type Options struct {
	Header Header
	// Source finds the solution's functions for the compiler diagnostics
	// (its Module is also what counts as the solution's own code).
	Source *Source
	// Baseline is what the run is compared with; BaseDir that run's files
	// directory (its profile.json). Without a Kind there is no diff, and
	// Baseline.Note says why.
	Baseline Baseline
	BaseDir  string
}

// Process reads what a profile run left in dir (its files directory),
// writes the report's files there (profile.json, summary.txt,
// report.html, baseline.txt, diag.txt, the flame graphs) and removes the
// intermediate ones. An error means the run left no usable profile.
func Process(dir string, o Options) (*Report, error) {
	src := o.Source
	if src == nil {
		src = &Source{}
	}
	code := Code{Module: src.Module}
	var meta Meta
	mb, err := os.ReadFile(filepath.Join(dir, MetaFile))
	if err != nil {
		return nil, fmt.Errorf("the profile harness wrote no %s", MetaFile)
	}
	if err := json.Unmarshal(mb, &meta); err != nil {
		return nil, fmt.Errorf("%s: %w", MetaFile, err)
	}
	var notes []string
	read := func(name string) *Traces {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil
		}
		t, err := ParseTraces(bytes.NewReader(b))
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", name, err))
			return nil
		}
		return t
	}
	cpu := read(RawCPU)
	if cpu == nil {
		if _, err := os.Stat(filepath.Join(dir, CPUFile)); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("the profile harness wrote no %s", CPUFile)
		}
		notes = append(notes, "go tool pprof did not read the profiles where the run was (no Go toolchain there?): no facts, no flame graphs; cpu.pprof and allocs.pprof are still there")
	}
	objs, space := read(RawAllocObjects), read(RawAllocSpace)
	if meta.AllocCalls == 0 && meta.AllocNote != "" {
		notes = append(notes, "allocations: "+meta.AllocNote)
	}
	if meta.TraceNote != "" {
		notes = append(notes, "trace: "+meta.TraceNote)
	}
	r := Analyze(code, meta, cpu, objs, space)
	r.Notes = append(r.Notes, notes...)

	var diag []byte
	if raw, err := os.ReadFile(filepath.Join(dir, RawDiag)); err == nil && cpu != nil {
		diag = Diag(raw, src, r)
	} else if cpu != nil {
		r.Notes = append(r.Notes, "no compiler diagnostics (the -m=2 rebuild left none)")
	}

	r.Baseline = o.Baseline
	if o.Baseline.Kind != "" && cpu != nil {
		var base Report
		b, err := os.ReadFile(filepath.Join(o.BaseDir, JSONFile))
		if err == nil {
			err = json.Unmarshal(b, &base)
		}
		switch {
		case err != nil:
			r.Baseline.Note = "the baseline run has no readable " + JSONFile + ": no diff"
		case base.Meta.CPUCalls == 0:
			r.Baseline.Note = "the baseline run has no CPU profile facts: no diff"
		default:
			r.Diff = Compare(&base, r)
		}
	}
	rawDiff := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	baseline := BaselineReport(r, rawDiff(RawDiffCPU), rawDiff(RawDiffAllocs))

	write := func(name string, b []byte) error {
		return os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	var flameCPU, flameAllocs []byte
	if cpu != nil {
		flameCPU = Flame(cpu, code, "CPU: "+o.Header.Title, func(ns int64) string { return Dur(ns) })
		if objs != nil {
			flameAllocs = Flame(objs, code, "Allocated objects: "+o.Header.Title, func(n int64) string { return fmt.Sprintf("%d objects", n) })
		}
	}
	files := map[string][]byte{
		SummaryFile:  []byte(Summary(o.Header, r)),
		BaselineFile: []byte(baseline),
		ReportFile:   HTML(o.Header, r, flameCPU, flameAllocs, diag, baseline),
	}
	if flameCPU != nil {
		files[FlameCPUFile] = flameCPU
	}
	if flameAllocs != nil {
		files[FlameAllocsFile] = flameAllocs
	}
	if diag != nil {
		files[DiagFile] = diag
	}
	for _, n := range []string{MetaFile, RawCPU, RawAllocObjects, RawAllocSpace, RawDiag, RawDiffCPU, RawDiffAllocs} {
		os.Remove(filepath.Join(dir, n))
	}
	for n, b := range files {
		if err := write(n, b); err != nil {
			return r, err
		}
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Type().IsRegular() {
			r.Files = append(r.Files, e.Name())
		}
	}
	r.Files = append(r.Files, JSONFile)
	sort.Strings(r.Files)
	r.Files = compact(r.Files)
	jb, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return r, err
	}
	return r, write(JSONFile, append(jb, '\n'))
}

func compact(s []string) []string {
	var out []string
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			out = append(out, x)
		}
	}
	return out
}
