import { describe, expect, it } from "vitest";
import type { CommitPlan, StaleView } from "./api";
import { estimateText, staleLink, staleOffer, staleQuestion, unitName } from "./stalemodel";

describe("the header's stale link", () => {
  it("shows next to the total only when something is stale", () => {
    expect(staleLink(null)).toBeNull();
    expect(staleLink({})).toBeNull();
    expect(staleLink({ stale: 0 })).toBeNull();
    const l = staleLink({ stale: 14 });
    expect(l?.label).toBe("14 stale");
    expect(l?.title).toContain("aoc bench -stale");
    expect(staleLink({ stale: 1 })?.title).toMatch(/^1 part whose/);
  });
});

describe("the confirm", () => {
  const v: StaleView = {
    year: 2026, units: [{ day: 4, part: 2, reasons: ["shared"], why: "lib changed since its benchmark", measurements: 2 }],
    excluded: [], unknown: 0, days: [4], measurements: 2, parts: 1, word: "lib", summary: "1 part over 1 day, 2 measurements", estimate: 26,
  };
  it("asks once with the count and the estimate", () => {
    expect(staleQuestion(v)).toBe("Re-bench 1 part over 1 day, 2 measurements, ~26 s?");
    expect(staleQuestion({ ...v, estimate: 185 })).toBe("Re-bench 1 part over 1 day, 2 measurements, ~3 min?");
    expect(staleQuestion({ ...v, parts: 0, units: [] })).toBe("Nothing is stale.");
  });
  it("words estimates and names units like the CLI", () => {
    expect(estimateText(0)).toBe("~1 s");
    expect(estimateText(89)).toBe("~89 s");
    expect(estimateText(90)).toBe("~2 min");
    expect(unitName({ day: 4, part: 2 })).toBe("d04 p2");
    expect(unitName({ day: 12, part: 1, solution: "fast" })).toBe("d12 p1 (fast)");
    expect(unitName({ day: 12, part: 1, solution: "main" })).toBe("d12 p1");
  });
});

describe("the commit dialog's offer", () => {
  const plan = { stale: 3, stale_summary: "3 parts over 2 days, 5 measurements, ~2 min" } as CommitPlan;
  it("offers to re-bench the stale parts first when the plan says so", () => {
    expect(staleOffer(null)).toBeNull();
    expect(staleOffer({ ...plan, stale: 0 })).toBeNull();
    expect(staleOffer({ ...plan, stale: undefined })).toBeNull();
    const o = staleOffer(plan);
    expect(o?.label).toBe("[re-bench 3 stale parts first]");
    expect(o?.note).toContain("(3 parts over 2 days, 5 measurements, ~2 min)");
    expect(staleOffer({ ...plan, stale: 1 })?.label).toBe("[re-bench 1 stale part first]");
  });
});
