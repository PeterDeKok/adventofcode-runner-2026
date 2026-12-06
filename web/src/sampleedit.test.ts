import { describe, expect, it } from "vitest";
import type { DeclinedSample } from "./api";
import {
  declinedLine, declinePrompt, declineScope, deletePrompt, dropPrompt, editHint, editParams, editPlan, editStart, paramsShared, sampleConfirmLine,
  sampleDeclineLine, sampleDeleteLine, sampleRestoreLine, storedText,
} from "./sampleedit";

const s = { id: "x", part: 2, short: "1a2b3c4d", index: 3, expected: "48", provenance: "confirmed" as const };

describe("sample commands", () => {
  it("confirms as is without -answer", () => {
    expect(sampleConfirmLine(7, s)).toBe("samples confirm -day 7 -part 2 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "  ")).toBe("samples confirm -day 7 -part 2 1a2b3c4d");
  });
  it("quotes a corrected answer for the command line", () => {
    expect(sampleConfirmLine(7, s, " 49 ")).toBe("samples confirm -day 7 -part 2 -answer=49 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "a b")).toBe("samples confirm -day 7 -part 2 -answer='a b' 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "it's")).toBe(`samples confirm -day 7 -part 2 -answer='it'\\''s' 1a2b3c4d`);
    expect(sampleConfirmLine(7, s, "-5")).toBe("samples confirm -day 7 -part 2 -answer=-5 1a2b3c4d");
  });
  it("declines, drops, deletes and restores, remembered", () => {
    expect(sampleDeclineLine(7, s)).toBe("samples decline -day 7 -part 2 1a2b3c4d");
    expect(sampleDeleteLine(7, s.short, 2)).toBe("samples delete -day 7 -part 2 1a2b3c4d");
    expect(sampleDeleteLine(7, s.short)).toBe("samples delete -day 7 1a2b3c4d");
    expect(sampleRestoreLine(7, { short: "1a2b3c4d" })).toBe("samples restore -day 7 1a2b3c4d");
    expect(sampleRestoreLine(7, { short: "1a2b3c4d", part: 1 })).toBe("samples restore -day 7 -part 1 1a2b3c4d");
  });
  it("declines only the part when the other part is a confirmed sample", () => {
    const sug = { ...s, provenance: "suggested" as const };
    expect(declineScope(sug, [sug])).toBe("whole");
    expect(declineScope(sug, [sug, { id: "x", part: 1, provenance: "suggested" }])).toBe("whole");
    expect(declineScope(sug, [sug, { id: "y", part: 1, provenance: "confirmed" }])).toBe("whole");
    const conf = [sug, { id: "x", part: 1, provenance: "confirmed" as const }];
    expect(declineScope(sug, conf)).toBe("part");
    expect(declinePrompt(sug, conf)).toContain("Part 1 stays a confirmed sample");
    expect(declinePrompt(sug, [sug])).toContain("never suggested again");
  });
  it("says a drop of the last part deletes the sample", () => {
    expect(dropPrompt(s, [s])).toContain("its last one: the sample is deleted");
    expect(dropPrompt(s, [s, { id: "x", part: 1 }])).toContain("no longer run for it");
    expect(deletePrompt(3)).toContain("Delete sample 3?");
  });
});

describe("sample editor", () => {
  const start = editStart("1 2\n3\n", [{ part: 1, expected: "6" }]);
  it("opens with the text and each part's answer", () => {
    expect(start).toEqual({ text: "1 2\n3\n", p1: "6", p2: "", params1: "", params2: "", same: false });
  });
  it("stores text with LF and one final newline, as the story's blocks", () => {
    expect(storedText("a\r\nb")).toBe("a\nb\n");
    expect(storedText("a\nb\n\n\n")).toBe("a\nb\n");
  });
  it("saves new text as a new sample, the same text with new answers in place", () => {
    expect(editPlan(start, { ...start, text: "1 2\n4" }, false)).toEqual({ kind: "save", newText: true, input: "1 2\n4\n", p1: "6", p2: "", params: { p1: {}, p2: {} } });
    expect(editPlan(start, { ...start, text: "1 2\r\n3\n\n" }, false)).toEqual({ kind: "none" });
    expect(editPlan(start, { ...start, p2: " 9 " }, false)).toEqual({ kind: "save", newText: false, input: "1 2\n3\n", p1: "6", p2: "9", params: { p1: {}, p2: {} } });
    // An unchanged suggestion is saved: saving confirms it.
    expect(editPlan(start, start, true)).toMatchObject({ kind: "save", newText: false });
  });
  it("refuses an empty text, no answer at all", () => {
    expect(editPlan(start, { ...start, text: " \n" }, false)).toMatchObject({ kind: "error" });
    expect(editPlan(start, { ...start, p1: " " }, false)).toMatchObject({ kind: "error" });
  });
  it("opens with each part's params, ticked as shared when both parts have the same", () => {
    const both = editStart("g\n", [{ part: 1, expected: "16", params: { steps: "6" } }, { part: 2, expected: "50", params: { steps: "6" } }]);
    expect(both).toMatchObject({ params1: "steps = 6", params2: "steps = 6", same: true });
    expect(paramsShared(both)).toBe(true);
    const apart = editStart("g\n", [{ part: 1, expected: "16", params: { steps: "6" } }, { part: 2, expected: "50", params: { steps: "10", size: "11,7" } }]);
    expect(apart).toMatchObject({ params2: "size = 11,7\nsteps = 10", same: false });
    // One part: never shared, whatever the tick says.
    expect(paramsShared({ ...start, same: true })).toBe(false);
  });
  it("saves params per part: shared copies part 1's, a part without an answer gets none", () => {
    const both = editStart("g\n", [{ part: 1, expected: "16" }, { part: 2, expected: "50" }]);
    expect(both.same).toBe(true); // no params on either: the same
    expect(editPlan(both, { ...both, params1: "steps = 6" }, false)).toMatchObject({ kind: "save", params: { p1: { steps: "6" }, p2: { steps: "6" } } });
    expect(editPlan(both, { ...both, same: false, params1: "steps = 6", params2: "steps=10" }, false)).toMatchObject({ params: { p1: { steps: "6" }, p2: { steps: "10" } } });
    expect(editPlan(both, { ...both, same: false, p2: "", params2: "steps = 10" }, false)).toMatchObject({ params: { p1: {}, p2: {} } });
    // A params change alone is a change; the same params again are none.
    const withP = editStart("g\n", [{ part: 1, expected: "16", params: { steps: "6" } }]);
    expect(editPlan(withP, { ...withP, params1: "steps=6\n" }, false)).toEqual({ kind: "none" });
    expect(editPlan(withP, { ...withP, params1: "steps = 7" }, false)).toMatchObject({ kind: "save", params: { p1: { steps: "7" } } });
    expect(editPlan(withP, { ...withP, params1: "" }, false)).toMatchObject({ kind: "save", params: { p1: {} } });
  });
  it("refuses params that break the rules, inline", () => {
    const both = editStart("g\n", [{ part: 1, expected: "16" }, { part: 2, expected: "50" }]);
    expect(editParams({ ...both, params1: "Steps = 6" }).error).toMatch(/^params: line 1: a name is/);
    expect(editParams({ ...both, same: false, params2: "\nsteps" }).error).toBe("part 2 params: line 2: want name = value");
    expect(editPlan(both, { ...both, params1: "a=1\na=2" }, false)).toMatchObject({ kind: "error", why: "params: line 2: a is given twice" });
  });
  it("says new text makes a new sample", () => {
    expect(editHint(start, start)).not.toContain("new sample");
    expect(editHint(start, { ...start, text: "x" })).toContain("saved as a new sample");
  });
});

describe("declined list", () => {
  const d = (over: Partial<DeclinedSample>): DeclinedSample => ({ id: "x", short: "1a2b3c4d5e", how: "declined", input: "1\n", ...over });
  it("says what went, how and when", () => {
    expect(declinedLine(d({ p1: { value: "14", provenance: "suggested" }, at: "2026-12-01T05:00:00Z" }))).toBe("sample 1a2b3c4d5e · p1 14 · declined 2026-12-01");
    expect(declinedLine(d({ part: 2, how: "deleted", p2: { value: "9", provenance: "confirmed" } }))).toBe("part 2 of sample 1a2b3c4d5e · p2 9 · deleted");
    expect(declinedLine(d({ how: "edited", replaced_by: "ffff000011" }))).toBe("sample 1a2b3c4d5e · edited into ffff000011");
    expect(declinedLine(d({ how: "dropped" }))).toBe("sample 1a2b3c4d5e · dropped (all answers removed)");
    expect(declinedLine(d({ part: 1, how: "withdrawn", p1: { value: "7", provenance: "suggested" }, at: "2026-12-02T05:00:00Z" })))
      .toBe("part 1 of sample 1a2b3c4d5e · p1 7 · withdrawn by a newer parser 2026-12-02");
  });
});
