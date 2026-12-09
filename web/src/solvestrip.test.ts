import { describe, expect, it } from "vitest";
import type { BenchVersion, Part, Preview, Run, Sample, Submission } from "./api";
import { clock } from "./format";
import { handleKey } from "./keys";
import { benchRowStale, benchState, boundsText, nextOpenDay, sampleRatio, samplesItem, solveStrip, type Item, type StripInput } from "./solvestrip";
import { previewKey } from "./submitflow";

const unlock = "2026-12-07T05:00:00Z";
const T = Date.parse(unlock) + 9 * 60_000;

function run(verdict: Run["verdict"], code = "c1"): Run {
  return { id: "r", at: unlock, year: 2026, day: 7, part: 1, input: "x", input_kind: "sample", verdict, mode: "native", metrics: {}, measurement_version: 1, seq: 1, label: "sample 1", code };
}
function sample(part: number, last?: Run, i = 1): Sample {
  return { id: `s${i}`, short: `s${i}`, index: i, part, expected: "31", provenance: "confirmed", input: "1\n", last };
}
function part(n: number, over: Partial<Part> = {}): Part {
  return { part: n, wrong_count: 0, ...over };
}
function pv(over: Partial<Preview> = {}): Preview {
  return { year: 2026, day: 7, part: 1, answer: "4817", cooldown_until: "", wrong: null, ...over };
}
function wrongSub(answer: string, hint: string, at: string, p = 1): Submission {
  return { schema: 1, year: 2026, day: 7, part: p, answer, outcome: "wrong", hint, at };
}

function input(over: Partial<StripInput> = {}, view: Partial<StripInput["view"]> = {}): StripInput {
  const answer = over.answer ?? "4817";
  return {
    view: {
      day: 7, locked: false, unlock, articles: ["<p>story</p>"], code: true, code_hash: "c1",
      parts: [part(1, { default_answer: "4817", from_run: 9, from_run_id: "r9" }), part(2)],
      samples: [sample(1, run("correct")), sample(1, run("correct"), 2), sample(1, run("correct"), 3)],
      submissions: [], benchmarks: [], ...view,
    },
    part: 1, answer, preview: pv(), pvKey: previewKey(1, answer, "r9"), acked: null, now: T, busy: false, nextDay: null,
    ...over,
  };
}
const texts = (items: Item[]) => items.map((i) => i.text).join(" ");

describe("samples ratio", () => {
  it("counts each sample's latest run, marking runs on older code", () => {
    const r = sampleRatio([sample(1, run("correct")), sample(1, run("wrong", "old")), sample(1), sample(2, run("wrong"))], 1, "c1");
    expect(r).toEqual({ total: 3, pass: 1, fail: 1, notRun: 1, stale: 1 });
  });
  it("says what fails, is stale or has not run, shorter at narrow widths", () => {
    const items = samplesItem({ total: 3, pass: 1, fail: 2, notRun: 0, stale: 1 });
    expect(items[0]).toMatchObject({ text: "samples 1/3", tone: "bad" });
    expect(items[1]).toMatchObject({ text: "(2 fail, 1 ◷ older code)", short: "(✗2 ◷1)" });
  });
  it("mutes the whole ratio when every sample ran on older code", () => {
    expect(samplesItem({ total: 3, pass: 3, fail: 0, notRun: 0, stale: 3 })[0]).toMatchObject({ tone: "stale", stale: true });
  });
  it("says there are none", () => {
    expect(samplesItem({ total: 0, pass: 0, fail: 0, notRun: 0, stale: 0 })[0].text).toBe("no samples");
  });
});

describe("solving a part", () => {
  it("1: nothing yet: no answer, a disabled submit that says why", () => {
    const m = solveStrip(input({ answer: "" }, { samples: [sample(1), sample(1, undefined, 2)] }));
    expect(texts(m.sent)).toBe("nothing");
    expect(texts(m.next)).toContain("no answer yet");
    expect(texts(m.next)).toContain("samples 0/2");
    expect(m.button).toMatchObject({ kind: "submit", disabled: true, why: "the answer box is empty" });
  });
  it("2: ready: the run's answer, samples, current code", () => {
    const m = solveStrip(input());
    expect(texts(m.next)).toBe("4817 from run #9 · samples 3/3 · current code · asks to confirm");
    expect(m.next[1].short).toBe("#9");
    expect(m.next[0].action).toBe("edit");
    expect(m.button).toMatchObject({ label: "[Submit]", disabled: false });
    expect(m.day).toBe("day 07");
    expect(m.dayShort).toBe("d07");
  });
  it("3: a warning: the first press acknowledges", () => {
    const m = solveStrip(input({ preview: pv({ warnings: [{ code: "unclean_run", text: "run #9 is not clean: a sample failed" }] }) }));
    expect(texts(m.next)).toContain("⚠ not clean");
    expect(texts(m.next)).not.toContain("current code");
    expect(m.button).toMatchObject({ label: "⚠ submit anyway", short: "⚠ anyway", ack: true });
  });
  it("4: code changed since the answer's run: the samples are shown stale", () => {
    const m = solveStrip(input({ preview: pv({ warnings: [{ code: "code_changed", text: "from run #9: the code changed since" }] }) },
      { parts: [part(1, { default_answer: "4817", from_run: 9, from_run_id: "r9", stale: true }), part(2)] }));
    expect(texts(m.next)).toBe("4817 from run #9 · ⚠ code changed since · samples 3/3");
    expect(m.next.find((x) => x.text === "samples 3/3")?.tone).toBe("stale");
  });
  it("5: the cooldown counts down", () => {
    const m = solveStrip(input({ now: T }, { parts: [part(1, { default_answer: "4817", from_run: 9, from_run_id: "r9", preview: pv({ cooldown_until: new Date(T + 42_000).toISOString() }) }), part(2)] }));
    const c = m.next[3]; // right after the answer and its source: the reason must fit
    expect(texts(m.next)).toBe("4817 from run #9 · cooldown 0:42, submit refused · samples 3/3");
    expect(c).toMatchObject({ text: "cooldown 0:42, submit refused", short: "wait 0:42", tone: "warn" });
    expect(m.button.disabled).toBe(false); // the command refuses; the strip only says so
  });
  it("6: an answer already sent as wrong", () => {
    const at = "2026-12-07T05:14:00Z";
    const m = solveStrip(input({ answer: "4518", preview: pv({ refusal: "\"4518\" was already submitted and was wrong" }) },
      { submissions: [wrongSub("4518", "too_low", at)] }));
    expect(m.wrong).toEqual([{ answer: "4518", hint: "too low", at: clock(at) }]);
    expect(m.next[m.next.length - 1]).toMatchObject({ text: `already sent at ${clock(at)}: too low, refused`, tone: "bad" });
    expect(texts(m.next)).toContain("typed");
  });
  it("7: two wrong answers and AoC's bounds; no 'current code' needed", () => {
    const m = solveStrip(input({ preview: pv({ bounds: "> 4518 and < 5230" }) },
      { submissions: [wrongSub("5230", "too_high", "2026-12-07T05:19:00Z"), wrongSub("4518", "too_low", "2026-12-07T05:14:00Z"), wrongSub("1", "too_low", "2026-12-07T05:10:00Z", 2)] }));
    expect(m.wrong.map((w) => w.answer)).toEqual(["4518", "5230"]);
    expect(m.fold).toBe(false);
    expect(texts(m.next)).toBe("4817 from run #9 · samples 3/3 · in 4518‥5230");
  });
  it("folds more than two wrong answers at any width", () => {
    const subs = ["1", "2", "3"].map((a, i) => wrongSub(a, "", `2026-12-07T05:1${i}:00Z`));
    expect(solveStrip(input({}, { submissions: subs })).fold).toBe(true);
  });
  it("8: part 1 accepted, on part 2: sent lists part 2 only, p1 uncommitted marked", () => {
    const m = solveStrip(input({ part: 2, answer: "1204", pvKey: previewKey(2, "1204", "r19") }, {
      parts: [part(1, { accepted: "4817" }), part(2, { default_answer: "1204", from_run: 19, from_run_id: "r19" })],
      samples: [sample(2, run("correct")), sample(2, run("correct"), 2)],
      submissions: [wrongSub("4518", "too_low", "2026-12-07T05:14:00Z")],
      commit: { day: 7, parts: ["", ""] },
    }));
    expect(m.parts).toEqual([{ part: 1, on: false, accepted: "4817" }, { part: 2, on: true, accepted: undefined }]);
    expect(m.wrong).toEqual([]);
    expect(m.marker?.text).toBe("p1 uncommitted");
    expect(texts(m.next)).toContain("samples 2/2");
  });
  it("offers part 2's story when it arrived out of sight", () => {
    const m = solveStrip(input({ part: 2, answer: "", p2Pending: true }, { parts: [part(1, { accepted: "4817" }), part(2)] }));
    expect(m.next[0]).toMatchObject({ text: "part 2 story ↓", action: "p2story" });
  });
  it("an accepted part shows its answer and why submit is off", () => {
    const m = solveStrip(input({ part: 1 }, { parts: [part(1, { accepted: "4817" }), part(2)] }));
    expect(m.state).toBe("solved-part");
    expect(texts(m.sent)).toBe("★ 4817");
    expect(m.button).toMatchObject({ disabled: true, why: "part 1 is solved" });
  });
});

describe("after both parts", () => {
  const solved = [part(1, { accepted: "4817", star: { at: unlock, official_s: 728 } }), part(2, { accepted: "1204", star: { at: unlock, official_s: 2080 } })];
  const bench = (p: number, commit: string, dirty = false): BenchVersion => ({ solution: "main", part: p, code: commit, commit, dirty, runs: 10, verdict: "correct", canonical: true, personal: true, at: unlock });
  // The parts' best times are benchmarks of the code now (the server's rule, besttime.Part).
  const benched = solved.map((p) => ({ ...p, best_ns: 5, best_source: "bench" as const }));
  it("9: the commit step", () => {
    const m = solveStrip(input({ part: 2 }, { parts: solved, commit: { day: 7, parts: ["abc", ""] } }));
    expect(m.state).toBe("commit");
    expect(m.sentLabel).toBe("solved");
    expect(texts(m.sent)).toBe("★ 0:12:08 ★ 0:34:40");
    expect(texts(m.next)).toBe("commit part 2"); // benchmarks are not a step
    expect(m.button).toMatchObject({ kind: "commit", key: "C", disabled: false });
  });
  it("code changed after the commit goes back to the commit step, benchmarks stale", () => {
    const m = solveStrip(input({ part: 2 }, { parts: solved, code_dir: "/repo/d07", commit: { day: 7, parts: ["abc", "abc"], changed: true }, benchmarks: [bench(1, "abc"), bench(2, "abc")] }));
    expect(m.state).toBe("commit");
    expect(m.next[0].text).toBe("~ d07/ changed since commit");
    // Label first, the mark after it, as the done step's "· bench ◷ — b".
    expect(m.next[1]).toMatchObject({ text: "· bench ◷", tone: "stale" });
    expect(m.next[1].stale).toBeFalsy();
  });
  it("done: committed, bench as a status item, the next open day", () => {
    const m = solveStrip(input({ part: 2, nextDay: 8 }, { parts: benched, commit: { day: 7, parts: ["abc", "abc"] }, benchmarks: [bench(1, "abc1234"), bench(2, "abc1234")] }));
    expect(m.state).toBe("done");
    expect(texts(m.next)).toBe("✓ committed · bench ✓ · day 08 open");
    expect(m.button).toMatchObject({ kind: "next", label: "[day 08 ▸]", key: "g n", disabled: false });
  });
  it("done without benchmarks: bench is a muted status, not a step", () => {
    const m = solveStrip(input({ part: 2 }, { parts: solved, commit: { day: 7, parts: ["abc", "abc"] } }));
    expect(m.state).toBe("done");
    expect(m.next[1]).toMatchObject({ text: "· bench — b", short: "· bench —", tone: "muted" });
    expect(m.button).toMatchObject({ disabled: true, why: "every unlocked day is solved" });
  });
  it("done: the bench item is separated from the one before it, long and short", () => {
    const stale = { ...bench(1, "old"), code_hash: "other" };
    const m = solveStrip(input({ part: 2 }, { parts: solved, code_hash: "c1", commit: { day: 7, parts: ["abc", "abc"] }, benchmarks: [stale] }));
    expect(texts(m.next)).toBe("✓ committed · bench ◷ — b");
    expect(m.next.map((i) => i.short ?? i.text).join(" ")).toBe("✓ · bench —");
    const nogit = solveStrip(input({ part: 2 }, { parts: solved, commit: undefined, benchmarks: [] }));
    expect(texts(nogit.next)).toBe("no git repo: nothing to commit · bench — b");
    for (const it of [...m.next, ...nogit.next]) expect(`${it.text} ${it.short ?? ""}`).not.toMatch(/·\s*·/);
  });
  it("done: benchmarked before the commit, committed unchanged: bench ✓", () => {
    const pre = (p: number) => ({ ...bench(p, "prevhead", true), code: "prevhead +edits 1a2b3c4d", code_hash: "c1" });
    const m = solveStrip(input({ part: 2 }, { parts: benched, code_hash: "c1", commit: { day: 7, parts: ["abc", "abc"] }, benchmarks: [pre(1), pre(2)] }));
    expect(m.state).toBe("done");
    expect(m.next[1]).toMatchObject({ text: "· bench ✓", tone: "ok", title: "benchmarked on this code" });
  });
  it("changed since the commit, but benchmarked on the changed code: no stale bench item", () => {
    const cur = (p: number) => ({ ...bench(p, "abc", true), code_hash: "c1" });
    const m = solveStrip(input({ part: 2 }, { parts: benched, code_hash: "c1", code_dir: "/repo/d07", commit: { day: 7, parts: ["abc", "abc"], changed: true }, benchmarks: [cur(1), cur(2)] }));
    expect(m.state).toBe("commit");
    expect(texts(m.next)).toBe("~ d07/ changed since commit");
  });
});

describe("benchmarks against the code", () => {
  const b = (p: number, commit: string, dirty = false): BenchVersion => ({ solution: "main", part: p, code: commit, commit, dirty, runs: 10, verdict: "correct", canonical: true, personal: true, at: unlock });
  const parts = [part(1, { accepted: "1" }), part(2, { accepted: "2" })];
  const best = (source: "bench" | "run") => ({ ns: 5, timing: "process" as const, source });
  it("is current when every accepted part's time is a benchmark of the code now (the server's rule)", () => {
    const benched = parts.map((p) => ({ ...p, best_ns: 5, best_source: "bench" as const }));
    expect(benchState({ parts, benchmarks: [] })).toBe("none");
    expect(benchState({ parts: benched, benchmarks: [b(1, "abcdef"), b(2, "abcdef")] })).toBe("current");
    // A part timed by a dev run: its benchmarks are of other code, or unreliable.
    expect(benchState({ parts: [benched[0], { ...parts[1], best_ns: 5, best_source: "run" }], benchmarks: [b(1, "abcdef"), b(2, "abcdef")] })).toBe("stale");
    expect(benchState({ parts: [benched[0], parts[1]], benchmarks: [b(1, "abcdef")] })).toBe("stale");
    // Parts not solved yet do not count.
    expect(benchState({ parts: [benched[0], part(2)], benchmarks: [b(1, "abcdef")] })).toBe("current");
  });
  it("goes by the bench solution's time", () => {
    const fast = parts.map((p) => ({ ...p, best_ns: 5, best_source: "bench" as const, best_by_solution: { main: best("bench"), fast: best("run") } }));
    const rows = [b(1, "abcdef"), b(2, "abcdef")];
    expect(benchState({ parts: fast, benchmarks: rows, bench: "fast" })).toBe("stale");
    const fastBenched = fast.map((p) => ({ ...p, best_source: "run" as const, best_by_solution: { main: best("run"), fast: best("bench") } }));
    expect(benchState({ parts: fastBenched, benchmarks: rows, bench: "fast" })).toBe("current");
    expect(benchState({ parts: fastBenched, benchmarks: rows })).toBe("stale");
  });
  it("marks a row stale when measured on other code", () => {
    const c = { day: 7, parts: ["abc", "abc"] as [string, string] };
    expect(benchRowStale(b(1, "abcdef"), c)).toBe(false);
    expect(benchRowStale(b(1, "fff"), c)).toBe(true);
    expect(benchRowStale(b(1, "abcdef", true), c)).toBe(true);
    expect(benchRowStale(b(1, "abcdef"), { ...c, changed: true })).toBe(true);
    expect(benchRowStale(b(1, "fff"), undefined)).toBe(false);
  });
  it("goes by the code hash when the row and the view have one", () => {
    const c = { day: 7, parts: ["abc", "abc"] as [string, string] };
    // Benchmarked before the solution commit: dirty, at the previous HEAD, of the code now.
    const pre = (p: number) => ({ ...b(p, "prevhead", true), code_hash: "h-now" });
    expect(benchRowStale(pre(1), c, "h-now")).toBe(false);
    expect(benchRowStale(pre(1), { ...c, changed: true }, "h-now")).toBe(false);
    expect(benchRowStale(pre(1), undefined, "h-now")).toBe(false);
    // At a solution commit, clean, but of other code than now.
    const old = { ...b(1, "abcdef"), code_hash: "h-old" };
    expect(benchRowStale(old, c, "h-now")).toBe(true);
  });
  it("falls back to git when a hash is missing", () => {
    const c = { day: 7, parts: ["abc", "abc"] as [string, string] };
    // The row has no hash (older result): git decides.
    expect(benchRowStale(b(1, "prevhead", true), c, "h-now")).toBe(true);
    expect(benchRowStale(b(1, "abcdef"), c, "h-now")).toBe(false);
    // The view has no hash: git decides, whatever the row says.
    expect(benchRowStale({ ...b(1, "prevhead", true), code_hash: "h-now" }, c, undefined)).toBe(true);
  });
});

describe("before unlock and around it", () => {
  it("a locked day counts down; submit says why it is off", () => {
    const m = solveStrip(input({ now: Date.parse(unlock) - 9 * 60_000 - 41_000 }, { locked: true, articles: [] }));
    expect(m.state).toBe("locked");
    expect(m.next[0]).toMatchObject({ text: "unlocks in 00:09:41", short: "in 9:41" });
    expect(m.button).toMatchObject({ disabled: true, why: "day 7 is still locked" });
  });
  it("points at another day's unlock: G before, g n after", () => {
    const at = T + 60_000;
    expect(solveStrip(input({ upcoming: { day: 8, at } })).extra[0]).toMatchObject({ text: "day 08 in 1:00", key: "G", action: "upcoming" });
    expect(solveStrip(input({ upcoming: { day: 8, at }, now: at })).extra[0]).toMatchObject({ text: "day 08 unlocked", key: "g n", action: "gonext" });
  });
  it("lists problems and an announced creation as items", () => {
    const m = solveStrip(input({ problems: { count: 2, amber: true }, early: "creating d08/ in 30 s" }));
    expect(m.extra.map((x) => x.text)).toEqual(["⚠ 2 to fix ▾", "creating d08/ in 30 s"]);
    expect(m.extra[1]).toMatchObject({ action: "skip", key: "X" });
  });
});

describe("helpers", () => {
  it("bounds as a range", () => {
    expect(boundsText("> 4518 and < 5230")).toBe("4518‥5230");
    expect(boundsText("> 4518")).toBe("> 4518");
    expect(boundsText("< 9")).toBe("< 9");
    expect(boundsText(undefined)).toBeNull();
  });
  it("g n: the newest day while open, else the first open one", () => {
    const d = (day: number, stars: number, locked = false) => ({ day, stars, locked });
    expect(nextOpenDay([d(1, 2), d(2, 1), d(3, 0), d(4, 0, true)])).toBe(3);
    expect(nextOpenDay([d(1, 2), d(2, 1), d(3, 2)])).toBe(2);
    expect(nextOpenDay([d(1, 2), d(2, 2)])).toBeNull();
    expect(nextOpenDay([d(1, 0, true)])).toBeNull();
  });
  it("g n is the key: n right after g, not after digits", () => {
    expect(handleKey({ pending: "" }, "n", 12).action).toEqual({ kind: "gonext" });
    expect(handleKey({ pending: "1" }, "n", 12).action).toBeUndefined();
    expect(handleKey({ pending: null }, "n", 12).action).toEqual({ kind: "new" });
  });
});
