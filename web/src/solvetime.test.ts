import { describe, expect, it } from "vitest";
import type { DayView, Part } from "./api";
import { solveCell, solveTime, starLine, wantsStart } from "./solvetime";

const tz = "Europe/Amsterdam";

describe("solveTime", () => {
  it("is h:mm:ss below a day, >24h from a day on, a dash without a time", () => {
    expect(solveTime(0)).toBe("0:00:00");
    expect(solveTime(754)).toBe("0:12:34");
    expect(solveTime(3599.9)).toBe("0:59:59"); // truncated, as AoC does
    expect(solveTime(36005)).toBe("10:00:05");
    expect(solveTime(86399)).toBe("23:59:59");
    expect(solveTime(86400)).toBe(">24h");
    expect(solveTime(30 * 86400)).toBe(">24h");
    expect(solveTime(undefined)).toBe("—");
    expect(solveTime(null)).toBe("—");
    expect(solveTime(-1)).toBe("—");
  });
});

describe("starLine", () => {
  it("shows both times, and the star's exact moment on hover", () => {
    const l = starLine({ at: "2026-12-02T05:12:34Z", official_s: 754, yours_s: 490 }, tz);
    expect(`${l.official} · ${l.yours}`).toBe("★ 0:12:34 · yours 0:08:10");
    expect(l.title).toContain("2 Dec 2026, 06:12:34");
  });
  it("says so when the day has no start", () => {
    const l = starLine({ at: "2026-12-02T05:12:34Z", official_s: 90000 }, tz);
    expect(`${l.official} · ${l.yours}`).toBe("★ >24h · yours —");
    expect(l.title).toContain("not recorded");
  });
});

describe("solveCell", () => {
  it("has the rank only where the team data gives one", () => {
    const s = { day: 2, part: 1, at: "2026-12-02T05:12:34Z", official_s: 754, yours_s: 490 };
    expect(solveCell(s, tz)).toMatchObject({ official: "0:12:34", yours: "0:08:10", rank: "" });
    const r = solveCell({ ...s, rank: 3 }, tz);
    expect(r.rank).toBe("#3");
    expect(r.title).toContain("#3 on the private leaderboard");
    expect(r.title).toContain("06:12:34");
  });
});

describe("wantsStart", () => {
  const part = (p: Partial<Part>): Part => ({ part: 1, wrong_count: 0, ...p });
  const view = (over: Partial<DayView>): DayView => ({
    year: 2026, day: 2, unlock: "2026-12-02T05:00:00Z", locked: false, title: "", articles: [], input: true, samples: [], runs: [],
    submissions: [], parts: [part({}), part({ part: 2 })], solutions: ["main"], benchmarks: [], repo: "", code: true, fetched: {}, ...over,
  });
  const on = { shown: true, visible: true, sent: new Set<string>() };
  it("reports an unlocked day shown in a visible tab, once", () => {
    expect(wantsStart(view({}), on)).toBe("2026/2");
    expect(wantsStart(view({}), { ...on, sent: new Set(["2026/2"]) })).toBeNull();
    expect(wantsStart(view({ year: 2015 }), { ...on, sent: new Set(["2026/2"]) })).toBe("2015/2");
  });
  it("never for a locked, hidden or other view, or a day already started or solved", () => {
    expect(wantsStart(null, on)).toBeNull();
    expect(wantsStart(view({ locked: true }), on)).toBeNull();
    expect(wantsStart(view({}), { ...on, visible: false })).toBeNull();
    expect(wantsStart(view({}), { ...on, shown: false })).toBeNull();
    expect(wantsStart(view({ start: { at: "2026-12-02T05:01:00Z", trigger: "run" } }), on)).toBeNull();
    expect(wantsStart(view({ parts: [part({ accepted: "1", star: { at: "2026-12-01T06:00:00Z", official_s: 60 } })] }), on)).toBeNull();
  });
});
