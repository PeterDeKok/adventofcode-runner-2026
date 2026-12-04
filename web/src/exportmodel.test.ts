import { describe, expect, it } from "vitest";
import {
  captionText, DEFAULT_SETTINGS, drawingGrids, exportBlocked, exportFilename, FIT_MIN_W, gridBounds, hdScale, inkBounds, layout, loadSettings,
  ownMs, parseSettings, pickMime, progressText, rectSize, replaySchedule, sampledSteps, saveSettings, SETTINGS_KEY, slug, speedText, stepAt, unionRect,
  videoMs, videoPace, wholeScale, CURVE, HOLD_MS, SHORT_MS,
} from "./exportmodel";
import { FrameModel } from "./framemodel";
import { Faker } from "./publicmode";
import { step, type Pace } from "./replay";
import { frameGrid, screenGrid } from "./textgrid";
import { Term } from "./term";
import { parseData, type Frames } from "./viz";

const grid = (rows: string[]) => {
  const t = new Term(20, rows.length + 1);
  t.write(rows.join("\r\n"));
  return screenGrid(t.view());
};

describe("what is drawn", () => {
  it("finds the inked cells' bounds, ends exclusive; nothing inked is null", () => {
    const rows = ["....", "..#.", ".#..", "...."];
    expect(inkBounds(4, (r) => rows[r].length, (r, c) => rows[r][c] === "#")).toEqual({ c0: 1, r0: 1, c1: 3, r1: 3 });
    expect(inkBounds(4, (r) => rows[r].length, () => false)).toBeNull();
    expect(inkBounds(0, () => 0, () => true)).toBeNull();
    // Rows of different lengths, a single cell.
    const ragged = ["", "   x", "y"];
    expect(inkBounds(3, (r) => ragged[r].length, (r, c) => ragged[r][c] !== " ")).toEqual({ c0: 0, r0: 1, c1: 4, r1: 3 });
  });

  it("unions crops, and sizes one (an empty one: a cell)", () => {
    expect(unionRect(null, null)).toBeNull();
    expect(unionRect({ c0: 1, r0: 2, c1: 3, r1: 4 }, null)).toEqual({ c0: 1, r0: 2, c1: 3, r1: 4 });
    expect(unionRect({ c0: 1, r0: 2, c1: 3, r1: 4 }, { c0: 0, r0: 3, c1: 2, r1: 9 })).toEqual({ c0: 0, r0: 2, c1: 3, r1: 9 });
    expect(rectSize({ c0: 2, r0: 1, c1: 7, r1: 3 })).toEqual({ w: 5, h: 2 });
    expect(rectSize(null)).toEqual({ w: 1, h: 1 });
  });

  it("counts a text grid's characters and background colours as ink, spaces not", () => {
    expect(gridBounds(grid(["", "   ab  ", "  c"]))).toEqual({ c0: 2, r0: 1, c1: 5, r1: 3 });
    expect(gridBounds(grid(["  ", " "]))).toBeNull();
    // A coloured background on spaces is drawn.
    expect(gridBounds(grid(["", "\x1b[41m  \x1b[0m"]))).toEqual({ c0: 0, r0: 1, c1: 2, r1: 2 });
    const d = parseData('{"frame":["....","..#.","...."],"palette":{".":"dim"}}\n') as Frames;
    expect(gridBounds(frameGrid(new FrameModel(d).frame(0)))).toEqual({ c0: 0, r0: 0, c1: 4, r1: 3 }); // dots are characters too
  });
});

describe("how big", () => {
  it("scales by the smallest whole number that reaches the minimum width, within the cap", () => {
    expect(wholeScale({ w: 100, h: 50 }, 1200, 4000)).toBe(12);
    expect(wholeScale({ w: 7, h: 7 }, 1200, 4000)).toBe(172); // ceil(1200 / 7)
    expect(wholeScale({ w: 1300, h: 10 }, 1200, 4000)).toBe(1); // already wide enough: never shrunk
    expect(wholeScale({ w: 100, h: 900 }, 1200, 4000)).toBe(4); // tall: the cap wins, still whole
    expect(wholeScale({ w: 8000, h: 100 }, 1200, 4000)).toBe(0.5); // too big at 1:1: shrunk to fit
    expect(wholeScale({ w: 0, h: 10 }, 1200, 4000)).toBe(1);
  });

  it("fits 1920×1080 by a whole number when it can, else fractionally", () => {
    expect(hdScale({ w: 100, h: 50 }, { w: 1824, h: 984 })).toBe(18);
    expect(hdScale({ w: 3648, h: 100 }, { w: 1824, h: 984 })).toBe(0.5);
    expect(hdScale({ w: 1000, h: 400 }, { w: 1824, h: 984 })).toBe(1);
  });

  it("lays out fit to content: the content at least the minimum wide, margins, the caption below", () => {
    const l = layout({ w: 100, h: 40 }, "fit", { caption: true });
    expect(l.scale).toBe(12);
    expect([l.cw, l.ch]).toEqual([1200, 480]);
    expect(l.cw).toBeGreaterThanOrEqual(FIT_MIN_W);
    expect(l.x).toBe(48);
    expect(l.w).toBe(1200 + 2 * 48);
    expect(l.caption).not.toBeNull();
    expect(l.caption!.y).toBeGreaterThan(l.y + l.ch);
    expect(l.caption!.y).toBeLessThan(l.h);
    const bare = layout({ w: 100, h: 40 }, "fit", { caption: false });
    expect(bare.caption).toBeNull();
    expect(bare.h).toBe(480 + 2 * 48);
  });

  it("keeps a fit within the cap, and even when asked", () => {
    const big = layout({ w: 7000, h: 300 }, "fit", { caption: true });
    expect(big.w).toBeLessThanOrEqual(4096);
    expect(big.h).toBeLessThanOrEqual(4096);
    const tall = layout({ w: 3, h: 2000 }, "fit", { caption: true, cap: 1920 });
    expect(tall.h).toBeLessThanOrEqual(1920);
    expect(Number.isInteger(tall.scale) || tall.scale < 1).toBe(true);
    const odd = layout({ w: 101, h: 33 }, "fit", { caption: false, evenSize: true });
    expect(odd.w % 2).toBe(0);
    expect(odd.h % 2).toBe(0);
  });

  it("lays out 1920×1080: content centred in what the margins and caption leave", () => {
    const l = layout({ w: 100, h: 50 }, "hd", { caption: true });
    expect([l.w, l.h]).toEqual([1920, 1080]);
    expect(l.scale).toBe(18);
    expect(l.x).toBe((1920 - 1800) / 2);
    expect(l.y + l.ch).toBeLessThan(l.caption!.y);
    const wide = layout({ w: 4000, h: 10 }, "hd", { caption: false });
    expect(wide.scale).toBeCloseTo(1824 / 4000);
    expect(wide.cw).toBe(1824);
    expect(wide.y).toBe(Math.round(48 + (984 - wide.ch) / 2));
  });
});

describe("words", () => {
  it("captions with what the view knows", () => {
    expect(captionText({ year: 2026, day: 1, part: 1 }, "frame 12/40")).toBe("2026 · day 1 · p1 · replay · frame 12/40");
    expect(captionText({ year: 2026, day: 3, part: 2, name: "grid.jsonl" }, "frame 3")).toBe("2026 · day 3 · p2 · grid.jsonl · frame 3");
    expect(captionText({}, "")).toBe("replay");
  });

  it("names files: the run, then the drawing, then the frame", () => {
    expect(exportFilename({ year: 2026, day: 1, part: 1 }, "png", "frame-12")).toBe("aoc-2026-d01-p1-frame-12.png");
    expect(exportFilename({ year: 2026, day: 1, part: 1 }, "webm")).toBe("aoc-2026-d01-p1-replay.webm");
    expect(exportFilename({ year: 2026, day: 14, part: 2, name: "Big Grid.jsonl" }, "png", "frame-3")).toBe("aoc-2026-d14-p2-big-grid-frame-3.png");
    expect(exportFilename({ year: 2026, day: 14, part: 2, name: "big_grid.jsonl" }, "mp4")).toBe("aoc-2026-d14-p2-big-grid.mp4");
    expect(exportFilename({}, "png", "write-7")).toBe("aoc-write-7.png");
    expect(slug("../../etc/passwd.jsonl")).toBe("etc-passwd");
  });
});

describe("video pacing", () => {
  // The curve's segment edges in video time, for a pace with a middle.
  const edges = (ms: number) => {
    const { startMs: A, upMs: U, downMs: D, endMs: E } = CURVE;
    return [A, A + U, ms - E - D, ms - E, ms];
  };
  const tenFps = (n: number) => n * 100; // n frames at 10 fps, in ms

  it("plays a recording that fits at its own pace throughout, and own pace always", () => {
    for (const p of [videoPace(4_000, "short"), videoPace(10_000, "short"), videoPace(0, "short"), videoPace(60_000, "own")]) {
      expect(p.top).toBe(1);
      for (let v = 0; v <= p.ms; v += 250) { expect(p.speed(v)).toBe(1); expect(p.own(v)).toBe(v); }
    }
    expect(videoPace(4_000, "short").ms).toBe(4_000);
    expect(videoPace(60_000, "own").ms).toBe(60_000);
  });

  it("speeds a long recording up to about 10 s: own pace, ramp up, top speed, ramp down, own pace", () => {
    for (const total of [10_001, 12_000, 60_000, tenFps(1e4), tenFps(1e5), tenFps(1e6)]) {
      const p = videoPace(total, "short");
      expect(p.ms).toBeCloseTo(SHORT_MS, 6);
      expect(p.top).toBeGreaterThan(1);
      expect(p.own(0)).toBe(0);
      expect(p.own(p.ms)).toBe(total);
      // The flats at own pace, the middle at the top.
      const [v1, v2, v3, v4] = edges(p.ms);
      expect(p.speed(0)).toBe(1);
      expect(p.speed(v1 - 1)).toBe(1);
      expect(p.speed((v2 + v3) / 2)).toBeCloseTo(p.top, 9);
      expect(p.speed(v4 + 1)).toBe(1);
      expect(p.own(v1)).toBeCloseTo(v1, 9);
      // Exponential ramps: halfway up (and down) is the geometric mean of 1 and the top.
      expect(p.speed((v1 + v2) / 2) / Math.sqrt(p.top)).toBeCloseTo(1, 9);
      expect(p.speed((v3 + v4) / 2) / Math.sqrt(p.top)).toBeCloseTo(1, 9);
      // The last second at own pace ends the recording.
      expect(p.own(p.ms) - p.own(v4)).toBeCloseTo(CURVE.endMs, 3);
    }
    // Barely too long: barely sped up, the curve meets its own pace.
    expect(videoPace(10_001, "short").top).toBeCloseTo(1, 3);
  });

  it("is continuous at the segment edges, in own time and in speed, and ascending", () => {
    for (const total of [12_000, tenFps(1e4), tenFps(1e6)]) {
      const p = videoPace(total, "short");
      const eps = 1e-6;
      for (const e of edges(p.ms).slice(0, 4)) {
        expect(Math.abs(p.own(e + eps) - p.own(e - eps))).toBeLessThan(p.top * 1e-5);
        expect(p.speed(e + eps) / p.speed(e - eps)).toBeCloseTo(1, 4);
      }
      let prev = -1;
      for (let v = 0; v <= p.ms + 100; v += 7) {
        const t = p.own(v);
        expect(t).toBeGreaterThanOrEqual(prev);
        prev = t;
      }
    }
  });

  it("stays sane when the curve's fixed parts are longer than the target", () => {
    // 5 s of fixed parts into 2 s: they shrink in proportion, no middle.
    const p = videoPace(100_000, "short", 2_000);
    expect(p.ms).toBeCloseTo(2_000, 6);
    expect(Number.isFinite(p.top)).toBe(true);
    expect(p.top).toBeGreaterThan(1);
    expect(p.own(p.ms)).toBe(100_000);
    let prev = -1;
    for (let v = 0; v <= p.ms; v += 5) { const t = p.own(v); expect(t).toBeGreaterThanOrEqual(prev); prev = t; }
    expect(p.speed(0)).toBe(1);
    expect(p.speed(p.ms - 1)).toBe(1);
    // A target that is exactly the fixed parts: no middle, still ends on time.
    const q = videoPace(100_000, "short", 5_000);
    expect(q.ms).toBeCloseTo(5_000, 6);
    expect(q.own(q.ms)).toBe(100_000);
  });

  it("says the speed: ×1 at own pace, one decimal below 10, whole above", () => {
    expect(speedText(1)).toBe("×1");
    expect(speedText(1.04)).toBe("×1");
    expect(speedText(1.26)).toBe("×1.3");
    expect(speedText(9.94)).toBe("×9.9");
    expect(speedText(9.96)).toBe("×10");
    expect(speedText(240.4)).toBe("×240");
  });

  it("finds the step shown at a time", () => {
    const times = [0, 100, 100, 250, 1000];
    expect(stepAt(times, 0)).toBe(0);
    expect(stepAt(times, 99)).toBe(0);
    expect(stepAt(times, 100)).toBe(2); // two at once: the later
    expect(stepAt(times, 999)).toBe(3);
    expect(stepAt(times, 5000)).toBe(4);
  });

  it("lasts the steps at their pace, the last one's time, and the hold", () => {
    expect(ownMs([0, 100, 200], 100)).toBe(300);
    expect(ownMs([], 0)).toBe(0);
    expect(videoMs(videoPace(300, "short"))).toBe(300 + HOLD_MS);
    expect(videoMs(videoPace(61_000, "own"))).toBe(61_000 + HOLD_MS);
    expect(videoMs(videoPace(61_000, "short"))).toBeCloseTo(SHORT_MS + HOLD_MS, 6);
  });

  it("samples a sped-up recording: steps skipped, each kept once and in order", () => {
    for (const n of [1_000, 1e4, 1e6]) {
      // n steps 100 ms apart (10 fps).
      const times = Array.from({ length: n }, (_, i) => i * 100);
      const p = videoPace(ownMs(times, 100), "short");
      const ks = sampledSteps(times, p, videoMs(p));
      expect(ks[0]).toBe(0);
      expect(ks[ks.length - 1]).toBe(n - 1);
      expect(ks.length).toBeLessThanOrEqual(Math.ceil(((SHORT_MS + HOLD_MS) / 1000) * 30) + 1);
      expect(ks.every((k, i) => i === 0 || k > ks[i - 1])).toBe(true);
      // The first 1.5 s at own pace: every step, consecutively (0..15, the 16th at 1.5 s).
      expect(ks.slice(0, 16)).toEqual(Array.from({ length: 16 }, (_, i) => i));
      // The last second at own pace: the last ten steps, consecutively.
      expect(ks.slice(-10)).toEqual(Array.from({ length: 10 }, (_, i) => n - 10 + i));
    }
    // At its own pace every step is seen.
    const times = Array.from({ length: 100 }, (_, i) => i * 100);
    expect(sampledSteps(times, videoPace(10_000, "short"), 10_000)).toEqual(times.map((_, i) => i));
  });

  it("schedules a replay from replay.ts step: frames a second, and real time", () => {
    const at = [0, 1e6, 2e6, 5e9, 5.001e9];
    const frames = [0, 2, 4];
    const fps: Pace = { kind: "fps", fps: 10 };
    const s = replaySchedule(at.length, (p) => step(at, frames, p, fps));
    expect(s.pos).toEqual([2, 4, 5]);
    expect(s.times).toEqual([0, 100, 200]);
    expect(s.last).toBe(100);
    const real: Pace = { kind: "time", speed: 1 };
    const r = replaySchedule(at.length, (p) => step(at, frames, p, real));
    expect(r.pos).toEqual([1, 2, 3, 4, 5]);
    // The first write at 0, then the gaps: 1 ms, 1 ms, the 5 s pause shortened to 1 s, 1 ms.
    expect(r.times.map((t) => Math.round(t))).toEqual([0, 1, 2, 1002, 1003]);
    expect(r.last).toBe(1);
  });

  it("records MP4 where it can, else WebM VP9, VP8", () => {
    expect(pickMime((t) => t.startsWith("video/mp4"))).toEqual({ mime: "video/mp4;codecs=avc1", ext: "mp4" });
    expect(pickMime((t) => t.startsWith("video/webm"))).toEqual({ mime: "video/webm;codecs=vp9", ext: "webm" });
    expect(pickMime((t) => t === "video/webm;codecs=vp8")).toEqual({ mime: "video/webm;codecs=vp8", ext: "webm" });
    expect(pickMime(() => false)).toBeNull();
    expect(progressText(4200, 10_000)).toBe("recording 4/10 s");
    expect(progressText(12_000, 10_000)).toBe("recording 10/10 s");
  });
});

describe("export settings", () => {
  it("parses what was stored, each broken choice its default", () => {
    expect(parseSettings(null)).toEqual(DEFAULT_SETTINGS);
    expect(parseSettings("{")).toEqual(DEFAULT_SETTINGS);
    expect(parseSettings('{"what":"video","frame":"hd","length":"own","caption":false}')).toEqual({ what: "video", frame: "hd", length: "own", caption: false });
    expect(parseSettings('{"what":"gif","caption":"no"}')).toEqual(DEFAULT_SETTINGS);
  });

  it("keeps them per browser, and works when storage throws", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
    saveSettings(st, { ...DEFAULT_SETTINGS, frame: "hd" });
    expect(m.has(SETTINGS_KEY)).toBe(true);
    expect(loadSettings(st).frame).toBe("hd");
    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } };
    expect(loadSettings(broken)).toEqual(DEFAULT_SETTINGS);
    expect(() => saveSettings(broken, DEFAULT_SETTINGS)).not.toThrow();
    expect(loadSettings(undefined)).toEqual(DEFAULT_SETTINGS);
  });
});

describe("export in public mode", () => {
  it("is off for the covered views, on for text (which shows fakes)", () => {
    expect(exportBlocked(true, "pixels")).toMatch(/public mode/);
    expect(exportBlocked(true, "heat")).toMatch(/public mode/);
    expect(exportBlocked(true, "text")).toBeNull();
    expect(exportBlocked(false, "pixels")).toBeNull();
  });

  it("exports a drawing's text frames with the same fakes the player shows, never the real text", () => {
    const d = parseData('{"frame":["#.ab","cd.#"]}\n{"frame":["xy12","34zw"]}\n') as Frames;
    const model = new FrameModel(d);
    const f = new Faker(7, { run: 2, res: 0.5, solve: 0.5 });
    const masked = drawingGrids(model, f);
    const plain = drawingGrids(new FrameModel(d), null);
    for (const i of [0, 1]) {
      expect(plain(i).text()).toBe(i === 0 ? "#.ab\ncd.#" : "xy12\n34zw");
      expect(masked(i).text()).toBe(f.text(plain(i).text()));
      expect(masked(i).text()).not.toBe(plain(i).text());
      // Cell by cell too: what the canvas draws.
      const l = masked(i).line(0)!;
      const cells = Array.from({ length: l.length }, (_, c) => String.fromCodePoint(l.cp(c))).join("");
      expect(cells).toBe(f.text(plain(i).text().split("\n")[0]));
    }
  });
});
