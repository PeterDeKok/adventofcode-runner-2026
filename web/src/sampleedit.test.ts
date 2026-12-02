import { describe, expect, it } from "vitest";
import type { DeclinedSample } from "./api";
import {
  declinedLine, declinePrompt, declineScope, deletePrompt, dropPrompt, editHint, editPlan, editStart, sampleConfirmLine,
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
    expect(start).toEqual({ text: "1 2\n3\n", p1: "6", p2: "" });
  });
  it("stores text with LF and one final newline, as the story's blocks", () => {
    expect(storedText("a\r\nb")).toBe("a\nb\n");
    expect(storedText("a\nb\n\n\n")).toBe("a\nb\n");
  });
  it("saves new text as a new sample, the same text with new answers in place", () => {
    expect(editPlan(start, { ...start, text: "1 2\n4" }, false)).toEqual({ kind: "save", newText: true, input: "1 2\n4\n", p1: "6", p2: "" });
    expect(editPlan(start, { ...start, text: "1 2\r\n3\n\n" }, false)).toEqual({ kind: "none" });
    expect(editPlan(start, { ...start, p2: " 9 " }, false)).toEqual({ kind: "save", newText: false, input: "1 2\n3\n", p1: "6", p2: "9" });
    // An unchanged suggestion is saved: saving confirms it.
    expect(editPlan(start, start, true)).toMatchObject({ kind: "save", newText: false });
  });
  it("refuses an empty text, no answer at all", () => {
    expect(editPlan(start, { ...start, text: " \n" }, false)).toMatchObject({ kind: "error" });
    expect(editPlan(start, { ...start, p1: " " }, false)).toMatchObject({ kind: "error" });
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
