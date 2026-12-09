package profile

import (
	"fmt"
	"html"
	"math"
	"strings"
	"time"
)

// Header is what the report is about, for its first lines.
type Header struct {
	Title string // "2026 day 4 part 2 (main) · your input"
	Where string // "dev VM, not a benchmark" or "this machine (native), not a benchmark"
}

// Dur formats nanoseconds as the CLI does: "8.1ms", "420µs", "1.2s".
func Dur(ns int64) string {
	d := time.Duration(ns)
	switch {
	case d < 10*time.Microsecond:
		return d.Round(10 * time.Nanosecond).String()
	case d < time.Millisecond:
		return d.Round(time.Microsecond).String()
	case d < time.Second:
		return d.Round(10 * time.Microsecond).String()
	}
	return d.Round(time.Millisecond).String()
}

func pct(f float64) string {
	if f > 0 && f < 0.001 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", f*100)
}

// signedPct is a change with a real minus sign: "−62%", "+8%".
func signedPct(f float64) string {
	if math.IsInf(f, 1) {
		return "new"
	}
	p := math.Round(f * 100)
	if p < 0 {
		return fmt.Sprintf("−%.0f%%", -p)
	}
	return fmt.Sprintf("+%.0f%%", p)
}

func count(f float64) string {
	switch {
	case f >= 100 || f == math.Trunc(f):
		return fmt.Sprintf("%.0f", f)
	case f >= 10:
		return fmt.Sprintf("%.1f", f)
	}
	return fmt.Sprintf("%.2f", f)
}

// Bytes formats a byte count: "96.0 KiB".
func Bytes(f float64) string {
	switch {
	case f >= 1<<30:
		return fmt.Sprintf("%.1f GiB", f/(1<<30))
	case f >= 1<<20:
		return fmt.Sprintf("%.1f MiB", f/(1<<20))
	case f >= 1<<10:
		return fmt.Sprintf("%.1f KiB", f/(1<<10))
	}
	return fmt.Sprintf("%.0f B", f)
}

// CallsText says how many calls were made where.
func CallsText(m Meta) string {
	s := fmt.Sprintf("%d solve calls (CPU loop %d", m.Calls, m.CPUCalls)
	if m.AllocCalls > 0 {
		s += fmt.Sprintf(", allocation window %d", m.AllocCalls)
	}
	if m.TraceCalls > 0 {
		s += fmt.Sprintf(", trace window %d", m.TraceCalls)
	}
	return s + ")"
}

// SamplesText: "1003 CPU samples (target 1000; stopped at the target)".
func SamplesText(r *Report) string {
	stop := "stopped at the target"
	if r.Meta.Stop != "samples" {
		stop = "stopped by the time limit"
	}
	return fmt.Sprintf("%d CPU samples (target %d; %s)", r.Samples, r.Meta.Target, stop)
}

// FuncFacts are a hot function's facts in one line.
func FuncFacts(f Func, hasAllocs bool) string {
	parts := []string{fmt.Sprintf("flat %s", pct(f.Flat)), fmt.Sprintf("cum %s", pct(f.Cum)), Dur(f.PerCallNS) + "/call"}
	if hasAllocs {
		parts = append(parts, fmt.Sprintf("%s allocs/call (%s)", count(f.Allocs), Bytes(f.Bytes)))
	}
	if f.NotInlined {
		parts = append(parts, fmt.Sprintf("not inlined (cost %d)", f.InlineCost))
	}
	if f.Escapes > 0 {
		parts = append(parts, fmt.Sprintf("%d escape%s to heap", f.Escapes, plural(f.Escapes)))
	}
	if f.BoundsChecks > 0 {
		parts = append(parts, fmt.Sprintf("%d bounds check%s kept", f.BoundsChecks, plural(f.BoundsChecks)))
	}
	return strings.Join(parts, "  ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// BaselineText is the baseline in one line.
func BaselineText(b Baseline) string {
	switch {
	case b.Kind == "" && b.Note != "":
		return "none: " + b.Note
	case b.Kind == "":
		return "none"
	}
	s := map[string]string{BaselineCommitted: "the last committed code", BaselinePrevious: "the previous profile run of the part"}[b.Kind]
	if b.Label != "" {
		s += " (" + b.Label + ")"
	}
	if b.Note != "" {
		s += "; " + b.Note
	}
	return s
}

// Summary is summary.txt.
func Summary(h Header, r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "profile of %s\n%s\n\n", h.Title, h.Where)
	fmt.Fprintf(&b, "calls:          %s\n", CallsText(r.Meta))
	fmt.Fprintf(&b, "samples:        %s\n", SamplesText(r))
	fmt.Fprintf(&b, "repeatability:  %s\n", RepeatableText(r.Meta))
	fmt.Fprintf(&b, "solve per call: %s median, %s fastest (profiled, not a benchmark)\n", Dur(r.Meta.MedianNS), Dur(r.Meta.MinNS))
	fmt.Fprintf(&b, "GC:             %s of CPU\n", pct(r.GCShare))
	if r.HasAllocs {
		fmt.Fprintf(&b, "allocations:    %s per call (%s)\n", count(r.AllocsPerCall), Bytes(r.BytesPerCall))
	}
	b.WriteString("\nheaviest paths (share of all CPU):\n")
	for _, p := range r.Paths {
		fmt.Fprintf(&b, "  %-70s %6s\n", p.Text(), pct(p.Share))
	}
	b.WriteString("\nhot functions (your module, from " + pct(HotShare) + " cumulative CPU):\n")
	if len(r.Hot) == 0 {
		b.WriteString("  none\n")
	}
	for _, f := range r.Hot {
		fmt.Fprintf(&b, "  %s\n      %s\n", f.Display, FuncFacts(f, r.HasAllocs))
	}
	b.WriteString("\npatterns (labels for known causes, recognised from the runtime functions in the profile):\n")
	if len(r.Patterns) == 0 {
		b.WriteString("  none above " + pct(PatternShare) + "\n")
	}
	for _, p := range r.Patterns {
		fmt.Fprintf(&b, "  %s\n", p.Text())
	}
	b.WriteString("\nbaseline: " + BaselineText(r.Baseline) + "\n")
	if r.Diff != nil {
		b.WriteString(diffText(r.Diff))
	}
	if len(r.Notes) > 0 {
		b.WriteString("\nnotes:\n")
		for _, n := range r.Notes {
			b.WriteString("  " + n + "\n")
		}
	}
	return b.String()
}

func diffText(d *Diff) string {
	var b strings.Builder
	b.WriteString("diff: " + d.Headline() + "\n")
	if len(d.Funcs) > 0 {
		b.WriteString("  by function (CPU per call, with what it calls):\n")
		for _, x := range d.Funcs {
			b.WriteString("    " + x.Text() + "\n")
		}
	}
	if len(d.Paths) > 0 {
		b.WriteString("  by path:\n")
		for _, x := range d.Paths {
			b.WriteString("    " + x.Text() + "\n")
		}
	}
	if len(d.Funcs) == 0 && len(d.Paths) == 0 {
		b.WriteString("  no function or path changed by 1% of a call or more\n")
	}
	return b.String()
}

// BaselineReport is baseline.txt: the baseline, the diff, and go tool
// pprof's own -diff_base output (raw totals of both loops).
func BaselineReport(r *Report, rawCPU, rawAllocs string) string {
	var b strings.Builder
	b.WriteString("baseline: " + BaselineText(r.Baseline) + "\n")
	if r.Baseline.Run != "" {
		b.WriteString("baseline run: " + r.Baseline.Run + "\n")
	}
	if r.Diff == nil {
		b.WriteString("no diff\n")
		return b.String()
	}
	b.WriteString("\n" + diffText(r.Diff))
	for _, raw := range []struct{ what, text string }{{"CPU", rawCPU}, {"allocated objects", rawAllocs}} {
		if strings.TrimSpace(raw.text) == "" {
			continue
		}
		fmt.Fprintf(&b, "\ngo tool pprof -top -diff_base, %s (totals of both loops, which made different numbers of calls):\n%s", raw.what, raw.text)
		if !strings.HasSuffix(raw.text, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// HTML is report.html: everything on one page, no script, no network.
func HTML(h Header, r *Report, flameCPU, flameAllocs, diag []byte, baseline string) []byte {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>profile · ` + e(h.Title) + `</title>
<style>
:root { color-scheme: light; }
body { margin: 24px; background: #f9f9f9; color: #191919; font: 14px/1.45 system-ui, -apple-system, "Segoe UI", sans-serif; }
h1 { font-size: 20px; margin: 0 0 4px; } h2 { font-size: 16px; margin: 28px 0 8px; }
.sub { color: #666666; margin: 0 0 16px; }
table { border-collapse: collapse; background: #ffffff; }
td, th { padding: 4px 10px; text-align: left; border-bottom: 1px solid #efefef; vertical-align: top; }
th { color: #666666; font-weight: 600; }
td.n { text-align: right; font-variant-numeric: tabular-nums; }
pre { background: #ffffff; padding: 12px; overflow-x: auto; font: 12px/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; border: 1px solid #efefef; }
.flame { overflow-x: auto; background: #ffffff; border: 1px solid #efefef; }
code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
</style></head><body>
`)
	fmt.Fprintf(&b, "<h1>Profile of %s</h1>\n<p class=\"sub\">%s</p>\n", e(h.Title), e(h.Where))
	b.WriteString("<table>\n")
	row := func(k, v string) { fmt.Fprintf(&b, "<tr><th>%s</th><td>%s</td></tr>\n", e(k), e(v)) }
	row("calls", CallsText(r.Meta))
	row("samples", SamplesText(r))
	row("repeatability", RepeatableText(r.Meta))
	row("solve per call", Dur(r.Meta.MedianNS)+" median, "+Dur(r.Meta.MinNS)+" fastest (profiled, not a benchmark)")
	row("GC", pct(r.GCShare)+" of CPU")
	if r.HasAllocs {
		row("allocations", count(r.AllocsPerCall)+" per call ("+Bytes(r.BytesPerCall)+")")
	}
	row("baseline", BaselineText(r.Baseline))
	if r.Diff != nil {
		row("diff", r.Diff.Headline())
	}
	b.WriteString("</table>\n")

	b.WriteString("<h2>Heaviest paths</h2>\n<table><tr><th>path</th><th>CPU</th></tr>\n")
	for _, p := range r.Paths {
		fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td class=\"n\">%s</td></tr>\n", e(p.Text()), pct(p.Share))
	}
	b.WriteString("</table>\n")

	b.WriteString("<h2>Hot functions</h2>\n<table><tr><th>function</th><th>flat</th><th>cum</th><th>per call</th>")
	if r.HasAllocs {
		b.WriteString("<th>allocs/call</th><th>bytes/call</th>")
	}
	b.WriteString("<th>compiler</th></tr>\n")
	for _, f := range r.Hot {
		var comp []string
		if f.NotInlined {
			comp = append(comp, fmt.Sprintf("not inlined (cost %d)", f.InlineCost))
		}
		if f.Escapes > 0 {
			comp = append(comp, fmt.Sprintf("%d escape%s to heap", f.Escapes, plural(f.Escapes)))
		}
		if f.BoundsChecks > 0 {
			comp = append(comp, fmt.Sprintf("%d bounds check%s kept", f.BoundsChecks, plural(f.BoundsChecks)))
		}
		fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td class=\"n\">%s</td><td class=\"n\">%s</td><td class=\"n\">%s</td>", e(f.Display), pct(f.Flat), pct(f.Cum), Dur(f.PerCallNS))
		if r.HasAllocs {
			fmt.Fprintf(&b, "<td class=\"n\">%s</td><td class=\"n\">%s</td>", count(f.Allocs), Bytes(f.Bytes))
		}
		fmt.Fprintf(&b, "<td>%s</td></tr>\n", e(strings.Join(comp, ", ")))
	}
	b.WriteString("</table>\n")

	b.WriteString("<h2>Patterns</h2>\n<p class=\"sub\">Neutral labels for known causes, recognised from the runtime functions in the profile.</p>\n<table><tr><th>pattern</th><th>in</th><th>CPU</th><th>recognised by</th></tr>\n")
	for _, p := range r.Patterns {
		fmt.Fprintf(&b, "<tr><td>%s</td><td><code>%s</code></td><td class=\"n\">%s</td><td><code>%s</code></td></tr>\n", e(p.Label), e(p.Func), pct(p.Share), e(strings.Join(p.Via, ", ")))
	}
	b.WriteString("</table>\n")

	fmt.Fprintf(&b, "<h2>CPU flame graph</h2>\n<div class=\"flame\">%s</div>\n", flameCPU)
	if len(flameAllocs) > 0 {
		fmt.Fprintf(&b, "<h2>Allocations flame graph (objects)</h2>\n<div class=\"flame\">%s</div>\n", flameAllocs)
	}
	fmt.Fprintf(&b, "<h2>Baseline and diff</h2>\n<pre>%s</pre>\n", e(baseline))
	if len(diag) > 0 {
		fmt.Fprintf(&b, "<h2>Compiler diagnostics</h2>\n<pre>%s</pre>\n", e(string(diag)))
	}
	if len(r.Notes) > 0 {
		b.WriteString("<h2>Notes</h2>\n<ul>\n")
		for _, n := range r.Notes {
			fmt.Fprintf(&b, "<li>%s</li>\n", e(n))
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString("</body></html>\n")
	return []byte(b.String())
}
