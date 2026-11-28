import { describe, expect, it } from "vitest";
import type { InputEntry, Run } from "./api";
import {
  answerFact, cardEntries, cellReadout, charLabel, colAt, displayText, entryName, entryTag, iTarget, nextFrom,
  numbersLine, pickerOrder, rareLine, sampleFact, sectionsLine, shapeLine, thousands,
} from "./inputsmodel";

const mine: InputEntry = { id: "a".repeat(64), short: "aaaaaaaaaa", kind: "input", personal: true };
const alice: InputEntry = { id: "b".repeat(64), short: "bbbbbbbbbb", kind: "input", owner: "alice" };
const s2: InputEntry = { id: "c".repeat(64), short: "cccccccccc", kind: "sample", index: 2, label: "edge case" };
const s1: InputEntry = { id: "d".repeat(64), short: "dddddddddd", kind: "sample", index: 1 };

describe("entries", () => {
  it("names by label, else owner, else short hash", () => {
    expect(entryName(s2)).toBe("edge case");
    expect(entryName(alice)).toBe("alice");
    expect(entryName({ ...alice, label: "shared" })).toBe("shared");
    expect(entryName(mine)).toBe("aaaaaaaaaa");
    expect(entryTag(mine)).toBe("your input");
    expect(entryTag(alice)).toBe("input");
    expect(entryTag(s1)).toBe("sample 1");
  });
  it("orders the picker: yours, other inputs, samples by number", () => {
    expect(pickerOrder([s2, alice, s1, mine]).map((e) => e.short[0])).toEqual(["a", "b", "d", "c"]);
    expect(iTarget([s2, alice, mine])).toBe(mine);
    expect(iTarget([s2, alice])).toBe(alice);
    expect(iTarget([])).toBeUndefined();
  });
  it("lists only your input and the samples in the card", () => {
    expect(cardEntries([s2, alice, s1, mine])).toEqual([mine, s1, s2]);
  });
});

describe("facts", () => {
  it("formats the shape line", () => {
    expect(shapeLine({ lines: 120, min_len: 260, max_len: 260, bytes: 31320, final_newline: true }))
      .toBe("120 lines × 260 · 31,320 bytes · final newline: yes");
    expect(shapeLine({ lines: 1, min_len: 3, max_len: 3, bytes: 3, final_newline: false }))
      .toBe("1 line × 3 · 3 bytes · final newline: no");
    expect(shapeLine({ lines: 4, min_len: 0, max_len: 17, bytes: 1, final_newline: true })).toContain("4 lines × 0–17 · 1 byte");
    expect(thousands(1234567)).toBe("1,234,567");
  });
  it("names invisible characters", () => {
    expect(charLabel(" ")).toBe("␠ space");
    expect(charLabel("\t")).toBe("⇥ tab");
    expect(charLabel("\r")).toBe("\\r");
    expect(charLabel(" ")).toBe(" ");
    expect(charLabel("​")).toBe("U+200B");
    expect(charLabel("#")).toBe("#");
    expect(displayText("a\tb")).toBe("a⇥b");
  });
  it("finds the column under the pointer", () => {
    expect(colAt(0, 9, 5)).toBe(0);
    expect(colAt(26.9, 9, 5)).toBe(2);
    expect(colAt(45, 9, 5)).toBeNull();
    expect(colAt(-1, 9, 5)).toBeNull();
    expect(colAt(3, 0, 5)).toBeNull();
    expect(cellReadout(8, 3)).toBe("line 8 · col 4 · x=3 y=7");
  });
  it("folds equal sections", () => {
    const sec = (lines: number, lo: number, hi: number) => ({ start: 0, lines, min_len: lo, max_len: hi });
    expect(sectionsLine([sec(1, 15, 15), sec(3, 7, 8), sec(3, 7, 8)], 3)).toBe("3 sections: 1 × 15, 2× (3 × 7–8)");
    expect(sectionsLine([sec(2, 5, 5), sec(2, 5, 5)], 150)).toBe("150 sections: 2× (2 × 5), … 148 more");
  });
  it("formats rare characters and numbers", () => {
    expect(rareLine([{ char: "S", at: [[3, 7]] }, { char: " ", at: [[0, 0], [4, 2]] }])).toBe("S at 3,7 · ␠ space at 0,0 4,2");
    expect(numbersLine({ count: 13, min: "-17", max: "98", negatives: true, max_digits: 2 })).toBe("13 numbers · -17 … 98 · negatives: yes · up to 2 digits");
    expect(numbersLine({ count: 1, min: "5", max: "5", negatives: false, max_digits: 1 })).toBe("1 number · 5 · negatives: no · up to 1 digit");
  });
  it("states answers and sample results compactly", () => {
    expect(answerFact(1, { value: "42", provenance: "accepted" })).toBe("p1 accepted 42");
    expect(answerFact(2)).toBe("p2 –");
    const last = { verdict: "wrong", answer: "7" } as Run;
    expect(sampleFact({ part: 1, expected: "4", provenance: "suggested" })).toEqual({ tag: "??", text: "p1 suggested 4", tone: "warn" });
    expect(sampleFact({ part: 1, expected: "4", provenance: "confirmed" })).toEqual({ tag: "--", text: "p1 expects 4", tone: "muted" });
    expect(sampleFact({ part: 2, expected: "4", provenance: "confirmed", last })).toEqual({ tag: "fail", text: "p2 expects 4 · got 7", tone: "bad" });
    expect(sampleFact({ part: 2, expected: "4", provenance: "confirmed", last: { ...last, verdict: "correct" } }).tag).toBe("pass");
  });
  it("knows where [more] continues", () => {
    expect(nextFrom(0, 50, 120)).toBe(50);
    expect(nextFrom(100, 20, 120)).toBeNull();
    expect(nextFrom(0, 0, 0)).toBeNull();
  });
});
