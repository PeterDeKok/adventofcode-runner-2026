import { describe, expect, it } from "vitest";
import type { ProfileReport } from "./api";
import {
  baselineText, callsText, copyTargets, count, deltaText, diffHeadline, funcCells, parseProfile, pct, profileTools,
  profileFacts, repeatableText, samplesText, signedPct, size, solveText,
} from "./profilemodel";

const report = (over: Partial<ProfileReport> = {}): ProfileReport => ({
  schema: 1,
  meta: { harness: "4", calls: 130, cpu_calls: 120, alloc_calls: 8, trace_calls: 2, median_ns: 12_100_000, min_ns: 11_000_000, loop_ns: 1.5e9, target: 1000, stop: "samples", repeatable: "consistent" },
  samples: 1003, total_ns: 10_030_000_000, gc_share: 0.042,
  paths: [{ frames: ["solve", "part2", "neighbors"], ns: 4e9, share: 0.41 }],
  hot: [{ name: "main.neighbors", display: "neighbors", flat_ns: 3e9, cum_ns: 4e9, flat: 0.3, cum: 0.41, per_call_ns: 4_600_000, allocs: 12, bytes: 98_304, not_inlined: true, inline_cost: 95, escapes: 2, bounds_checks: 1 }],
  funcs: [], patterns: [{ label: "map access", func: "neighbors", share: 0.12, via: ["runtime.mapaccess2_fast64"] }],
  has_allocs: true, allocs_per_call: 1234.5, bytes_per_call: 2.5 * 1024 * 1024,
  baseline: { kind: "committed", run: "r0", label: "HEAD 1a2b3c4, profiled now" },
  diff: null, notes: null, files: ["cpu.pprof"],
  ...over,
});

describe("profile facts, as summary.txt says them", () => {
  it("formats shares, changes and counts", () => {
    expect(pct(0.412)).toBe("41.2%");
    expect(pct(0.0004)).toBe("<0.1%");
    expect(pct(0)).toBe("0.0%");
    expect(signedPct(-0.62)).toBe("−62%");
    expect(signedPct(0.08)).toBe("+8%");
    expect(signedPct(Infinity)).toBe("new");
    expect(count(1234.5)).toBe("1235");
    expect(count(12.34)).toBe("12.3");
    expect(count(1.234)).toBe("1.23");
    expect(count(3)).toBe("3");
    expect(size(98_304)).toBe("96.0 KiB");
    expect(size(512)).toBe("512 B");
  });
  it("says the loop: calls, samples and why it stopped, repeatability, solve per call", () => {
    const r = report();
    expect(callsText(r.meta)).toBe("130 solve calls (CPU loop 120, allocation window 8, trace window 2)");
    expect(callsText({ ...r.meta, alloc_calls: 0, trace_calls: 0 })).toBe("130 solve calls (CPU loop 120)");
    expect(samplesText(r)).toBe("1003 CPU samples (target 1000; stopped at the target)");
    expect(samplesText(report({ meta: { ...r.meta, stop: "time limit" } }))).toContain("stopped by the time limit");
    expect(repeatableText("consistent")).toBe("consistent (every call gave the first call's answer)");
    expect(repeatableText("unchecked")).toBe("repeatability not checked (1 call)");
    expect(solveText(r.meta)).toBe("12 ms median, 11 ms fastest (profiled, not a benchmark)");
  });
  it("gives a hot function's facts, one per column", () => {
    const c = funcCells(report().hot![0], true);
    expect(c).toEqual({ flat: "30.0%", cum: "41.0%", perCall: "4.6 ms", allocs: "12 (96.0 KiB)", inlined: "not inlined (cost 95)", escapes: "2", bounds: "1" });
    const plain = funcCells({ ...report().hot![0], not_inlined: false, escapes: 0, bounds_checks: 0 }, false);
    expect([plain.allocs, plain.inlined, plain.escapes, plain.bounds]).toEqual(["–", "", "", ""]);
  });
  it("names the baseline and the diff", () => {
    expect(baselineText(report().baseline)).toBe("the last committed code (HEAD 1a2b3c4, profiled now)");
    expect(baselineText({ kind: "previous", note: "x" })).toBe("the previous profile run of the part; x");
    expect(baselineText({ note: "the working tree equals HEAD" })).toBe("none: the working tree equals HEAD");
    expect(baselineText({})).toBe("none");
    const d = { median_before_ns: 12_100_000, median_after_ns: 4_600_000, has_allocs: true, allocs_before: 1000, allocs_after: 12, funcs: [], paths: [] };
    expect(diffHeadline(d)).toBe("solve per call 12 ms → 4.6 ms (−62%) · allocations 1000 → 12 per call");
    expect(diffHeadline({ ...d, has_allocs: false, median_before_ns: 0 })).toBe("solve per call – → 4.6 ms");
    expect(deltaText({ name: "neighbors", before_ns: 12_100_000, after_ns: 4_600_000 })).toEqual({ change: "−62%", text: "12 ms → 4.6 ms per call", better: true });
    expect(deltaText({ name: "x", before_ns: 0, after_ns: 1000 })).toEqual({ change: "new", text: "1.0 µs per call", better: false });
    expect(deltaText({ name: "x", before_ns: 1000, after_ns: 0 })).toEqual({ change: "gone", text: "was 1.0 µs per call", better: true });
  });
});

describe("profile.json", () => {
  it("is read when its schema is known", () => {
    const r = parseProfile(JSON.stringify(report()));
    expect("report" in r && r.report.samples).toBe(1003);
    expect(parseProfile(JSON.stringify({ ...report(), schema: 2 }))).toEqual({ error: "profile.json has schema 2; this dashboard reads schema 1 (update aoc)" });
    expect("error" in parseProfile("{not json")).toBe(true);
  });
  it("sums up a profile run's record for its facts", () => {
    expect(profileFacts({ calls: 130, samples: 1003, target: 1000, repeatable: "consistent", median_ns: 4_600_000, baseline_kind: "committed" }))
      .toBe("profile: 130 solve calls · 1003 CPU samples (target 1000) · repeatable · solve per call 4.6 ms (profiled, not a benchmark) · compared with the last committed code");
    expect(profileFacts({ calls: 1, repeatable: "unchecked", of: "head" })).toBe("profile: 1 solve calls · repeatability not checked (1 call) · of HEAD (the committed code, profiled as the baseline)");
  });
  it("normalises missing lists", () => {
    const r = parseProfile(JSON.stringify({ ...report(), paths: null, hot: null, patterns: null, notes: null }));
    expect("report" in r && [r.report.paths, r.report.hot, r.report.patterns, r.report.notes]).toEqual([[], [], [], []]);
  });
});

describe("the profile tab's buttons", () => {
  const names = ["allocs.pprof", "cpu.pprof", "flame-cpu.svg", "profile.json", "report.html"];
  it("copies the paths of the files that are there", () => {
    expect(copyTargets(names)).toEqual(["report.html", "cpu.pprof", "allocs.pprof"]);
  });
  it("offers the web UIs of the files that are there, and says why not without Go", () => {
    expect(profileTools(names, true)).toEqual([
      { tool: "pprof-cpu", file: "cpu.pprof", label: "pprof cpu", why: null },
      { tool: "pprof-allocs", file: "allocs.pprof", label: "pprof allocs", why: null },
      { tool: "trace", file: "trace.out", label: "trace", why: "this run has no trace.out" },
    ]);
    expect(profileTools(names, false)[0].why).toMatch(/no Go toolchain/);
  });
});
