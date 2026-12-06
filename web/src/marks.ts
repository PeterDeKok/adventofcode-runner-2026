// The draw player's timeline and its marks (viz.ts parses them): when each
// frame shows, and which frames' marks are drawn at a moment and how
// strongly. Pure, so it can be tested; markdraw.ts draws the layers.
//
// A tick is 1000/fps ms. Frame i lasts its hold (ticks or ms; else one
// tick), so frame i starts at the sum of the holds before it. Its marks
// are drawn at full strength while it shows; when it ends they fade
// linearly to nothing over its fade (else 0: gone with the frame), drawn
// under the later frames' marks. A file without holds and fades plays at
// one frame per tick, as it always did.
import type { Rect } from "./exportmodel";
import type { Size } from "./viewport";
import { cpLen, type Frame, type LabelGroup, type Mark, type Timing } from "./viz";

/** How far back (in frames) marks still fading are looked for: frame(i) stays cheap in 100k-frame files. */
export const LOOKBACK = 512;

/** Marks drawn at a moment: one frame's, at alpha (1 full, towards 0 as they fade). */
export interface MarkLayer { marks: readonly Mark[]; alpha: number }

const msOf = (t: Timing | undefined, tick: number, dflt: number): number => (!t ? dflt : "ms" in t ? t.ms : t.ticks * tick);

export class Timeline {
  /** One tick, ms. */
  readonly tick: number;
  /** When frame i starts (ms from the first); start[length]: when the last one ends. */
  readonly start: Float64Array;
  /** Per frame with marks, how long they fade (ms); null when no frame's marks fade. */
  readonly fade: Float64Array | null;

  constructor(readonly frames: readonly Frame[], fps: number) {
    const n = frames.length;
    const tick = (this.tick = 1000 / fps);
    const start = (this.start = new Float64Array(n + 1));
    let fade: Float64Array | null = null;
    for (let i = 0; i < n; i++) {
      const f = frames[i];
      start[i + 1] = start[i] + msOf(f.hold, tick, tick);
      if (f.marks && f.fade) {
        const ms = msOf(f.fade, tick, 0);
        if (ms > 0) (fade ??= new Float64Array(n))[i] = ms;
      }
    }
    this.fade = fade;
  }

  get length(): number { return this.frames.length; }
  /** Whether any marks fade (the player then animates between frames). */
  get fades(): boolean { return this.fade !== null; }
  /** How long frame i shows, ms. */
  dur(i: number): number { return this.start[i + 1] - this.start[i]; }

  /** The frame shown at t (ms): the last that starts at or before it (a frame of no length is passed over), clamped to the file. */
  indexAt(t: number): number {
    let lo = 0, hi = this.length - 1, k = 0;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (this.start[mid] <= t) { k = mid; lo = mid + 1; } else hi = mid - 1;
    }
    return k;
  }

  /**
   * The marks drawn at t while frame i shows (paused: t = start[i]): the
   * earlier frames' still fading, oldest first, then frame i's own at full
   * strength. Earlier frames are looked for LOOKBACK frames back at most.
   */
  layers(i: number, t: number): MarkLayer[] {
    const out: MarkLayer[] = [];
    if (i < 0 || i >= this.length) return out;
    const fade = this.fade;
    if (fade) {
      for (let j = Math.max(0, i - LOOKBACK); j < i; j++) {
        const d = fade[j];
        if (!(d > 0)) continue;
        const end = this.start[j + 1];
        const a = t <= end ? 1 : 1 - (t - end) / d;
        if (a > 0) out.push({ marks: this.frames[j].marks!, alpha: a });
      }
    }
    const own = this.frames[i].marks;
    if (own) out.push({ marks: own, alpha: 1 });
    return out;
  }

  /** When the last of the earlier frames' fades (within LOOKBACK) ends, ms; -Infinity when none reaches past frame i's start. */
  fadeEnd(i: number): number {
    let e = -Infinity;
    const fade = this.fade;
    if (!fade) return e;
    for (let j = Math.max(0, i - LOOKBACK); j < i; j++) {
      if (fade[j] > 0) e = Math.max(e, this.start[j + 1] + fade[j]);
    }
    return e > this.start[i] ? e : -Infinity;
  }
}

/**
 * An export's steps along the timeline: every frame at its start, and
 * where earlier marks fade during a frame, a step every tick after its
 * start until the fades are over (the first tick past them shows them
 * gone). frame: the frame shown at step k, times: when (ms, ascending, the
 * first 0), last: how long the last frame shows. Without holds and fades:
 * one step per frame, a tick apart.
 */
export function exportSteps(tl: Timeline): { frame: number[]; times: number[]; last: number } {
  const frame: number[] = [], times: number[] = [];
  const n = tl.length;
  for (let i = 0; i < n; i++) {
    const s = tl.start[i];
    frame.push(i);
    times.push(s);
    if (!tl.fades) continue;
    const next = tl.start[i + 1], fe = tl.fadeEnd(i);
    if (fe === -Infinity) continue;
    for (let k = 1; ; k++) {
      const t = s + k * tl.tick;
      if (t >= next) break;
      frame.push(i);
      times.push(t);
      if (t >= fe) break;
    }
  }
  return { frame, times, last: n > 0 ? tl.dur(n - 1) : 0 };
}

/** The cells the layers draw on, within content (cells c, rows r): null when none. */
export function marksBounds(layers: readonly MarkLayer[], content: Size): Rect | null {
  let c0 = Infinity, r0 = Infinity, c1 = -Infinity, r1 = -Infinity;
  for (const l of layers) {
    for (const m of l.marks) {
      for (let k = 0; k < m.pts.length; k += 2) {
        let y = m.pts[k], x = m.pts[k + 1];
        if (m.kind === "cells") {
          if (y < 0 || x < 0 || y >= content.h || x >= content.w) continue;
        } else {
          // A vertex outside: the outline is clipped at the grid's edge.
          y = Math.max(0, Math.min(content.h - 1, y));
          x = Math.max(0, Math.min(content.w - 1, x));
        }
        c0 = Math.min(c0, x); c1 = Math.max(c1, x + 1);
        r0 = Math.min(r0, y); r1 = Math.max(r1, y + 1);
      }
    }
  }
  return c0 === Infinity ? null : { c0, r0, c1, r1 };
}

// ---- labels ----
//
// A frame's labels (viz.ts LabelGroup) show while their frame shows: no
// fade, no look-back. A label is centred in its cell, monospace, as large
// as fits the cell (the heat view's value-text rule) and not drawn below
// LABEL_MIN CSS pixels: no ellipsis, it fits or waits for zoom (the heat
// view's hover line shows it in full).

/** The smallest label drawn, CSS pixels. */
export const LABEL_MIN = 9;

/** A label's font size in a cell w × h (pixels) for text of len characters: the heat view's value-text rule. */
export function labelSize(w: number, h: number, len: number): number {
  return Math.floor(Math.min(h * 0.55, (w * 0.9) / (len * 0.62)));
}

/** A label to draw: its cell, text and font size. */
export interface PlacedLabel { r: number; c: number; text: string; size: number }

/**
 * Per group, in order, its labels on cells within vis (columns c0..c1, rows
 * r0..r1, ends excluded) whose size in a cell cw × ch comes to min or more.
 * Nothing at all when not even one character would fit, without looking at
 * a single label (a zoomed-out grid with a label on every cell).
 */
export function placeLabels(groups: readonly LabelGroup[] | undefined, vis: { c0: number; c1: number; r0: number; r1: number }, cw: number, ch: number, min: number): PlacedLabel[][] {
  const out: PlacedLabel[][] = [];
  if (!groups?.length || vis.c1 <= vis.c0 || vis.r1 <= vis.r0 || labelSize(cw, ch, 1) < min) return out;
  const { c0, c1, r0, r1 } = vis;
  for (const g of groups) {
    const placed: PlacedLabel[] = [];
    const p = g.pts;
    for (let k = 0, j = 0; k < p.length; k += 2, j++) {
      const r = p[k], c = p[k + 1];
      if (r < r0 || r >= r1 || c < c0 || c >= c1) continue; // out of sight or off the grid
      const text = g.texts[j];
      const size = labelSize(cw, ch, cpLen(text));
      if (size >= min) placed.push({ r, c, text, size });
    }
    out.push(placed);
  }
  return out;
}

/** The cells the labels are on, within content (cells c, rows r): null when none. */
export function labelsBounds(groups: readonly LabelGroup[] | undefined, content: Size): Rect | null {
  let c0 = Infinity, r0 = Infinity, c1 = -Infinity, r1 = -Infinity;
  for (const g of groups ?? []) {
    const p = g.pts;
    for (let k = 0; k < p.length; k += 2) {
      const y = p[k], x = p[k + 1];
      if (y < 0 || x < 0 || y >= content.h || x >= content.w) continue;
      c0 = Math.min(c0, x); c1 = Math.max(c1, x + 1);
      r0 = Math.min(r0, y); r1 = Math.max(r1, y + 1);
    }
  }
  return c0 === Infinity ? null : { c0, r0, c1, r1 };
}

/** The texts labelling cell (r, c), in drawing order. */
export function labelsAt(groups: readonly LabelGroup[] | undefined, r: number, c: number): string[] {
  const out: string[] = [];
  for (const g of groups ?? []) {
    const p = g.pts;
    for (let k = 0; k < p.length; k += 2) if (p[k] === r && p[k + 1] === c) out.push(g.texts[k >> 1]);
  }
  return out;
}
