import { describe, expect, it } from "vitest";
import type { Run, Sample } from "./api";
import { answerAfter, badge, blockText, confirmTarget, mapStory, sampleKey, type Token } from "./storysamples";

const sample = (over: Partial<Sample>): Sample => ({ id: "a", short: "a", index: 1, part: 1, expected: "14", provenance: "suggested", input: "3\n1\n4\n", ...over });
const run = (over: Partial<Run>): Run => ({ id: "r", at: "", year: 2026, day: 2, part: 1, input: "a", input_kind: "sample", verdict: "correct", mode: "native", metrics: {}, measurement_version: 1, seq: 1, label: "sample 1", code: "c1", answer: "14", ...over });

// Invented story: part 1 shows a block, a redraw, its answer; part 2 reuses the block and has its own answer.
const tokens: Token[] = [
  { kind: "block", article: 0, text: "3\n1\n4" },
  { kind: "em", article: 0, text: "8" },
  { kind: "block", article: 0, text: "x\ny\n" },
  { kind: "em", article: 0, text: "14" },
  { kind: "em", article: 1, text: "14" },
  { kind: "em", article: 1, text: "196" },
];

describe("samples in the story", () => {
  it("finds a sample by its block's text, whatever the final newlines", () => {
    expect(blockText("1\n2")).toBe("1\n2\n");
    expect(blockText("1\n2\n\n")).toBe("1\n2\n");
    const m = mapStory(tokens, [sample({})]);
    expect(Object.keys(m.byBlock)).toEqual(["0"]);
  });
  it("finds the expected answer after the block, in the sample's part", () => {
    const p1 = sample({});
    const p2 = sample({ part: 2, expected: "196" });
    const m = mapStory(tokens, [p2, p1]);
    expect(m.byBlock[0].map((s) => s.part)).toEqual([1, 2]);
    expect(m.answerAt).toEqual({ 3: sampleKey(p1), 5: sampleKey(p2) });
    expect(m.order).toEqual([sampleKey(p1), sampleKey(p2)]);
  });
  it("leaves out samples that are not in the story, and answers not found", () => {
    const m = mapStory(tokens, [sample({ input: "9\n" }), sample({ id: "b", input: "x\ny\n", expected: "nope" })]);
    expect(m.byBlock[2].map((s) => s.id)).toEqual(["b"]);
    expect(m.answerAt).toEqual({});
    expect(m.order).toEqual(["b/1"]);
  });
  it("c confirms the first unconfirmed sample in story order", () => {
    const later = sample({ id: "b", input: "x\ny\n" });
    const first = sample({ provenance: "confirmed" });
    const outside = sample({ id: "z", input: "q\n" });
    const all = [outside, later, first];
    const m = mapStory(tokens, all);
    expect(confirmTarget(m.order, all)?.id).toBe("b");
    expect(confirmTarget([], [outside])?.id).toBe("z");
    expect(confirmTarget(m.order, [first])).toBeNull();
  });
});

describe("the badge", () => {
  it("unconfirmed: waits for confirm, says how the latest run went", () => {
    expect(badge(sample({}), [], "c1")).toMatchObject({ tone: "unconfirmed", head: "sample 1 · p1 → 14", note: "unconfirmed" });
    expect(badge(sample({ last: run({ verdict: "wrong", answer: "12" }) }), [], "c1").note).toBe("unconfirmed · got 12");
  });
  it("confirmed and passing: the runs of this code", () => {
    const s = sample({ provenance: "confirmed", last: run({}) });
    expect(badge(s, [run({}), run({}), run({ code: "old", verdict: "wrong" })], "c1")).toMatchObject({ tone: "pass", note: "2/2 runs pass" });
  });
  it("failing: red, with what it printed", () => {
    const s = sample({ provenance: "confirmed", last: run({ verdict: "wrong", answer: "12" }) });
    expect(badge(s, [], "c1")).toMatchObject({ tone: "fail", note: "got 12" });
  });
  it("stale: its runs were of older code", () => {
    const s = sample({ provenance: "confirmed", last: run({ code: "old" }) });
    expect(badge(s, [run({ code: "old" })], "c1")).toMatchObject({ tone: "stale", stale: true });
  });
  it("never run", () => {
    expect(badge(sample({ provenance: "confirmed" }), [], "c1").tone).toBe("idle");
  });
});

describe("use as sample", () => {
  it("fills in the answer right after the block, not one past the next block", () => {
    expect(answerAfter(tokens, 0)).toBe("8");
    expect(answerAfter(tokens, 2)).toBe("14");
    expect(answerAfter([{ kind: "block", article: 0, text: "1" }, { kind: "block", article: 0, text: "2" }, { kind: "em", article: 0, text: "3" }], 0)).toBe("");
  });
});
