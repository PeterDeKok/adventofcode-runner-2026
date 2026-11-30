import { describe, expect, it } from "vitest";
import { clipped, fitLevel, type FitLevel } from "./stripfit";

describe("the strip's fit level", () => {
  it("is the lowest level that fits, asked in order", () => {
    const asked: FitLevel[] = [];
    expect(fitLevel((l) => { asked.push(l); return l >= 2; })).toBe(2);
    expect(asked).toEqual([0, 1, 2]);
  });
  it("is the full wording when it fits", () => {
    expect(fitLevel(() => true)).toBe(0);
  });
  it("wraps the button group when nothing else fits, without asking about it", () => {
    const asked: FitLevel[] = [];
    expect(fitLevel((l) => { asked.push(l); return false; })).toBe(3);
    expect(asked).toEqual([0, 1, 2]);
  });
});

describe("clipping", () => {
  it("is content wider than its box", () => {
    expect(clipped([{ scroll: 300, client: 300 }, { scroll: 120, client: 140 }])).toBe(false);
    expect(clipped([{ scroll: 300, client: 300 }, { scroll: 141, client: 140 }])).toBe(true);
    expect(clipped([])).toBe(false);
  });
});
