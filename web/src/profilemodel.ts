// The profile tab of a profile run (aoc profile): profile.json read and
// said as summary.txt says it (internal/profile render.go), times in the
// dashboard's own format. Facts and neutral labels only, never advice.
// Pure, so it can be tested; profileview.tsx draws it.
import type { ProfileDelta, ProfileDiff, ProfileFunc, ProfileInfo, ProfileReport, ProfileTool } from "./api";
import { duration } from "./format";

/** The profile tab's id in the run details (runtab.ts). */
export const PROFILE_TAB = "profile";

/** profile.json's schema this dashboard reads (internal/profile Schema). */
export const PROFILE_SCHEMA = 1;

/** A share of all CPU: "41.2%", "<0.1%". */
export function pct(f: number): string {
  if (f > 0 && f < 0.001) return "<0.1%";
  return `${(f * 100).toFixed(1)}%`;
}

/** A change with a real minus sign: "−62%", "+8%"; "new" from nothing. */
export function signedPct(f: number): string {
  if (f === Infinity) return "new";
  const p = Math.round(f * 100);
  return p < 0 ? `−${-p}%` : `+${p}%`;
}

/** An allocation count per call. */
export function count(f: number): string {
  if (f >= 100 || f === Math.trunc(f)) return f.toFixed(0);
  if (f >= 10) return f.toFixed(1);
  return f.toFixed(2);
}

/** A byte count: "96.0 KiB". */
export function size(f: number): string {
  if (f >= 2 ** 30) return `${(f / 2 ** 30).toFixed(1)} GiB`;
  if (f >= 2 ** 20) return `${(f / 2 ** 20).toFixed(1)} MiB`;
  if (f >= 2 ** 10) return `${(f / 2 ** 10).toFixed(1)} KiB`;
  return `${f.toFixed(0)} B`;
}

type Meta = ProfileReport["meta"];

/** How many calls were made where. */
export function callsText(m: Meta): string {
  let s = `${m.calls} solve calls (CPU loop ${m.cpu_calls}`;
  if (m.alloc_calls > 0) s += `, allocation window ${m.alloc_calls}`;
  if (m.trace_calls > 0) s += `, trace window ${m.trace_calls}`;
  return s + ")";
}

/** "1003 CPU samples (target 1000; stopped at the target)". */
export function samplesText(r: Pick<ProfileReport, "samples" | "meta">): string {
  const stop = r.meta.stop === "samples" ? "stopped at the target" : "stopped by the time limit";
  return `${r.samples} CPU samples (target ${r.meta.target}; ${stop})`;
}

export function repeatableText(v: string | undefined): string {
  if (v === "consistent") return "consistent (every call gave the first call's answer)";
  if (v === "unchecked") return "repeatability not checked (1 call)";
  return v ?? "–";
}

/** The loop's solve time per call, labelled: profiling on, not a benchmark. */
export function solveText(m: Meta): string {
  return `${duration(m.median_ns)} median, ${duration(m.min_ns)} fastest (profiled, not a benchmark)`;
}

/** A hot function's facts, one per column of the table ("" or – where there is nothing to say). */
export function funcCells(f: ProfileFunc, hasAllocs: boolean): Record<"flat" | "cum" | "perCall" | "allocs" | "inlined" | "escapes" | "bounds", string> {
  return {
    flat: pct(f.flat), cum: pct(f.cum), perCall: duration(f.per_call_ns),
    allocs: hasAllocs ? `${count(f.allocs ?? 0)} (${size(f.bytes ?? 0)})` : "–",
    inlined: f.not_inlined ? `not inlined (cost ${f.inline_cost ?? 0})` : "",
    escapes: f.escapes ? String(f.escapes) : "",
    bounds: f.bounds_checks ? String(f.bounds_checks) : "",
  };
}

const KINDS: Record<string, string> = { committed: "the last committed code", previous: "the previous profile run of the part" };

/** The baseline in one line. */
export function baselineText(b: ProfileReport["baseline"]): string {
  if (!b.kind) return b.note ? `none: ${b.note}` : "none";
  let s = KINDS[b.kind] ?? b.kind;
  if (b.label) s += ` (${b.label})`;
  if (b.note) s += `; ${b.note}`;
  return s;
}

/** The diff's headline: solve per call before → after, and allocations. */
export function diffHeadline(d: ProfileDiff): string {
  let s = `solve per call ${d.median_before_ns ? duration(d.median_before_ns) : "–"} → ${duration(d.median_after_ns)}`;
  if (d.median_before_ns > 0) s += ` (${signedPct((d.median_after_ns - d.median_before_ns) / d.median_before_ns)})`;
  if (d.has_allocs) s += ` · allocations ${count(d.allocs_before ?? 0)} → ${count(d.allocs_after ?? 0)} per call`;
  return s;
}

/** One function's or path's change per call: the change, the times, and whether it got cheaper. */
export function deltaText(d: ProfileDelta): { change: string; text: string; better: boolean } {
  if (d.before_ns === 0) return { change: "new", text: `${duration(d.after_ns)} per call`, better: false };
  if (d.after_ns === 0) return { change: "gone", text: `was ${duration(d.before_ns)} per call`, better: true };
  return { change: signedPct((d.after_ns - d.before_ns) / d.before_ns), text: `${duration(d.before_ns)} → ${duration(d.after_ns)} per call`, better: d.after_ns < d.before_ns };
}

/** profile.json read, lists that were null made empty; or why it cannot be shown. */
export function parseProfile(text: string): { report: ProfileReport } | { error: string } {
  let r: ProfileReport;
  try {
    r = JSON.parse(text) as ProfileReport;
  } catch (e) {
    return { error: `profile.json does not read: ${e instanceof Error ? e.message : String(e)}` };
  }
  if (r?.schema !== PROFILE_SCHEMA) return { error: `profile.json has schema ${r?.schema}; this dashboard reads schema ${PROFILE_SCHEMA} (update aoc)` };
  return {
    report: {
      ...r, paths: r.paths ?? [], hot: r.hot ?? [], funcs: r.funcs ?? [], patterns: r.patterns ?? [], notes: r.notes ?? [], files: r.files ?? [],
      diff: r.diff ? { ...r.diff, funcs: r.diff.funcs ?? [], paths: r.diff.paths ?? [] } : null,
    },
  };
}

/** A profile run's record in one line of its details' facts. */
export function profileFacts(p: ProfileInfo): string {
  const parts = [`${p.calls} solve calls`];
  if (p.samples != null) parts.push(`${p.samples} CPU samples${p.target ? ` (target ${p.target})` : ""}`);
  if (p.repeatable) parts.push(p.repeatable === "consistent" ? "repeatable" : repeatableText(p.repeatable));
  if (p.median_ns != null) parts.push(`solve per call ${duration(p.median_ns)} (profiled, not a benchmark)`);
  if (p.of === "head") parts.push("of HEAD (the committed code, profiled as the baseline)");
  if (p.baseline_kind) parts.push(`compared with ${KINDS[p.baseline_kind] ?? p.baseline_kind}`);
  return "profile: " + parts.join(" · ");
}

/** The files the tab offers to copy the path of, in this order, those the run has. */
export const COPY_FILES = ["report.html", "cpu.pprof", "allocs.pprof", "trace.out"];
export function copyTargets(names: string[]): string[] {
  return COPY_FILES.filter((n) => names.includes(n));
}

/** The message when the daemon's machine has no go to run the web UIs with. */
export const NO_GO = "no Go toolchain on this machine (go is not in the daemon's PATH): the pprof and trace web UIs run `go tool` on the host; copy the file's path instead";

/** The web UI buttons: the tool, its file, and why it cannot open (null: it can). */
export function profileTools(names: string[], hostGo: boolean): { tool: ProfileTool; file: string; label: string; why: string | null }[] {
  const all: { tool: ProfileTool; file: string; label: string }[] = [
    { tool: "pprof-cpu", file: "cpu.pprof", label: "pprof cpu" },
    { tool: "pprof-allocs", file: "allocs.pprof", label: "pprof allocs" },
    { tool: "trace", file: "trace.out", label: "trace" },
  ];
  return all.map((t) => ({ ...t, why: !names.includes(t.file) ? `this run has no ${t.file}` : hostGo ? null : NO_GO }));
}
