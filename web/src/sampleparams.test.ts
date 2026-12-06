import { describe, expect, it } from "vitest";
import { formatParams, paramsStale, paramsSuffix, paramsText, parseParams, sameParams } from "./sampleparams";
import { badge } from "./storysamples";
import { sampleFact } from "./inputsmodel";
import { sampleRatio } from "./solvestrip";
import type { Run, Sample } from "./api";

describe("sample params", () => {
  it("parses one name = value per line", () => {
    expect(parseParams("steps = 6\n\n size=11,7 \nexpr = a=b")).toEqual({ params: { steps: "6", size: "11,7", expr: "a=b" } });
    expect(parseParams("")).toEqual({ params: {} });
    expect(parseParams("a =")).toEqual({ params: { a: "" } });
  });
  it("refuses what the store refuses, saying which line", () => {
    expect(parseParams("steps").error).toBe("line 1: want name = value");
    expect(parseParams("x=1\nSteps=6").error).toMatch(/^line 2: a name is a lowercase letter/);
    expect(parseParams("1x=1").error).toBeDefined();
    expect(parseParams("_x=1").error).toBeDefined();
    expect(parseParams(`${"n".repeat(33)}=1`).error).toMatch(/longer than 32/);
    expect(parseParams(`${"n".repeat(32)}=${"v".repeat(256)}`).error).toBeUndefined();
    expect(parseParams(`v=${"é".repeat(129)}`).error).toMatch(/longer than 256 bytes/); // bytes, not characters
    expect(parseParams("a=1\na=2").error).toBe("line 2: a is given twice");
    expect(parseParams(Array.from({ length: 17 }, (_, i) => `p${i}=1`).join("\n")).error).toBe("at most 16 params per part");
  });
  it("shows them sorted by name", () => {
    expect(paramsText({ steps: "6", size: "11,7" })).toBe("size=11,7 steps=6");
    expect(formatParams({ steps: "6", size: "11,7" })).toBe("size = 11,7\nsteps = 6");
    expect(paramsSuffix({ steps: "6" })).toBe(" · steps=6");
    expect(paramsSuffix(undefined)).toBe("");
    expect(sameParams(undefined, {})).toBe(true);
    expect(sameParams({ a: "1" }, { a: "2" })).toBe(false);
  });
});

const run = (o: Partial<Run>): Run => ({ id: "r", at: "", year: 2026, day: 1, part: 1, input: "s1", input_kind: "sample", verdict: "correct", mode: "native", metrics: {}, measurement_version: 1, seq: 1, label: "sample 1", code: "c1", ...o });
const sample = (o: Partial<Sample>): Sample => ({ id: "s1", short: "s1", index: 2, part: 1, expected: "16", provenance: "confirmed", input: "g\n", ...o });

describe("params in the badge, the samples list and the strip", () => {
  it("shows the params after the answer", () => {
    expect(badge(sample({ params: { steps: "6" } }), [], "c1").head).toBe("sample 2 · p1 → 16 · steps=6");
    expect(sampleFact(sample({ params: { steps: "6" } })).text).toBe("p1 expects 16 · steps=6");
  });
  it("counts only runs with the params as they are now", () => {
    const now = { steps: "6" };
    const ok = run({ params: now });
    const s = sample({ params: now, last: ok });
    expect(badge(s, [ok, run({ params: { steps: "5" }, verdict: "wrong" })], "c1")).toMatchObject({ tone: "pass", note: "1/1 runs pass" });
    expect(paramsStale(s)).toBe(false);
  });
  it("marks the latest run stale when the params changed since", () => {
    const old = run({ params: { steps: "5" } });
    const s = sample({ params: { steps: "6" }, last: old });
    expect(paramsStale(s)).toBe(true);
    expect(badge(s, [old], "c1")).toMatchObject({ tone: "stale", stale: true, note: "not run with these params" });
    expect(sampleFact(s)).toMatchObject({ tag: "◷", tone: "muted" });
    expect(sampleRatio([s], 1, "c1")).toMatchObject({ total: 1, pass: 1, stale: 1 });
    // Params added to a sample whose run had none: stale too.
    expect(paramsStale(sample({ params: { steps: "6" }, last: run({}) }))).toBe(true);
  });
});
