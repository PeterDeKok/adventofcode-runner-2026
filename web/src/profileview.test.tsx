// The profile tab's report, rendered without a DOM (node environment).
import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import type { ProfileReport } from "./api";
import { ProfileReportView } from "./profileview";
import { Faker } from "./publicmode";
import { PublicCtx } from "./publicview";

const rep: ProfileReport = {
  schema: 1,
  meta: { harness: "4", calls: 130, cpu_calls: 120, alloc_calls: 8, trace_calls: 2, median_ns: 12_100_000, min_ns: 11_000_000, loop_ns: 1.5e9, target: 1000, stop: "samples", repeatable: "consistent" },
  samples: 1003, total_ns: 10_030_000_000, gc_share: 0.042,
  paths: [{ frames: ["solve", "part2", "neighbors"], ns: 4e9, share: 0.41 }],
  hot: [{ name: "main.neighbors", display: "neighbors", flat_ns: 3e9, cum_ns: 4e9, flat: 0.3, cum: 0.41, per_call_ns: 4_600_000, allocs: 12, bytes: 98_304, not_inlined: true, inline_cost: 95, escapes: 2, bounds_checks: 1 }],
  funcs: [], patterns: [{ label: "map access", func: "neighbors", share: 0.12, via: ["runtime.mapaccess2_fast64"] }],
  has_allocs: true, allocs_per_call: 12, bytes_per_call: 98_304,
  baseline: { kind: "previous", run: "r0", label: "previous profile run of 9 Dec 14:02" },
  diff: { median_before_ns: 12_100_000, median_after_ns: 4_600_000, has_allocs: false, funcs: [{ name: "neighbors", before_ns: 12_100_000, after_ns: 4_600_000 }], paths: [] },
  notes: ["no compiler diagnostics: the rebuild failed"], files: [],
};
const names = ["flame-cpu.svg", "flame-allocs.svg", "profile.json"];
const base = "http://127.0.0.1:5000/tok/2026/3/r1/";

describe("the profile tab", () => {
  it("shows the summary, paths, hot functions, patterns, baseline, diff, notes and both flame graphs", () => {
    const html = renderToStaticMarkup(<ProfileReportView rep={rep} base={base} names={names} />);
    for (const s of [
      "130 solve calls (CPU loop 120, allocation window 8, trace window 2)", "1003 CPU samples (target 1000; stopped at the target)",
      "consistent (every call gave the first call&#x27;s answer)", "12 ms median, 11 ms fastest (profiled, not a benchmark)", "4.2% of CPU",
      "solve → part2 → neighbors", "not inlined (cost 95)", "map access", "runtime.mapaccess2_fast64",
      "the previous profile run of the part (previous profile run of 9 Dec 14:02)", "diff: solve per call 12 ms → 4.6 ms (−62%)", "−62%",
      "no compiler diagnostics", `src="${base}flame-cpu.svg"`, `src="${base}flame-allocs.svg"`,
    ]) expect(html).toContain(s);
    expect(html).not.toContain("public-cover");
  });
  it("covers the flame graphs in public mode, like other images a run wrote", () => {
    const f = new Faker(7, { run: 2, res: 0.5, solve: 0.5 });
    const html = renderToStaticMarkup(<PublicCtx.Provider value={f}><ProfileReportView rep={rep} base={base} names={names} /></PublicCtx.Provider>);
    expect(html.match(/class="public-cover"/g)?.length).toBe(2);
  });
  it("says when there is nothing in a section", () => {
    const html = renderToStaticMarkup(<ProfileReportView rep={{ ...rep, paths: [], hot: [], patterns: [], diff: null, notes: [], baseline: { note: "the working tree equals HEAD" } }} base="" names={[]} />);
    expect(html).toContain("none above 2%");
    expect(html).toContain("none: the working tree equals HEAD");
    expect(html).not.toContain("flame graphs");
  });
});
