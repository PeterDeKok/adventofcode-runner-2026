import { describe, expect, it } from "vitest";
import type { DayTile, PartTime, YearOverview } from "./api";
import {
  aggregate, axisPos, basisText, calendarColumns, dayCommit, dayList, dayRows, langTile, logAxis, median, shortSolve,
  solveBasis, starFill, stepDay, stripNext, tickLabel, tileStyle, tileSub, tileTime, uncommittedDays,
} from "./yearmodel";

const MS = 1e6;

function tile(day: number, over: Partial<DayTile> = {}): DayTile {
  return { day, unlock: `2015-12-${String(day).padStart(2, "0")}T05:00:00Z`, locked: false, stars: 2, story_parts: 2, input: true, ...over };
}

function pt(part: number, ns: number, source: "bench" | "run" = "run"): PartTime {
  return { day: 1, part, ns, source, canonical: source === "bench" || undefined };
}

function overview(over: Partial<YearOverview> = {}): YearOverview {
  return {
    year: 2015, days: 3, stars: 0, stars_max: 6, times: [], untimed: [], benchmarked: 0,
    part1: null, part2: null, all: null, slowest: null, solves: [], commits: null, uncommitted: 0,
    langs: ["go", "", "python"], runs: [4, 0, 2], ...over,
  };
}

describe("the calendar", () => {
  it("is one row for the 12-day years (A) and 13 + 12 for 25 days (B)", () => {
    expect(calendarColumns(12)).toBe(12);
    expect(calendarColumns(25)).toBe(13);
    expect(calendarColumns(13)).toBe(13);
    expect(calendarColumns(0)).toBe(1);
  });

  it("drops the status words but keeps times, countdowns and fetch reasons", () => {
    const now = Date.parse("2015-12-02T04:00:00Z");
    const sub = (t: DayTile, next = 2) => tileSub(t, next, now).text;
    expect(sub(tile(1, { stars: 1 }))).toBe("");
    expect(sub(tile(1, { stars: 0 }))).toBe("");
    expect(sub(tile(1, { stars: 2 }))).toBe("solved");
    expect(sub(tile(2, { locked: true, stars: 0 }))).toBe("01:00:00");
    expect(sub(tile(3, { locked: true, stars: 0 }))).toBe("Dec 3");
  });

  it("says why a day has nothing in one word, the reason in full for the tooltip", () => {
    const now = Date.parse("2015-12-02T04:00:00Z");
    expect(tileSub(tile(1, { stars: 0, input: false }), 2, now)).toEqual({ text: "no input", why: "input not fetched yet" });
    expect(tileSub(tile(1, { stars: 0, story_parts: 0 }), 2, now)).toEqual({ text: "no story", why: "story and input not fetched yet" });
    expect(tileSub(tile(1, { stars: 0, fetch: { state: "fetching", at: "" } }), 2, now)).toEqual({ text: "fetching", why: "fetching the story and input" });
    expect(tileSub(tile(1, { stars: 0, fetch: { state: "failed", error: "502", at: "" } }), 2, now)).toEqual({ text: "failed", why: "fetch failed: 502" });
    expect(tileSub(tile(1, { stars: 0, input: true }), 2, now).why).toBeUndefined();
    const far = tileSub(tile(2, { locked: true, stars: 0 }), 2, now - (2 * 24 + 4) * 3600_000);
    expect(far).toEqual({ text: "2d 05h", why: "unlocks in 2d 05:00:00" });
  });

  it("is never longer than 8 characters, so no block ellipsizes at 960 px", () => {
    const now = Date.parse("2015-12-02T04:00:00Z");
    const tiles = [
      tile(1, { stars: 0, input: false }), tile(1, { stars: 0, story_parts: 0 }),
      tile(1, { stars: 0, fetch: { state: "queued", at: "" } }), tile(1, { stars: 0, fetch: { state: "fetching", at: "" } }),
      tile(1, { stars: 0, fetch: { state: "failed", at: "", error: "a long reason" } }),
      tile(1, { stars: 2, times: [pt(1, 30 * 1000 * MS), pt(2, 29.99 * 1000 * MS)] }), tile(1, { stars: 2, times: [pt(1, 59 * 60_000 * MS), pt(2, MS)] }),
      tile(2, { locked: true, stars: 0 }), tile(25, { locked: true, stars: 0 }),
    ];
    for (const t of tiles) expect(tileSub(t, 2, now).text.length).toBeLessThanOrEqual(8);
    for (const ns of [999e3, 9.99 * MS, 999 * MS, 59.99 * 1000 * MS, 59 * 60_000 * MS + 59e9]) {
      const s = tileSub(tile(1, { stars: 1, times: [pt(1, ns)] }), 2, now);
      expect(s.tag).toBe("p1");
      expect(s.text.length).toBeLessThanOrEqual(6); // after the tag
    }
    expect(tileSub(tile(2, { locked: true, stars: 0 }), 2, now - 99 * 86400_000).text.length).toBeLessThanOrEqual(8);
  });
});

describe("a block's time", () => {
  it("is the sum of both parts' times, each with its source on hover", () => {
    const s = tileTime(tile(1, { stars: 2, times: [pt(1, 1.5 * MS, "bench"), pt(2, 1.9 * MS)] }));
    expect(s).toEqual({ text: "3.4 ms", why: "p1 1.5 ms (bench) · p2 1.9 ms (run) · sum 3.4 ms" });
  });
  it("says when its sum mixes a solve time with a process time", () => {
    const s = tileTime(tile(1, { stars: 2, times: [{ ...pt(1, 23_000, "bench"), timing: "harness" }, pt(2, 1.9 * MS)] }));
    expect(s.why).toBe("p1 23 µs (bench, solve call) · p2 1.9 ms (run) · sum 1.9 ms (mixed: a solve time and a process time, not one measure)");
  });
  it("is part 1's time with a p1 tag while only part 1 is solved", () => {
    expect(tileTime(tile(1, { stars: 1, times: [pt(1, 21 * MS)] })))
      .toEqual({ text: "21ms", tag: "p1", why: "p1 21 ms (run) · part 2 not solved" });
  });
  it("shows what is known when a solved part has no timed run, never a made-up sum", () => {
    expect(tileTime(tile(1, { stars: 2, times: [pt(2, 1.9 * MS)] })))
      .toEqual({ text: "1.9ms", tag: "p2", why: "p1 no timed run · p2 1.9 ms (run)" });
    expect(tileTime(tile(1, { stars: 2 }))).toEqual({ text: "solved", why: "p1 no timed run · p2 no timed run" });
    expect(tileTime(tile(1, { stars: 1 }))).toEqual({ text: "", why: "p1 no timed run · part 2 not solved" });
  });
  it("says when a benchmark is of an older method (°)", () => {
    expect(tileTime(tile(1, { stars: 1, times: [{ ...pt(1, MS, "bench"), canonical: true, older_method: true }] })).why)
      .toBe("p1 1.0 ms (bench ° older method) · part 2 not solved");
  });
  it("says when a benchmark failed the gate", () => {
    expect(tileTime(tile(1, { stars: 1, times: [{ ...pt(1, MS, "bench"), canonical: false }] })).why)
      .toBe("p1 1.0 ms (bench ≈) · part 2 not solved");
    expect(tileTime(tile(1, { stars: 1, times: [{ ...pt(1, MS, "bench"), canonical: true }] })).why)
      .toBe("p1 1.0 ms (bench) · part 2 not solved");
  });
});

describe("the year line", () => {
  it("fills the gold bar with the stars, empty without data", () => {
    expect(starFill({ year: 2015, days: 25, stars: 45, data: true })).toBe(0.9);
    expect(starFill({ year: 2017, days: 25, stars: 0, data: false })).toBe(0);
    expect(starFill({ year: 2026, days: 12, stars: 30, data: true })).toBe(1);
  });
});

describe("solve times", () => {
  it("count from unlock in the current year and from your start before, worded once", () => {
    expect(solveBasis(2026, 2026)).toBe("unlock");
    expect(solveBasis(2015, 2026)).toBe("start");
    expect(basisText("unlock")).toContain("unlock");
    expect(basisText("start")).toContain("started");
  });

  it("are short: m:ss, h:mm:ss, >24h", () => {
    expect(shortSolve(18 * 60 + 7)).toBe("18:07");
    expect(shortSolve(3600 + 33)).toBe("1:00:33");
    expect(shortSolve(86400)).toBe(">24h");
    expect(shortSolve(null)).toBe("–");
  });
});

describe("aggregates", () => {
  it("interpolate the median like the server's box stats", () => {
    expect(median([10, 20])).toBe(15);
    expect(median([3, 1, 2])).toBe(2);
    expect(median([])).toBeNull();
    expect(aggregate([3, null, 1, 2])).toEqual({ min: 1, median: 2, max: 3, total: 6 });
    expect(aggregate([null])).toBeNull();
  });
});

describe("the commit column", () => {
  it("is ✓ when every solved part is committed, ~ when changed since, – otherwise", () => {
    expect(dayCommit({ day: 1, parts: ["abc", "abc"] }, [1, 2])).toBe("✓");
    expect(dayCommit({ day: 1, parts: ["abc", "abc"], changed: true }, [1, 2])).toBe("~");
    expect(dayCommit({ day: 1, parts: ["abc", ""] }, [1, 2])).toBe("–");
    expect(dayCommit({ day: 1, parts: ["abc", ""] }, [1])).toBe("✓");
    expect(dayCommit({ day: 1, parts: ["", ""] }, [])).toBe("–");
  });
});

describe("rows", () => {
  const v = overview({
    times: [{ day: 1, part: 1, ns: 2 * MS, source: "bench" }, { day: 1, part: 2, ns: 400 * MS, source: "run" }],
    untimed: [{ day: 3, part: 1, ns: 0 }],
    solves: [
      { day: 1, part: 1, at: "", official_s: 3600, yours_s: 600 },
      { day: 1, part: 2, at: "", official_s: 7200 },
      { day: 3, part: 1, at: "", official_s: 100, yours_s: 50 },
    ],
    commits: [{ day: 1, parts: ["a", "a"], changed: true }, { day: 2, parts: ["", ""] }, { day: 3, parts: ["", ""] }],
  });
  const tiles = [tile(1), tile(2, { stars: 0 }), tile(3, { stars: 1 })];

  it("take language, runs, bench, solve times on the basis, and commit marks", () => {
    const rs = dayRows(v, tiles, "start");
    expect(rs.map((r) => r.lang)).toEqual(["go", "", "python"]);
    expect(rs.map((r) => r.runs)).toEqual([4, 0, 2]);
    expect(rs.map((r) => r.bench)).toEqual([true, false, false]);
    expect(rs[0].solve).toEqual([600, null]); // yours: part 2 has none recorded
    expect(dayRows(v, tiles, "unlock")[0].solve).toEqual([3600, 7200]);
    expect(rs.map((r) => r.commit)).toEqual(["~", "–", "–"]);
    expect(rs[2].time[0]?.ns).toBe(0); // solved without a run
    expect(uncommittedDays(rs)).toEqual([1, 3]); // day 2 has nothing solved
  });

  it("have no commit column without a git repo", () => {
    expect(dayRows(overview(), tiles, "start").every((r) => r.commit === null)).toBe(true);
  });
});

describe("the year strip", () => {
  const now = Date.parse("2026-12-07T05:09:19Z");
  it("counts down to the next unlock in the current year", () => {
    const n = stripNext({ days: [tile(1)], next: { day: 8, at: "2026-12-08T05:00:00Z" }, now, uncommitted: [] });
    expect(n).toMatchObject({ long: "day 08 in", short: "d08 in", time: "23:50:41", day: 8, countdown: true });
  });

  it("names the first open part of a past year", () => {
    const n = stripNext({ days: [tile(1), tile(2, { stars: 1 }), tile(3, { stars: 0 })], now, uncommitted: [] });
    expect(n).toMatchObject({ long: "day 02 part 2 open", short: "d02 p2 open", day: 2, done: false });
  });

  it("says all stars when the year is done, and opens the first uncommitted day", () => {
    const n = stripNext({ days: [tile(1), tile(2)], now, uncommitted: [2] });
    expect(n).toMatchObject({ long: "all ★", day: 2, done: true });
    expect(stripNext({ days: [tile(1)], now, uncommitted: [] }).day).toBeNull();
    expect(dayList([4, 11])).toBe("(days 04, 11)");
    expect(dayList([4])).toBe("(day 04)");
    expect(dayList([1, 2, 3, 4, 5])).toBe("(days 01, 02, 03, 04, …)");
  });
});

describe("the log axis", () => {
  it("has ticks from 1 ms to 10 s, widened a decade at a time", () => {
    expect(logAxis([2 * MS]).ticks).toEqual([1e6, 1e7, 1e8, 1e9, 1e10]);
    expect(logAxis([0.2 * MS, 30e9]).ticks).toEqual([1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11]);
    const ax = logAxis([]);
    expect(axisPos(1e6, ax)).toBe(0);
    expect(axisPos(1e8, ax)).toBeCloseTo(0.5);
    expect(axisPos(1e12, ax)).toBe(1);
    expect(axisPos(0, ax)).toBe(0);
    expect(ax.ticks.map(tickLabel)).toEqual(["1 ms", "10 ms", "100 ms", "1 s", "10 s"]);
    expect(tickLabel(1e5)).toBe("100 µs");
  });
});

describe("language tiles", () => {
  it("use each language's own colour, Python yellow, and a neutral fallback", () => {
    expect(langTile("go")).toMatchObject({ label: "Go" });
    expect(langTile("python")?.rgb).toEqual([255, 212, 59]);
    expect(langTile("node")?.label).toBe("JS");
    expect(langTile("zig")).toEqual({ label: "Zi", title: "zig", rgb: null });
    expect(langTile("")).toBeNull();
    expect(tileStyle([255, 212, 59]).color).toBe("rgb(255,241,190)");
  });
});

describe("j / k", () => {
  it("move one day, within the year", () => {
    expect(stepDay(1, -1, 25)).toBe(1);
    expect(stepDay(24, 1, 25)).toBe(25);
    expect(stepDay(25, 1, 25)).toBe(25);
  });
});
