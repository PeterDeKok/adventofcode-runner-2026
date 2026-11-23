import { describe, expect, it } from "vitest";
import type { Problem, Upcoming } from "./api";
import { handleKey } from "./keys";
import { fix, mmss, notifyProblem, strip, unlockNotice, visits, watchMove, type StripInput } from "./readystrip";

const at = "2026-12-02T05:00:00Z";
const T = Date.parse(at);
const MIN = 60_000;

function up(over: Partial<Upcoming> = {}): Upcoming {
  return {
    year: 2026, day: 2, at, from: "2026-12-02T04:50:00Z", to: "2026-12-03T04:50:00Z",
    story: false, dir: "d02", notify_unlock: false, problems: [], ...over,
  };
}

function input(over: Partial<StripInput> = {}): StripInput {
  return {
    up: up(), now: T - 9 * MIN - 41_000, tab: "mine", year: 2026, day: 1, panel: false,
    visited: false, permission: "granted", daemonGone: false, ...over,
  };
}

const cookie: Problem = { code: "cookie", text: "session cookie locked", cmd: "aoc daemon unlock", action: "unlock" };
const clock: Problem = { code: "clock", text: "clock lead not measured: the fetch waits 3 s after unlock", info: true };
const code: Problem = { code: "code", text: "no code for day 2", cmd: "aoc new -year 2026 2", action: "new", dir: "d02" };
const watch: Problem = { code: "watch", text: "watch is on for day 1", action: "watch", watch_year: 2026, watch_day: 1, watch_part: 2, watch_solution: "fast" };

describe("the window", () => {
  it("counts down from 10 minutes before unlock, on every view and year", () => {
    expect(strip(input())?.line).toBe("Day 2 unlocks in 9:41");
    expect(strip(input({ now: T - 10 * MIN }))?.line).toBe("Day 2 unlocks in 10:00");
    expect(strip(input({ tab: "team" }))?.line).toBe("Day 2 unlocks in 9:41");
    expect(strip(input({ tab: "settings", day: 2 }))?.line).toBe("Day 2 unlocks in 9:41");
    expect(strip(input({ year: 2025, day: 2 }))?.line).toBe("Day 2 unlocks in 9:41"); // another year's day 2 is not the day
  });
  it("is closed before and after its window, and without a check", () => {
    expect(strip(input({ now: T - 10 * MIN - 1 }))).toBeNull();
    expect(strip(input({ now: Date.parse("2026-12-03T04:50:00Z") }))).toBeNull();
    expect(strip(input({ up: undefined }))).toBeNull();
  });
  it("hides the line on the locked day itself (its big countdown is there)", () => {
    expect(strip(input({ day: 2 }))).toBeNull();
    expect(strip(input({ day: 2, up: up({ problems: [code] }) }))).toMatchObject({ line: null, problems: [code] });
  });
  it("says the day is out after unlock until it is visited, story or not", () => {
    expect(strip(input({ now: T }))?.line).toBe("Day 2 is out");
    expect(strip(input({ now: T + 3 * 3600_000, up: up({ story: true }) }))?.line).toBe("Day 2 is out");
    expect(strip(input({ now: T + MIN, visited: true }))).toBeNull();
    expect(strip(input({ now: T + MIN, day: 2 }))).toBeNull();
  });
  it("counts a visit only on the day, at or after unlock, in its window", () => {
    expect(visits(up(), T - 1, "mine", 2026, 2)).toBe(false);
    expect(visits(up(), T, "mine", 2026, 2)).toBe(true);
    expect(visits(up(), T, "team", 2026, 2)).toBe(false);
    expect(visits(up(), T, "mine", 2025, 2)).toBe(false);
    expect(visits(up(), T, "mine", 2026, 1)).toBe(false);
    expect(visits(undefined, T, "mine", 2026, 2)).toBe(false);
  });
  it("formats the countdown as m:ss", () => {
    expect(mmss(9 * MIN + 41_000)).toBe("9:41");
    expect(mmss(-5)).toBe("0:00");
    expect(mmss(65 * MIN)).toBe("1:05:00");
  });
});

describe("problems", () => {
  it("lists the daemon's in order, amber unless info only", () => {
    const s = strip(input({ up: up({ problems: [clock, cookie] }) }))!;
    expect(s.problems.map((p) => p.code)).toEqual(["cookie", "clock"]);
    expect(s.amber).toBe(true);
    const calm = strip(input({ up: up({ problems: [clock] }) }))!;
    expect(calm.amber).toBe(false);
    expect(strip(input({ up: up({ problems: [] }) }))!.problems).toEqual([]);
  });
  it("disappear once the story is in", () => {
    expect(strip(input({ now: T + MIN, up: up({ story: true, problems: [cookie] }) }))!.problems).toEqual([]);
    expect(strip(input({ now: T + MIN, day: 2, up: up({ story: true, problems: [cookie] }) }))).toBeNull();
  });
  it("leave the locked day's ready check its own lines", () => {
    const vm: Problem = { code: "vm", text: "dev VM not warm", cmd: "aoc vm warm", action: "warm" };
    const s = strip(input({ day: 2, panel: true, up: up({ problems: [cookie, vm, code, clock, watch], notify_unlock: true }), permission: "default" }))!;
    expect(s.problems.map((p) => p.code)).toEqual(["code", "clock", "watch"]);
  });
  it("replace the daemon's list when the daemon is gone", () => {
    const s = strip(input({ daemonGone: true, up: up({ problems: [cookie, code] }) }))!;
    expect(s.problems).toEqual([{ code: "daemon", text: "daemon not reachable", cmd: "aoc daemon start" }]);
    expect(fix(s.problems[0], 2)).toEqual({ cmd: "aoc daemon start", prefix: "start:" });
    // Its window still holds; past it, nothing.
    expect(strip(input({ daemonGone: true, now: Date.parse("2026-12-03T04:50:00Z") }))).toBeNull();
  });
  it("adds the browser's notification permission only when the opt-in is on", () => {
    for (const permission of ["default", "denied", "unsupported"] as const) {
      expect(strip(input({ permission, up: up({ problems: [] }) }))!.problems).toEqual([]);
    }
    expect(notifyProblem(up({ notify_unlock: true }), "granted")).toBeNull();
    expect(notifyProblem(up({ notify_unlock: true }), "default")).toEqual({ code: "notify", text: "notifications not allowed yet", action: "ask" });
    expect(notifyProblem(up({ notify_unlock: true }), "denied")?.text).toBe("notifications blocked: allow notifications for this site");
    expect(notifyProblem(up({ notify_unlock: true }), "unsupported")?.info).toBe(true);
    const s = strip(input({ permission: "denied", up: up({ notify_unlock: true, problems: [watch, cookie] }) }))!;
    expect(s.problems.map((p) => p.code)).toEqual(["cookie", "notify", "watch"]);
  });
  it("offer their fix", () => {
    expect(fix(cookie, 2)).toEqual({ button: "[unlock]" });
    expect(fix({ code: "vm", text: "", action: "warm" }, 2)).toEqual({ button: "[warm VM]" });
    expect(fix(code, 2)).toEqual({ button: "[create d02/]" });
    expect(fix({ ...code, dir: "day 2" }, 2)).toEqual({ button: "[create day 2]" });
    expect(fix(watch, 2)).toEqual({ button: "[watch day 2 instead]" });
    expect(fix({ code: "notify", text: "", action: "ask" }, 2)).toEqual({ button: "[allow notifications]" });
    expect(fix(clock, 2)).toEqual({});
    expect(fix({ code: "vm", text: "dev VM images missing", cmd: "aoc vm build" }, 2)).toEqual({ cmd: "aoc vm build" });
  });
});

describe("watch day 2 instead", () => {
  it("turns the other day's watcher off and the day's part 1 on, same solution", () => {
    expect(watchMove(watch, up())).toEqual({ off: { year: 2026, day: 1 }, on: { year: 2026, day: 2, part: 1, solution: "fast" } });
    expect(watchMove({ ...watch, watch_solution: undefined, watch_year: 2025, watch_day: 12 }, up()))
      .toEqual({ off: { year: 2025, day: 12 }, on: { year: 2026, day: 2, part: 1, solution: "main" } });
    expect(watchMove({ ...watch, action: undefined }, up())).toBeNull(); // the day has no code yet
  });
});

describe("the desktop notification", () => {
  const on = up({ notify_unlock: true });
  it("is sent once, from 10 minutes before unlock, only when opted in and allowed", () => {
    expect(unlockNotice(on, T - 10 * MIN, "granted", false)).toEqual({ title: "Day 2 unlocks in 10 min", body: expect.any(String) });
    expect(unlockNotice(on, T - 4 * MIN - 30_000, "granted", false)?.title).toBe("Day 2 unlocks in 5 min"); // a tab opened late
    expect(unlockNotice(on, T - 10 * MIN, "granted", true)).toBeNull(); // sent already (another tab)
    expect(unlockNotice(up(), T - 10 * MIN, "granted", false)).toBeNull(); // not opted in
    for (const p of ["default", "denied", "unsupported"] as const) expect(unlockNotice(on, T - 10 * MIN, p, false)).toBeNull();
    expect(unlockNotice(on, T - 10 * MIN - 1, "granted", false)).toBeNull();
    expect(unlockNotice(on, T, "granted", false)).toBeNull();
    expect(unlockNotice(undefined, T - MIN, "granted", false)).toBeNull();
  });
});

describe("the key", () => {
  it("G goes to the day (g is go to day, u is the settings' undo)", () => {
    expect(handleKey({ pending: null }, "G", 12).action).toEqual({ kind: "upcoming" });
    expect(handleKey({ pending: "" }, "G", 12).action).toBeUndefined(); // ends a g jump, like any other key
  });
});
