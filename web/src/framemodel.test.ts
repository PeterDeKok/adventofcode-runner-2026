import { describe, expect, it } from "vitest";
import { expectFast, PERF_TIMEOUT_MS } from "./expectfast";
import { fileNotes, frameCounter, FrameModel, rowText, type Shown } from "./framemodel";
import { color256 } from "./ansi";
import { parseData, type Frames } from "./viz";

// A test-side writer, as lib/draw's frames.go encodes: changed rows only,
// [row, col, segment...] with runs of 4+ as [count, "c"], col -1 for a row
// whose length changed; a whole frame when asked (key) or after escapes.
function segments(text: string[]): (string | [number, string])[] {
  const out: (string | [number, string])[] = [];
  let lit = "";
  for (let i = 0; i < text.length;) {
    let j = i;
    while (j < text.length && text[j] === text[i]) j++;
    if (j - i >= 4) {
      if (lit) { out.push(lit); lit = ""; }
      out.push([j - i, text[i]]);
    } else lit += text.slice(i, j).join("");
    i = j;
  }
  if (lit) out.push(lit);
  return out;
}

class Writer {
  lines: string[] = [];
  private prev: string[][] | null = null;
  private n = 0;
  frame(label: string, rows: string[], opts: { key?: boolean; skip?: number } = {}) {
    this.n += 1 + (opts.skip ?? 0);
    const escapes = rows.some((r) => r.includes("\x1b"));
    const cur = escapes ? null : rows.map((r) => [...r]);
    if (this.prev && cur && !opts.key) {
      const d: unknown[] = [];
      cur.forEach((row, i) => {
        const old = this.prev![i];
        if (!old || old.length !== row.length) { d.push([i, -1, ...segments(row)]); return; }
        let lo = 0;
        while (lo < row.length && row[lo] === old[lo]) lo++;
        if (lo === row.length) return;
        let hi = row.length - 1;
        while (row[hi] === old[hi]) hi--;
        d.push([i, lo, ...segments(row.slice(lo, hi + 1))]);
      });
      this.lines.push(JSON.stringify({ delta: d, h: cur.length, n: this.n, ...(label ? { label } : {}) }));
    } else {
      this.lines.push(JSON.stringify({ frame: rows, n: this.n, ...(label ? { label } : {}) }));
    }
    this.prev = cur;
  }
  palette(p: Record<string, string>) { this.lines.push(JSON.stringify({ palette: p })); }
  close(dropped = 0) {
    const written = this.lines.filter((l) => !l.startsWith('{"palette"')).length;
    this.lines.push(JSON.stringify({ end: { frames: this.n, written, dropped } }));
  }
  text() { return this.lines.join("\n") + "\n"; }
}

const frames = (text: string): Frames => {
  const d = parseData(text);
  if (d?.kind !== "frames") throw new Error("not frames");
  return d;
};
const texts = (s: Shown) => s.rows.map(rowText);

// Deterministic randomness, so a failure repeats.
function rng(seed: number) {
  let x = seed;
  return (k: number) => { // mulberry32
    x = (x + 0x6d2b79f5) | 0;
    let t = Math.imul(x ^ (x >>> 15), 1 | x);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) % k;
  };
}

describe("frame model", () => {
  it("rebuilds every frame exactly from deltas (as frames_test.go TestDeltasPlayBackExactly)", () => {
    const w = new Writer();
    const want: string[][] = [];
    const r = rng(1);
    let g: string[][] = Array.from({ length: 30 }, () => [...".".repeat(60)]);
    for (let n = 1; n <= 200; n++) {
      switch (n % 50) {
        case 10: // a rectangle
          for (let y = 5; y < 20; y++) for (let x = 3; x < 50; x++) g[y][x] = "#";
          break;
        case 20: // fewer, longer rows, wide characters
          g = g.slice(0, 25);
          g[2] = [..."é".repeat(70)];
          g[3] = [..."🎄木".repeat(35)];
          break;
        case 30: // empty
          g = [];
          break;
        case 31:
          g = Array.from({ length: 30 }, () => [...".".repeat(60)]);
          break;
        default:
          for (let k = 0; k < 5; k++) {
            if (g.length === 0) continue;
            const y = r(g.length);
            if (g[y].length) g[y][r(g[y].length)] = "#O^7"[r(4)];
          }
      }
      const rows = g.map((row) => row.join(""));
      want.push(rows);
      w.frame(`step ${n}`, rows, { key: n % 40 === 0 });
    }
    w.close();
    const d = frames(w.text());
    expect(d.skipped).toBe(0);
    expect(d.frames.filter((f) => f.delta).length).toBeGreaterThan(150);
    expect(d.end).toEqual({ frames: 200, written: 200, dropped: 0 });
    expect(d.height).toBe(30);
    expect(d.width).toBe(70);
    expect(d.chars[0]).toBe("."); // order of first appearance
    expect(new Set(d.chars)).toEqual(new Set([".", "#", "O", "^", "7", "é", "🎄", "木"]));
    const m = new FrameModel(d);
    // Forward, one step at a time: one delta per step, never a re-seek.
    for (let i = 0; i < 200; i++) {
      const s = m.frame(i);
      expect(texts(s)).toEqual(want[i]);
      expect(s.label).toBe(`step ${i + 1}`);
      expect(s.n).toBe(i + 1);
      expect(s.gap).toBe(0);
    }
    expect(m.applied).toBe(d.frames.filter((f) => f.delta).length);
    // Backwards and jumps: re-seeks from a keyframe, same frames.
    for (const i of [199, 120, 19, 18, 49, 0, 79, 80, 81, 29, 30, 31, 150, 149]) {
      expect(texts(m.frame(i))).toEqual(want[i]);
    }
    expect(m.frame(29).rows.length).toBe(0);
    expect(m.frame(19).width).toBe(70);
  });

  it("keeps frames handed out valid: deltas copy the rows they change", () => {
    const w = new Writer();
    w.frame("", ["....", "...."]);
    w.frame("", ["#...", "...."]);
    w.frame("", ["##..", "...."]);
    const m = new FrameModel(frames(w.text()));
    const a = m.frame(0), b = m.frame(1), c = m.frame(2);
    expect(texts(a)).toEqual(["....", "...."]);
    expect(texts(b)).toEqual(["#...", "...."]);
    expect(texts(c)).toEqual(["##..", "...."]);
    expect(c.rows[1]).toBe(a.rows[1]); // unchanged: the same row object
    expect(c.rows[0]).not.toBe(b.rows[0]);
  });

  it("plays painted whole frames, their escapes as per-cell styles", () => {
    const w = new Writer();
    const dots = ".".repeat(10);
    w.frame("", [dots, dots]);
    w.frame("", ["\x1b[31m#\x1b[0m" + dots.slice(1), dots]);
    w.frame("", ["#" + dots.slice(1), dots]);
    w.frame("", ["#" + dots.slice(1), dots.slice(1) + "#"]);
    const d = frames(w.text());
    expect(d.frames.map((f) => (f.rows ? "frame" : "delta"))).toEqual(["frame", "frame", "frame", "delta"]);
    expect(d.width).toBe(10);
    const m = new FrameModel(d);
    const p = m.frame(1);
    expect(p.painted).toBe(true);
    expect(texts(p)[0]).toBe("#" + dots.slice(1));
    expect(p.rows[0].raw).toContain("\x1b[31m");
    expect(p.rows[0].esc?.[0]).toEqual({ fg: color256(1) });
    expect(p.rows[0].esc?.[1]).toBeUndefined();
    expect(m.frame(3).painted).toBe(false);
    expect(texts(m.frame(3))).toEqual(["#" + dots.slice(1), dots.slice(1) + "#"]);
  });

  it("gives each frame the palette (and glyphs) in effect, labels, and the gaps in n", () => {
    const w = new Writer();
    w.frame("a", ["#."]);
    w.palette({ "#": "green", "^": "red arrow-up", "v": "arrow-down" });
    w.frame("b", ["^."], { skip: 3 });
    w.frame("", ["v."]);
    w.palette({});
    w.frame("d", ["v#"], { skip: 7541 });
    w.close(7544);
    const d = frames(w.text());
    expect(d.end).toEqual({ frames: 7548, written: 4, dropped: 7544 });
    const m = new FrameModel(d);
    const s = [0, 1, 2, 3].map((i) => m.frame(i));
    expect(s.map((f) => f.n)).toEqual([1, 5, 6, 7548]);
    expect(s.map((f) => f.gap)).toEqual([0, 3, 0, 7541]);
    expect(s.map((f) => f.label)).toEqual(["a", "b", undefined, "d"]);
    expect(s[0].palette).toBeUndefined();
    expect(s[1].palette).toEqual({ "#": { fg: color256(2) }, "^": { fg: color256(1) }, v: {} });
    expect(s[1].glyphs).toEqual({ "^": "arrow-up", v: "arrow-down" });
    expect(s[2].glyphs).toBe(s[1].glyphs);
    expect(s[3].palette).toBeUndefined();
    expect(s[3].glyphs).toBeUndefined();
    expect(texts(s[3])).toEqual(["v#"]);
  });

  it("says the run's frame number, the gaps, and what the file says about itself", () => {
    const w = new Writer();
    w.frame("", ["#"]);
    w.frame("", ["."], { skip: 7541 });
    const open = frames(w.text());
    const m = new FrameModel(open);
    expect(frameCounter(m.frame(0), 2)).toBe("frame 1");
    expect(frameCounter(m.frame(1), 2)).toBe("frame 7543 (2/2 in the file) · skipped 7541 before");
    expect(fileNotes(open).open).toMatch(/^not closed/);
    w.close(7541);
    expect(fileNotes(frames(w.text()))).toEqual({ thinned: "thinned: 2 of 7543 frames kept, to stay under the file's budget" });
    const closed = new Writer();
    closed.frame("", ["#"]);
    closed.close();
    expect(fileNotes(frames(closed.text()))).toEqual({});
    const old = frames('{"frame":["#"]}\n{"frame":["."]}\n');
    expect(fileNotes(old)).toEqual({});
    expect(frameCounter(new FrameModel(old).frame(1), 2)).toBe("frame 2/2");
  });

  it("counts a first frame past 1 as a gap", () => {
    const m = new FrameModel(frames('{"frame":["#"],"n":4}\n'));
    expect(m.frame(0).gap).toBe(3);
  });

  it("reads old files: whole frames without n, no end line", () => {
    const d = frames('{"frame":["#.",".#"],"label":"step 1"}\n{"frame":[".#","#."]}\n');
    expect(d.end).toBeUndefined();
    const m = new FrameModel(d);
    expect(m.keys).toEqual([0, 1]);
    const s = m.frame(1);
    expect(s.n).toBeUndefined();
    expect(s.gap).toBe(0);
    expect(texts(s)).toEqual([".#", "#."]);
    expect(texts(m.frame(0))).toEqual(["#.", ".#"]);
  });

  it("skips a delta with nothing before it, or with a row past h", () => {
    const d = parseData('{"delta":[[0,0,"#"]],"h":1,"n":1}\n{"frame":["..."],"n":2}\n{"delta":[[3,0,"#"]],"h":1,"n":3}\n{"delta":[[0,1,[2,"#"]]],"h":1,"n":4}\n');
    expect(d?.kind).toBe("frames");
    if (d?.kind !== "frames") return;
    expect(d.skipped).toBe(2);
    expect(texts(new FrameModel(d).frame(1))).toEqual([".##"]);
  });

  it("cuts a write at the row's end and grows new rows empty, as frames.go's decoder", () => {
    const d = frames('{"frame":["..."]}\n{"delta":[[0,2,"##"],[2,-1,"ab"]],"h":3}\n');
    expect(texts(new FrameModel(d).frame(1))).toEqual(["..#", "", "ab"]);
  });

  // The timed bounds are the asserts below; the timeout covers them all plus building the fixture.
  it("steps through a 1000x1000 file of a few hundred frames quickly", () => {
    const w = new Writer();
    const r = rng(7);
    const g = Array.from({ length: 1000 }, () => [...".".repeat(1000)]);
    for (let n = 0; n < 300; n++) {
      for (let k = 0; k < 200; k++) g[r(1000)][r(1000)] = "#";
      w.frame("", g.map((row) => row.join("")), { key: n % 100 === 0 });
    }
    const t0 = performance.now();
    const m = new FrameModel(frames(w.text()));
    const t1 = performance.now();
    for (let i = 0; i < 300; i++) m.frame(i);
    const t2 = performance.now();
    m.frame(250);
    m.frame(249);
    const t3 = performance.now();
    expect(rowText(m.frame(299).rows[0])).toBe(g[0].join(""));
    // Generous bounds (slow CI machines); typical numbers are a tenth of these.
    expectFast(t1 - t0, 5000, "parsing 300 frames of 1000x1000");
    expectFast((t2 - t1) / 300, 50, "one frame step (mean of 300)");
    expectFast(t3 - t2, 2000, "seeking back to frames 250 and 249");
  }, PERF_TIMEOUT_MS);
});
