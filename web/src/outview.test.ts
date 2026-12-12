import { describe, expect, it } from "vitest";
import { expectFast, PERF_TIMEOUT_MS } from "./expectfast";
import { endStyle, parseAnsi } from "./ansi";
import {
  atEnd, frameThrottle, keepPages, lineMax, LiveLog, matcher, maxScrollPx, PagedSource, pageLines, scrollTopFor, styleAfter, trimLine, windowAt,
  type PageFetch, type PageIndex,
} from "./outview";

// A scheduler the test runs by hand: one "frame" per run().
function frames() {
  const q: (() => void)[] = [];
  return { schedule: (cb: () => void) => { q.push(cb); }, run: () => { const cbs = q.splice(0); cbs.forEach((cb) => cb()); return cbs.length; } };
}

describe("frameThrottle", () => {
  it("calls once per frame however often it is poked", () => {
    const f = frames();
    let calls = 0;
    const poke = frameThrottle(() => { calls++; }, f.schedule);
    for (let i = 0; i < 1000; i++) poke();
    expect(calls).toBe(0);
    expect(f.run()).toBe(1);
    expect(calls).toBe(1);
    poke(); poke();
    f.run();
    expect(calls).toBe(2);
    expect(f.run()).toBe(0); // nothing poked, nothing scheduled
  });
});

describe("LiveLog", () => {
  it("splits output into lines, streams interleaved as their lines end, unfinished lines last", () => {
    const f = frames();
    const log = new LiveLog(1 << 20, { schedule: f.schedule });
    let heard = 0;
    log.subscribe(() => { heard++; });
    log.append("one\ntw", "");
    log.append("", "err a\r\nerr");
    log.append("o\n", "");
    expect(log.count).toBe(4);
    expect([0, 1, 2, 3].map((i) => log.line(i)?.text)).toEqual(["one", "err a", "two", "err"]);
    expect([0, 1, 2, 3].map((i) => !!log.line(i)?.err)).toEqual([false, true, false, true]);
    expect(log.line(4)).toBeUndefined();
    f.run();
    expect(heard).toBe(1); // three appends, one frame
    expect(log.tail(true)).toBe("err a\r\nerr");
  });

  it("carries a colour over line ends, per stream", () => {
    const log = new LiveLog(1 << 20, { schedule: () => undefined });
    log.append("\x1b[31mred\nstill red\x1b[0m\nplain\n", "grey\n");
    expect(log.line(0)?.style).toEqual({});
    expect(log.line(1)?.style.fg).toBeTruthy();
    expect(log.line(2)?.style.fg).toBeUndefined();
    expect(log.line(3)?.style).toEqual({}); // stderr's own style
    expect(styleAfter("no escapes", { bold: true })).toEqual({ bold: true });
    const t = "a\x1b[1;38;5;196mb\x1b[22;4mc\x1b]0;title\x07";
    expect(endStyle(t, { italic: true })).toEqual(parseAnsi(t, { italic: true }).style);
  });

  it("cuts a line that never ends into pieces", () => {
    const log = new LiveLog(64 << 20, { schedule: () => undefined });
    const bar = "\r[=====     ] 50%".repeat(4096); // 68 KiB a write, no newline
    for (let i = 0; i < 40; i++) log.append(bar);
    expect(log.count).toBe(3); // two 1 MiB pieces and the rest
    expect(log.line(0)!.text.length).toBeGreaterThan(lineMax);
    expect(log.line(0)!.text.length).toBeLessThan(lineMax + bar.length + 1);
  });

  it("drops the oldest lines past its cap and says how many", () => {
    const log = new LiveLog(1000, { schedule: () => undefined });
    for (let i = 0; i < 500; i++) log.append(`line ${String(i).padStart(4, "0")}\n`); // 10 chars a line
    expect(log.count).toBeLessThanOrEqual(100);
    expect(log.count + log.dropped).toBe(500);
    expect(log.line(log.count - 1)?.text).toBe("line 0499");
    expect(log.line(0)?.text).toBe(`line ${String(log.dropped).padStart(4, "0")}`);
  });

  it("searches whole lines, colours out, case-insensitive unless the query has capitals", async () => {
    const log = new LiveLog(1 << 20, { schedule: () => undefined });
    log.append("alpha\n\x1b[1mBe\x1b[0mta\nbeta\ngamma");
    expect(await log.search("beta", -1, false)).toBe(1);
    expect(await log.search("beta", 1, false)).toBe(2);
    expect(await log.search("Beta", 1, false)).toBeNull();
    expect(await log.search("beta", 3, true)).toBe(2);
    expect(await log.search("alpha", 0, true)).toBeNull();
    expect(await log.search("gam", 0, false)).toBe(3); // the unfinished line too
    expect(matcher("1mbe")("\x1b[1mBe")).toBe(false);
  });

  it("classifies ended lines for public mode, per stream; unfinished lines are not classified", () => {
    const log = new LiveLog(1 << 20, {
      schedule: () => undefined,
      classify: () => { let inside = false; return (l: string) => { if (l.startsWith("──")) { inside = true; return 1; } return inside ? 2 : 0; }; },
    });
    log.append("plain\n", "── sample\nsecret\nhalf");
    expect([0, 1, 2, 3].map((i) => log.line(i)?.kind)).toEqual([0, 1, 2, undefined]);
  });

  it("takes 64 MiB of output in 32 KiB writes quickly, and stays under its cap", () => {
    const line = "\x1b[2m000000\x1b[0m step 1234 of the search, frontier 977\n"; // 52 chars
    const chunk = line.repeat(Math.ceil((32 << 10) / line.length));
    const log = new LiveLog(16 << 20, { schedule: () => undefined });
    const t0 = performance.now();
    let sent = 0;
    for (; sent < 64 << 20; sent += chunk.length) log.append("", chunk);
    const took = performance.now() - t0;
    expect(log.count + log.dropped).toBe(Math.round(sent / line.length));
    expect(log.count * line.length).toBeLessThanOrEqual(16 << 20);
    expectFast(took, 8000, "64 MiB into LiveLog");
  }, PERF_TIMEOUT_MS);
});

// A recording "of hundreds of MiB" modelled cheaply: its pages are made up
// on demand from their number (nothing stored), as the daemon would send them.
function synthetic(pages: number, perPage: number) {
  const fetched: number[] = [];
  const index: PageIndex = { v: "1", pages: new Array(pages).fill(perPage), lines: pages * perPage, bytes: pages * perPage * 52, recorded: pages * perPage * 52, writes: 2 };
  const text = (k: number) => {
    const out: string[] = [];
    for (let i = 0; i < perPage; i++) out.push(`line ${k * perPage + i}${(k * perPage + i) % 1_000_003 === 7 ? " needle" : ""}`);
    return out.join("\n") + "\n";
  };
  const fetch: PageFetch = {
    page: (k) => { fetched.push(k); return Promise.resolve(text(k)); },
    search: async (q, from, prev) => { // what the daemon does, by line number
      const hits = [7, 1_000_010, 2_000_013, 3_000_016, 4_000_019].filter((n) => n < pages * perPage);
      if (q !== "needle") return -1;
      const h = prev ? hits.filter((n) => n < from).pop() : hits.find((n) => n > from);
      return h ?? -1;
    },
  };
  return { index, fetch, fetched };
}

const settle = () => new Promise((r) => setTimeout(r, 0));

describe("PagedSource", () => {
  it("finds a line's page, loads the pages a screen needs (and one either side), keeps a few", async () => {
    const f = frames();
    const s = synthetic(10, 100);
    const src = new PagedSource(s.index, s.fetch, { schedule: f.schedule });
    expect(src.count).toBe(1000);
    expect([0, 99, 100, 555, 999].map((i) => src.pageOf(i))).toEqual([0, 0, 1, 5, 9]);
    expect(src.line(550)).toBeUndefined();
    src.want(550, 570);
    src.want(550, 570); // asked twice, fetched once
    await settle();
    expect(s.fetched.sort()).toEqual([4, 5, 6]);
    expect(src.line(550)?.text).toBe("line 550");
    expect(src.line(450)?.text).toBe("line 450");
    let heard = 0;
    src.subscribe(() => { heard++; });
    src.want(0, 10);
    await settle();
    f.run();
    expect(heard).toBe(1);
  });

  it("carries colours from the page before, marks trim lines", async () => {
    const pages = ["\x1b[32mgreen\n", "still green\n… 1234 bytes trimmed (1.2 KiB) …\n"];
    const src = new PagedSource({ v: "1", pages: [1, 2], lines: 3, bytes: 0, recorded: 0, writes: 2 }, {
      page: (k) => Promise.resolve(pages[k]), search: async () => -1,
    }, { schedule: () => undefined });
    src.want(0, 3);
    await settle();
    expect(src.line(1)?.style.fg).toBeTruthy();
    expect(src.line(2)?.note).toBe(true);
    expect(trimLine.test("… 12 bytes trimmed (12 B) …")).toBe(true);
    expect(pageLines("a\nb\n")).toEqual(["a", "b"]);
    expect(pageLines("a\nb")).toEqual(["a", "b"]);
    expect(pageLines("")).toEqual([]);
  });

  it("stays quick on a 256 MiB recording: 5 M lines, 1024 pages, scrolled all over and searched", async () => {
    const lineH = 18, viewH = 420;
    const t0 = performance.now();
    const s = synthetic(1024, 5000); // 5.1 M lines, 256 MiB at 52 bytes a line
    const src = new PagedSource(s.index, s.fetch, { schedule: () => undefined });
    expect(src.count).toBe(5_120_000);
    let seed = 1;
    const rnd = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
    for (let j = 0; j < 300; j++) {
      const w = windowAt(rnd() * maxScrollPx, viewH, src.count, lineH);
      src.want(w.first, w.first + w.n);
      await settle();
      for (let i = w.first; i < w.first + w.n; i++) expect(src.line(i)?.text).toBe(`line ${i}`);
      expect(src.loaded).toBeLessThanOrEqual(keepPages);
    }
    // The end, exactly.
    const end = windowAt(maxScrollPx, viewH, src.count, lineH);
    expect(end.first + end.n).toBe(src.count);
    // Search is the daemon's: a jump by line number.
    expect(await src.search("needle", -1, false)).toBe(7);
    expect(await src.search("needle", 7, false)).toBe(1_000_010);
    expect(await src.search("needle", 1_000_010, true)).toBe(7);
    expect(await src.search("needle", 4_000_019, false)).toBeNull();
    // 1000 page lookups a frame would be plenty; here a million.
    const t1 = performance.now();
    let sum = 0;
    for (let i = 0; i < 1_000_000; i++) sum += src.pageOf((i * 7919) % src.count);
    expect(sum).toBeGreaterThan(0);
    expectFast(performance.now() - t1, 2000, "a million pageOf lookups");
    expectFast(performance.now() - t0, 10000, "the whole 256 MiB recording walk");
  }, PERF_TIMEOUT_MS);
});

describe("window maths", () => {
  it("is exact while the lines fit a scroll area", () => {
    expect(windowAt(0, 100, 1000, 20)).toEqual({ first: 0, n: 6, offset: -0, total: 20000 });
    expect(windowAt(30, 100, 1000, 20)).toEqual({ first: 1, n: 6, offset: -10, total: 20000 });
    expect(windowAt(99999, 100, 1000, 20)).toMatchObject({ first: 995, n: 5 }); // clamped to the end
    expect(windowAt(0, 100, 3, 20)).toMatchObject({ first: 0, n: 3, total: 60 });
    expect(windowAt(0, 100, 0, 20)).toMatchObject({ first: 0, n: 0, total: 0 });
    expect(scrollTopFor(500, 100, 1000, 20)).toBe(10000);
    expect(scrollTopFor(999, 100, 1000, 20)).toBe(19900);
  });

  it("scales past maxScrollPx, from the first line to the last, and back", () => {
    const count = 10_000_000, lineH = 18, viewH = 400;
    const top = windowAt(0, viewH, count, lineH);
    expect(top.first).toBe(0);
    expect(top.total).toBe(maxScrollPx);
    const end = windowAt(maxScrollPx - viewH, viewH, count, lineH);
    expect(end.first + end.n).toBeGreaterThanOrEqual(count - 1);
    for (const line of [0, 1234, 5_000_000, count - 30]) {
      const w = windowAt(scrollTopFor(line, viewH, count, lineH), viewH, count, lineH);
      expect(Math.abs(w.first - line)).toBeLessThanOrEqual(1);
    }
    expect(atEnd(maxScrollPx - viewH, viewH, maxScrollPx)).toBe(true);
    expect(atEnd(0, viewH, maxScrollPx)).toBe(false);
  });
});
