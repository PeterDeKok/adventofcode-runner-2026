import { describe, expect, it } from "vitest";
import type { BenchStatus } from "./api";
import { benchLine, ordinal, queueLines, requestText } from "./benchstatus";
import { handleKey } from "./keys";

const now = Date.parse("2026-11-24T13:40:00Z");
const st = (over: Partial<BenchStatus>): BenchStatus => ({ job: "j", state: "running", ...over });

describe("the benchmark queue", () => {
  it("lists queued jobs in line, this day's marked", () => {
    expect(queueLines(undefined)).toEqual([]);
    expect(queueLines(st({ queue: [
      { job: "a", position: 1, what: "2026 day 4 part 1", day: true },
      { job: "b", position: 2, what: "2026 day 5", day: false, deferred: "benchmark gate failed" },
    ] }))).toEqual(["#1 2026 day 4 part 1 (this day)", "#2 2026 day 5 · waiting: benchmark gate failed"]);
  });
  it("says where a request went", () => {
    expect(requestText({ note: "queued (#2)" }, "day 4 part 1")).toBe("benchmark queued (#2): day 4 part 1");
    expect(requestText({ note: "already queued (#1)" }, "day 4 part 1")).toBe("benchmark already queued (#1): day 4 part 1");
    expect(requestText({}, "day 4")).toBe("benchmark queued: day 4");
  });
});

describe("benchLine", () => {
  it("is nothing without a benchmark", () => {
    expect(benchLine(undefined, undefined, now)).toBeNull();
  });
  it("falls back for an older daemon", () => {
    expect(benchLine(undefined, "queued", now)?.text).toBe("queued…");
    expect(benchLine(undefined, "running", now)?.text).toBe("measuring…");
  });
  it("gives the place in line", () => {
    expect(benchLine(st({ state: "queued", position: 1 }), "queued", now)?.text).toBe("queued · 1st in line");
    expect(benchLine(st({ state: "queued", position: 2 }), "queued", now)?.text).toBe("queued · 2nd in line");
  });
  it("says why a job waits and when it is retried", () => {
    const retry = "2026-11-24T13:45:00Z";
    const d = new Date(retry);
    const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
    expect(benchLine(st({ state: "queued", position: 1, deferred: "machine on battery", retry }), "queued", now)?.text)
      .toBe(`deferred: machine on battery · retried ${hm}`);
    // A retry time already past is left out (the worker is on it).
    expect(benchLine(st({ state: "queued", deferred: "interrupted (daemon restart)", retry: "2026-11-24T13:00:00Z" }), "queued", now)?.text)
      .toBe("deferred: interrupted (daemon restart)");
  });
  it("follows the phases and runs", () => {
    const line = (over: Partial<BenchStatus>) => benchLine(st(over), "running", now)?.text;
    expect(line({ phase: "starting" })).toBe("starting");
    expect(line({})).toBe("starting");
    expect(line({ phase: "building", done: 0, total: 1 })).toBe("building");
    expect(line({ phase: "building", done: 1, total: 2 })).toBe("building 2/2");
    expect(line({ phase: "qualifying", done: 0, total: 1 })).toBe("qualifying run");
    expect(line({ phase: "warming up", done: 1, total: 2 })).toBe("warming up 1/2");
    expect(line({ phase: "measuring", done: 0, total: 10 })).toBe("measuring 0/10");
    expect(line({ phase: "measuring", done: 3, total: 10, so_far_ns: 1_320_000 })).toBe("measuring 3/10 · 1.3 ms so far");
  });
  it("shows a failure with a retry", () => {
    expect(benchLine(st({ state: "failed", error: "contract: no aoc.toml" }), undefined, now))
      .toEqual({ text: "failed: contract: no aoc.toml", tone: "bad", retry: true });
  });
  it("says when nothing was measured because this code was", () => {
    const reused = "2026-11-24T12:45:00Z";
    const d = new Date(reused);
    const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
    expect(benchLine(st({ state: "cached", part: 1, reused }), undefined, now, 1))
      .toEqual({ text: `already benchmarked: same code as the ${hm} result`, tone: "warn", retry: false, again: true });
    // Viewing the other part: named.
    expect(benchLine(st({ state: "cached", part: 1, reused }), undefined, now, 2)?.text).toBe(`already benchmarked: same code as the ${hm} result (part 1)`);
    // Another day: with the date.
    const older = benchLine(st({ state: "cached", reused: "2026-11-20T12:45:00Z" }), undefined, now)?.text ?? "";
    expect(older).toMatch(/^already benchmarked: same code as the .*20.* result$/);
    expect(benchLine(st({ state: "cached" }), undefined, now)?.text).toBe("already benchmarked: same code as an earlier result");
  });
});

describe("bench keys", () => {
  it("b benchmarks, B forces a fresh measurement", () => {
    expect(handleKey({ pending: null }, "b", 25).action).toEqual({ kind: "bench" });
    expect(handleKey({ pending: null }, "B", 25).action).toEqual({ kind: "bench", force: true });
  });
});

describe("ordinal", () => {
  it("handles the teens", () => {
    expect([1, 2, 3, 4, 11, 12, 13, 21, 22, 101, 111].map(ordinal)).toEqual(["1st", "2nd", "3rd", "4th", "11th", "12th", "13th", "21st", "22nd", "101st", "111th"]);
  });
});
