import { describe, expect, it } from "vitest";
import type { DayView } from "./api";
import { handleKey } from "./keys";
import { checklist, codeRow, earlyBanner, fetchedRow, showChecklist, SKIP_KEY, skipTarget } from "./unlockplan";

const tz = "Europe/Amsterdam";
const unlock = "2026-12-02T05:00:00Z"; // 06:00 in Amsterdam

function day(over: Partial<DayView>): DayView {
  return {
    year: 2026, day: 2, unlock, locked: true, title: "", articles: [], input: false, samples: [], inputs: [], runs: [],
    submissions: [], parts: [], solutions: ["main"], benchmarks: [], repo: "/home/me/adventofcode-2026", code: false,
    fetched: {}, code_dir: "d02", ...over,
  };
}

const lines = (v: DayView, now: string, notify = "granted") =>
  checklist(v, Date.parse(now), true, notify, tz).map((l) => `[${l.mark}] ${l.what} | ${l.when} | ${l.how}${l.skip ? " [skip]" : ""}${l.skipKey ? " X" : ""}`);

describe("at-unlock checklist", () => {
  it("plans everything before unlock", () => {
    const v = day({
      early_code: { state: "waiting", at: "2026-12-02T04:55:00Z", dir: "d02" },
      auto_fetch: { state: "waiting", at: "2026-12-02T05:00:01.400Z" },
    });
    expect(lines(v, "2026-12-01T20:00:00Z")).toEqual([
      "[wait] create d02/ | 05:55:00 | as aoc new: missing files only [skip]",
      "[wait] fetch story | 06:00:01 | unlock + 1.4 s (your clock's lead + 1 s)",
      "[wait] fetch input |  | right after the story (spaced 5 s)",
      "[wait] suggest samples |  | from the story",
      "[wait] notify |  | desktop notification when ready",
    ]);
  });

  it("counts the grace period down, then shows what was created", () => {
    const pending = day({ early_code: { state: "pending", at: "2026-12-02T04:55:00Z", dir: "d02" } });
    expect(lines(pending, "2026-12-02T04:54:42Z")[0]).toBe("[wait] create d02/ | 05:55:00 | creating in 18 s [skip] X");
    const created = day({
      early_code: {
        state: "created", at: "2026-12-02T04:55:00Z", dir: "d02", repo: "/home/me/adventofcode-2026",
        files: ["d02/main.go", "d02/main_test.go"],
      },
    });
    const l = checklist(created, Date.parse("2026-12-02T04:56:00Z"), true, "granted", tz)[0];
    expect([l.mark, l.when, l.how, l.title, l.skip]).toEqual(["done", "05:55:00", "d02/main.go, d02/main_test.go in adventofcode-2026", "/home/me/adventofcode-2026", undefined]);
    const hand = day({ early_code: { state: "created", at: "2026-12-02T04:10:00Z", dir: "d02", by: "new", files: ["d02/main.go"] } });
    expect(lines(hand, "2026-12-02T04:56:00Z")[0]).toBe("[done] create d02/ | 05:10:00 | d02/main.go · by hand");
  });

  it("says skipped, off, already there and failed", () => {
    const at = "2026-12-02T04:54:40Z";
    expect(lines(day({ early_code: { state: "skipped", at, dir: "d02" } }), at)[0]).toBe("[skipped] create d02/ | 05:54:40 | n or aoc new starts it");
    expect(lines(day({ code: true, early_code: { state: "skipped", at, dir: "d02" } }), at)[0]).toBe("[skipped] create d02/ | 05:54:40 | started by hand since");
    expect(lines(day({ early_code: { state: "off", dir: "d02" } }), at)[0]).toBe("[off] create d02/ |  | by hand (n), or aoc setup -early-code yes");
    expect(lines(day({ early_code: { state: "exists", at, dir: "d02" } }), at)[0]).toBe("[done] create d02/ | 05:54:40 | already there; nothing changed");
    expect(lines(day({ early_code: { state: "failed", at, dir: "d02", error: "permission denied" } }), at)[0]).toBe("[failed] create d02/ | 05:54:40 | permission denied");
    // Not a managed repo: no create line at all.
    expect(lines(day({}), at)[0]).toMatch(/^\[wait\] fetch story/);
  });

  it("turns lines done as the fetches come in, with their times", () => {
    const v = day({
      locked: false, input: true, articles: ["<p>story</p>"],
      samples: [{ id: "a", short: "a", index: 1, part: 1, expected: "1", provenance: "suggested", input: "" }],
      fetched: { story: "2026-12-02T05:00:01.400Z", input: "2026-12-02T05:00:06.500Z" },
    });
    expect(lines(v, "2026-12-02T05:00:07Z")).toEqual([
      "[done] fetch story | 06:00:01 | unlock + 1.4 s",
      "[done] fetch input | 06:00:06 | story + 5.1 s",
      "[done] suggest samples |  | 1 to confirm",
      "[done] notify |  | desktop notification",
    ]);
  });

  it("says why a fetch failed", () => {
    const v = day({ locked: false, fetched: { story_error: "HTTP 404" }, auto_fetch: { state: "story", at: "2026-12-02T05:00:01Z" } });
    expect(lines(v, "2026-12-02T05:00:03Z", "denied")[0]).toBe("[failed] fetch story |  | HTTP 404; retried with backoff");
    expect(lines(v, "2026-12-02T05:00:03Z", "denied")[3]).toBe("[off] notify |  | notifications are not allowed here");
  });

  it("stays up after unlock until the story is in, on the day itself", () => {
    const fetching = day({ locked: false, auto_fetch: { state: "story", at: "2026-12-02T05:00:01Z" } });
    expect(showChecklist(fetching, Date.parse("2026-12-02T05:00:02Z"))).toBe(true);
    expect(showChecklist(fetching, Date.parse("2026-12-03T05:00:00Z"))).toBe(false);
    expect(showChecklist({ ...fetching, articles: ["x"] }, Date.parse("2026-12-02T05:00:02Z"))).toBe(false);
    expect(showChecklist(day({}), 0)).toBe(true);
  });
});

describe("day card rows", () => {
  it("code: the directory and when the daemon created it", () => {
    const created = day({ locked: false, code: true, early_code: { state: "created", at: "2026-12-02T04:55:00Z", dir: "d02" } });
    expect(codeRow(created, tz)).toEqual({ text: "d02/ · created 05:55", title: "/home/me/adventofcode-2026/d02" });
    const byHand = day({ locked: false, code: true, early_code: { state: "created", at: "2026-12-02T05:03:00Z", dir: "d02", by: "new" } });
    expect(codeRow(byHand, tz)?.text).toBe("d02/ · created 06:03 by hand");
    expect(codeRow(day({ locked: false, code: true, early_code: { state: "created", at: "2026-12-02T04:55:00Z", dir: "d02", by: "daemon" } }), tz)?.text)
      .toBe("d02/ · created 05:55");
    expect(codeRow(day({ locked: false, code: true }), tz)?.text).toBe("d02/");
    expect(codeRow(day({ locked: false }), tz)?.text).toBe("—");
    expect(codeRow(day({ code_dir: undefined, code: true }), tz)).toBeNull();
  });

  it("fetched: times on the unlock's date, a date otherwise", () => {
    const v = day({ locked: false, input: true, articles: ["x"], fetched: { story: "2026-12-02T05:00:01Z", input: "2026-12-03T13:02:00Z" } });
    expect(fetchedRow(v, tz)).toEqual({ story: "06:00:01", input: "Dec 3 14:02" });
    expect(fetchedRow(day({ locked: false, input: true, articles: ["x"] }), tz)).toEqual({ story: "cached", input: "cached" });
    expect(fetchedRow(day({ locked: false }), tz)).toEqual({ story: "—", input: "—" });
  });
});

describe("banner", () => {
  it("counts down to the creation", () => {
    const p = { year: 2026, day: 2, at: "2026-12-02T04:55:00Z", dir: "d02" };
    expect(earlyBanner(p, 2026, Date.parse("2026-12-02T04:54:30Z"))).toBe("creating d02/ in 30 s");
    expect(earlyBanner(p, 2015, Date.parse("2026-12-02T04:55:01Z"))).toBe("creating d02/ (2026) now");
    expect(earlyBanner(undefined, 2026, 0)).toBe("");
  });
});

describe("the skip key", () => {
  const p = { year: 2026, day: 2, at: "2026-12-02T04:55:00Z", dir: "d02" };
  it("X skips the announced creation, and nothing else", () => {
    expect(SKIP_KEY).toBe("X");
    expect(handleKey({ pending: null }, SKIP_KEY, 12).action).toEqual({ kind: "skipcode" });
    expect(handleKey({ pending: null }, "x", 12).action).toBeUndefined(); // x cancels a running command (App)
    expect(skipTarget(p, "mine")).toEqual({ year: 2026, day: 2 });
    expect(skipTarget({ ...p, year: 2025 }, "team")).toEqual({ year: 2025, day: 2 }); // the banner shows there too
    expect(skipTarget(undefined, "mine")).toBeNull(); // nothing announced: the key does nothing
    expect(skipTarget(p, "settings")).toBeNull(); // no banner there
  });
  it("only an announced line shows the key; a waiting one is a click", () => {
    const at = "2026-12-02T04:55:00Z";
    expect(lines(day({ early_code: { state: "pending", at, dir: "d02" } }), "2026-12-02T04:54:42Z")[0]).toMatch(/\[skip\] X$/);
    expect(lines(day({ early_code: { state: "waiting", at, dir: "d02" } }), "2026-12-02T04:00:00Z")[0]).toMatch(/\[skip\]$/);
  });
});
