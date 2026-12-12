import { describe, expect, it } from "vitest";
import type { CommitPlan, StaleView } from "./api";
import { defaultChoice, estimateText, leftOut, staleChoices, staleLink, staleOffer, staleQuestion, unitName } from "./stalemodel";

describe("the header's not-current link", () => {
  it("shows next to the total whenever a solved part has no current benchmark", () => {
    expect(staleLink(null)).toBeNull();
    expect(staleLink({})).toBeNull();
    expect(staleLink({ stale: 0, not_current: 0 })).toBeNull();
    // Nothing stale, but parts left out or never benchmarked: still shown.
    const l = staleLink({ stale: 0, not_current: 14 });
    expect(l?.label).toBe("14 not current");
    expect(l?.title).toContain("aoc bench -stale");
    expect(l?.title).toContain("0 stale only because shared code changed");
    expect(staleLink({ stale: 1, not_current: 1 })?.title).toMatch(/^1 solved part without/);
    // The stale count alone does not make the link (not_current covers it).
    expect(staleLink({ stale: 3 })).toBeNull();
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

describe("the dialog's two lists and choices", () => {
  const v: StaleView = {
    year: 2026, units: [], days: [], measurements: 0, parts: 0, word: "shared code", summary: "nothing is stale", estimate: 0,
    excluded: [
      { day: 1, part: 1, code: "own_unknown", why: "cannot tell", anyway: true, measurements: 1 },
      { day: 7, part: 2, code: "uncommitted", why: "commit it first" },
      { day: 8, part: 1, code: "never_benched", why: "never benchmarked on your input", anyway: true, measurements: 1 },
      { day: 9, part: 1, code: "not_solved", why: "not solved" },
    ],
    unknown: 1, not_current: 3, anyway: 2, anyway_measurements: 2, all_days: [1, 8],
    all_parts: 2, all_summary: "2 parts over 2 days (all benched anyway), 2 measurements", all_estimate: 26,
  };
  it("lists what is not current apart from the parts not solved", () => {
    const { left, unsolved } = leftOut(v);
    expect(left.map(unitName)).toEqual(["d01 p1", "d07 p2", "d08 p1"]);
    expect(unsolved.map(unitName)).toEqual(["d09 p1"]);
  });
  it("still opens and offers [a] when nothing is stale, [a] the default then", () => {
    const c = staleChoices(v);
    expect(c.stale).toEqual({ n: 0, text: "nothing is stale" });
    expect(c.all).toEqual({ n: 2, text: "2 parts over 2 days (all benched anyway), 2 measurements, ~26 s" });
    expect(defaultChoice(v, false)).toBe("all");
    expect(defaultChoice({ ...v, parts: 1 }, false)).toBe("stale");
    expect(defaultChoice({ ...v, parts: 1 }, true)).toBe("all");
    expect(defaultChoice({ ...v, all_parts: 0 }, false)).toBe("stale");
    expect(defaultChoice(null, false)).toBe("stale");
    expect(staleChoices({ ...v, all_parts: 0 }).all).toEqual({ n: 0, text: "nothing to benchmark" });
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
