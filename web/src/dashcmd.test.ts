import { describe, expect, it } from "vitest";
import { completeDash, expandPrefix, parseDash, profileLine, scope, type DashCtx } from "./dashcmd";

describe("profile in the day view", () => {
  const inDay: DashCtx = { ...baseCtx(), day: 5 };
  it("profiles the day's part shown, or the part given, with the solution", () => {
    expect(profileLine("profile", inDay, 2, "main")).toBe("profile 5 -p 2");
    expect(profileLine("profile 1", inDay, 2, "main")).toBe("profile 5 -p 1");
    expect(profileLine("  profile part 2 ", inDay, 1, "fast")).toBe("profile 5 -p 2 -s fast");
    expect(profileLine("profile p1", inDay, 2, "main")).toBe("profile 5 -p 1");
  });
  it("leaves the CLI's own grammar, and other views, to the CLI", () => {
    expect(profileLine("profile 3 -p 1", inDay, 1, "main")).toBeNull();
    expect(profileLine("profile -samples 200 5", inDay, 1, "main")).toBeNull();
    expect(profileLine("profile 7", inDay, 1, "main")).toBeNull();
    expect(profileLine("profile", baseCtx(), 1, "main")).toBeNull();
    expect(profileLine("run", inDay, 1, "main")).toBeNull();
  });
  it("is offered in the day view only, then its parts", () => {
    expect(completeDash("prof", inDay)).toEqual([{ text: "profile ", help: expect.stringContaining("not a benchmark"), complete: true }]);
    expect(completeDash("prof", baseCtx())).toEqual([]);
    expect(completeDash("profile ", inDay).map((c) => c.text)).toEqual(["profile 1 ", "profile 2 "]);
  });
});

function baseCtx(): DashCtx {
  return {
    years: [{ year: 2015, days: 25, stars: 2, data: true }, { year: 2025, days: 12, stars: 15, data: true }, { year: 2026, days: 12, stars: 0, data: false }],
    year: 2026, solutions: ["main", "fast"],
  };
}

const ctx: DashCtx = {
  years: [{ year: 2015, days: 25, stars: 2, data: true }, { year: 2025, days: 12, stars: 15, data: true }, { year: 2026, days: 12, stars: 0, data: false }],
  year: 2026, solutions: ["main", "fast"],
};

describe("parseDash", () => {
  it("reads every goto form", () => {
    expect(parseDash("goto y2015d1p2", ctx)).toEqual({ kind: "goto", year: 2015, day: 1, part: 2 });
    expect(parseDash("go to year 2015 day 1 part 2", ctx)).toEqual({ kind: "goto", year: 2015, day: 1, part: 2 });
    expect(parseDash("goto 2015 1 2", ctx)).toEqual({ kind: "goto", year: 2015, day: 1, part: 2 });
    expect(parseDash("goto 5", ctx)).toEqual({ kind: "goto", day: 5 });
    expect(parseDash("goto d5", ctx)).toEqual({ kind: "goto", day: 5 });
    expect(parseDash("part 2", ctx)).toEqual({ kind: "goto", part: 2 });
    expect(parseDash("year 2025", ctx)).toEqual({ kind: "goto", year: 2025 });
    expect(parseDash("go day 3", ctx)).toEqual({ kind: "goto", day: 3 });
  });
  it("says what is wrong", () => {
    expect(parseDash("goto 20", ctx)).toEqual({ error: "2026 has days 1 to 12" });
    expect(parseDash("goto y2014", ctx)).toEqual({ error: "no event in 2014" });
    expect(parseDash("goto", ctx)).toHaveProperty("error");
    expect(parseDash("solution nope", ctx)).toHaveProperty("error");
  });
  it("leaves CLI commands alone", () => {
    expect(parseDash("run 3 -p 1", ctx)).toBeNull();
    expect(parseDash("team sync", ctx)).toBeNull();
  });
  it("reads the view actions", () => {
    expect(parseDash("view team", ctx)).toEqual({ kind: "view", tab: "team" });
    expect(parseDash("solution fast", ctx)).toEqual({ kind: "solution", name: "fast" });
    expect(parseDash("overview", ctx)).toEqual({ kind: "overview" });
    expect(parseDash("stale", ctx)).toEqual({ kind: "stale" });
    expect(parseDash("stale older", ctx)).toEqual({ kind: "stale", older: true });
    expect(parseDash("bench stale", ctx)).toEqual({ kind: "stale", older: false });
    expect(parseDash("bench -stale -older", ctx)).toEqual({ kind: "stale", older: true });
    expect(parseDash("bench 3", ctx)).toBeNull();
    expect(parseDash("bench -stale -dry-run", ctx)).toBeNull();
    expect(parseDash("stale now", ctx)).toEqual({ error: "stale, stale all, or stale older" });
    expect(parseDash("stale all", ctx)).toEqual({ kind: "stale", all: true });
    expect(parseDash("stale all older", ctx)).toEqual({ kind: "stale", older: true, all: true });
    expect(parseDash("stale all all", ctx)).toEqual({ error: "stale, stale all, or stale older" });
    expect(parseDash("bench -stale -all", ctx)).toEqual({ kind: "stale", older: false, all: true });
  });
  it("reads public mode: on, off, or switch it", () => {
    expect(parseDash("public on", ctx)).toEqual({ kind: "public", on: true });
    expect(parseDash("public off", ctx)).toEqual({ kind: "public", on: false });
    expect(parseDash("public", ctx)).toEqual({ kind: "public" });
    expect(parseDash("public maybe", ctx)).toEqual({ error: "public on or public off" });
    expect(completeDash("public ", ctx).map((c) => c.text)).toEqual(["public on ", "public off "]);
  });
});

describe("completeDash", () => {
  const texts = (line: string) => completeDash(line, ctx).map((c) => c.text);
  it("offers the commands and the verbose goto", () => {
    expect(texts("go")).toContain("goto ");
    expect(texts("go")).toContain("go to ");
    expect(texts("go to ")).toEqual(["go to year ", "go to day ", "go to part "]);
    expect(texts("go to year ")).toEqual(["go to year 2026 ", "go to year 2025 ", "go to year 2015 "]);
    expect(texts("go to year 2015 ")).toEqual(["go to year 2015 day ", "go to year 2015 part "]);
    expect(texts("go to year 2015 day ")).toHaveLength(25);
    expect(texts("go to year 2025 day 1")).toEqual(["go to year 2025 day 1 ", "go to year 2025 day 10 ", "go to year 2025 day 11 ", "go to year 2025 day 12 "]);
    expect(texts("go to year 2015 day 1 part ")).toEqual(["go to year 2015 day 1 part 1 ", "go to year 2015 day 1 part 2 "]);
    expect(texts("view ")).toEqual(["view mine ", "view team ", "view settings "]);
  });
});

describe("scope", () => {
  it("reads the prefixes", () => {
    expect(scope("aoc run 3")).toEqual({ only: "aoc", prefix: "aoc ", rest: "run 3" });
    expect(scope("dashboard goto 5")).toEqual({ only: "dashboard", prefix: "dashboard ", rest: "goto 5" });
    expect(scope("goto 5")).toEqual({ only: null, prefix: "", rest: "goto 5" });
    expect(scope("aocx")).toEqual({ only: null, prefix: "", rest: "aocx" });
  });
});

describe("expandPrefix", () => {
  const cli = ["bench", "commit", "fetch", "new", "profile", "run", "runs", "samples", "status", "story", "submit", "version"];
  const c: DashCtx = { ...ctx, cli };
  it("writes a unique prefix of a dashboard command in full", () => {
    expect(expandPrefix("ov", c)).toBe("overview");
    expect(expandPrefix("vi mine", c)).toBe("view mine");
    expect(expandPrefix("pub on", c)).toBe("public on");
  });
  it("leaves exact names, the CLI's prefixes and unknown words as typed", () => {
    expect(expandPrefix("year 2015", c)).toBe("year 2015");
    expect(expandPrefix("go to day 3", c)).toBe("go to day 3");
    expect(expandPrefix("fet 2", c)).toBe("fet 2");
    expect(expandPrefix("su 2", c)).toBe("su 2"); // the CLI refuses submit's prefixes itself
    expect(expandPrefix("ru", c)).toBe("ru");
    expect(expandPrefix("zzz", c)).toBe("zzz");
  });
  it("is ambiguous when a dashboard command is among several matches", () => {
    expect(expandPrefix("st", c)).toEqual({ error: '"st" is ambiguous: stale, status, story' });
    expect(expandPrefix("s", c)).toHaveProperty("error");
  });
  it("profile in the day view: prof is profile, as the day view's command", () => {
    expect(expandPrefix("prof 2", { ...c, day: 5 })).toBe("profile 2");
    expect(expandPrefix("prof 2", c)).toBe("prof 2"); // another view: the CLI's
  });
  it("needs the CLI's names before expanding, unless narrowed to the dashboard", () => {
    expect(expandPrefix("ov", ctx)).toBe("ov");
    expect(expandPrefix("st", ctx, "dashboard")).toBe("stale");
    expect(expandPrefix("ov", c, "aoc")).toBe("ov");
  });
});
