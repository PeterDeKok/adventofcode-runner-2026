import { describe, expect, it } from "vitest";
import type { Run, Sample } from "./api";
import { afterUnlock, confirmVisible, stepTab, tabLabels } from "./daytabs";
import { handleKey } from "./keys";

const run = (verdict: Run["verdict"]): Run => ({ id: "r", at: "", year: 2026, day: 7, part: 1, input: "x", input_kind: "sample", verdict, mode: "native", metrics: {}, measurement_version: 1, seq: 1, label: "sample 1", code: "c" });
const sample = (part: number, last?: Run): Sample => ({ id: "s", short: "s", index: 1, part, expected: "1", provenance: "confirmed", input: "1\n", last });

describe("tab labels", () => {
  it("carry the state: samples passed, runs, benchmarks", () => {
    const l = tabLabels({ samples: [sample(1, run("correct")), sample(1, run("wrong")), sample(2, run("correct"))], runs: [run("correct"), run("wrong")], benchmarks: [], code_hash: "c" }, 1);
    expect(l.inputs.count).toBe("1/2");
    expect(l.runs.count).toBe("2");
    expect(l.stats.count).toBe("·");
    expect(l.keys.name).toBe("keys");
  });
  it("say · for none, and before the day is loaded", () => {
    const l = tabLabels(null, 1);
    expect([l.inputs.count, l.runs.count, l.stats.count]).toEqual(["·", "·", "·"]);
  });
});

describe("switching", () => {
  it("f and F step around", () => {
    expect(stepTab("story", 1)).toBe("inputs");
    expect(stepTab("keys", 1)).toBe("story");
    expect(stepTab("story", -1)).toBe("keys");
    expect(handleKey({ pending: null }, "f", 12).action).toEqual({ kind: "tab", delta: 1 });
    expect(handleKey({ pending: null }, "F", 12).action).toEqual({ kind: "tab", delta: -1 });
  });
  it("never switches by itself, except to the story when the day you are on unlocks", () => {
    expect(afterUnlock("runs", { day: 8, locked: true }, { day: 8, locked: false })).toBe("story");
    expect(afterUnlock("runs", { day: 7, locked: true }, { day: 8, locked: false })).toBe("runs"); // another day
    expect(afterUnlock("runs", { day: 8, locked: false }, { day: 8, locked: false })).toBe("runs");
    expect(afterUnlock("runs", null, { day: 8, locked: false })).toBe("runs");
  });
  it("c only acts where the samples are in sight", () => {
    expect(confirmVisible("story")).toBe(true);
    expect(confirmVisible("inputs")).toBe(true);
    expect(confirmVisible("runs")).toBe(false);
    expect(confirmVisible("stats")).toBe(false);
  });
});
