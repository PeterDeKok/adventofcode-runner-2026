// The draw player's model: frame i of a frames file, rebuilt from the
// compact lines (viz.ts) when it is shown. Whole-frame lines are keyframes;
// frame i is the keyframe at or before it with the deltas after it applied.
// The current frame is kept as rows of code points, so stepping forward
// applies one delta; going back seeks again from a keyframe.
//
// Rows are never changed once built: a delta copies the rows it touches
// and shares the rest, so a frame handed out stays valid (React may hold
// it) and a renderer can skip rows that are the same object as before.
import { parseAnsi, type Style } from "./ansi";
import type { HeatHeader } from "./heat";
import { type DeltaEntry, type Frame, type Frames, type Glyph, type LabelGroup, type Palette, type Segment } from "./viz";

/** One row of a frame. */
export interface Row {
  /** The code points shown (escapes left out). */
  readonly cp: Uint32Array;
  /** The row as written, with its escapes (Paint): only rows that have any. */
  readonly raw?: string;
  /** Per cell, the style a row's escapes give it; undefined where they leave it plain. */
  readonly esc?: readonly (Style | undefined)[];
}

/** A frame as shown: its rows and what the file says about it. */
export interface Shown {
  index: number;
  /** The run's frame number (old files: none). */
  n?: number;
  /** Frames the run drew before this one that the file does not have (thinning). */
  gap: number;
  label?: string;
  palette?: Palette;
  glyphs?: Record<string, Glyph>;
  rows: readonly Row[];
  /** The widest row, in cells. */
  width: number;
  /** Whether any row has escapes. */
  painted: boolean;
  /** Heat files: the header in force and the cell encoding (rows are the encoded characters; heat.ts decodes them). */
  heat?: HeatHeader;
  enc?: string;
  /** The frame's own labels (viz.ts). */
  labels?: LabelGroup[];
}

const empty = new Uint32Array(0);

/** A row from text without escapes. */
export function plainRow(s: string): Row {
  const cp = new Uint32Array(s.length); // at most this many code points
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) {
      cp[n++] = s.codePointAt(i)!;
      i++;
    } else {
      cp[n++] = c;
    }
  }
  return { cp: n === s.length ? cp : cp.slice(0, n) };
}

/** A row as written: escapes become per-cell styles. */
export function rowOf(s: string): Row {
  if (!s.includes("\x1b")) return plainRow(s);
  const cps: number[] = [];
  const esc: (Style | undefined)[] = [];
  for (const seg of parseAnsi(s).segments) {
    const st = seg.style;
    const styled = !!(st.fg || st.bg || st.bold || st.dim || st.italic || st.underline);
    for (const ch of seg.text) {
      cps.push(ch.codePointAt(0)!);
      esc.push(styled ? st : undefined);
    }
  }
  return { cp: Uint32Array.from(cps), raw: s, esc };
}

const textCache = new WeakMap<Row, string>();

/** A row's text without escapes. */
export function rowText(r: Row): string {
  let s = textCache.get(r);
  if (s === undefined) {
    s = "";
    // In slices: fromCodePoint with a million arguments overflows the stack.
    for (let i = 0; i < r.cp.length; i += 4096) s += String.fromCodePoint(...r.cp.subarray(i, i + 4096));
    textCache.set(r, s);
  }
  return s;
}

/** Writes a delta entry's segments into cp from col on, cut at the row's end (as frames.go's decoder). */
function writeSegments(cp: Uint32Array, col: number, e: DeltaEntry) {
  let at = col;
  for (let k = 2; k < e.length && at < cp.length; k++) {
    const s = e[k] as Segment;
    if (typeof s === "string") {
      for (let i = 0; i < s.length && at < cp.length; i++) {
        const c = s.charCodeAt(i);
        if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) {
          cp[at++] = s.codePointAt(i)!;
          i++;
        } else {
          cp[at++] = c;
        }
      }
    } else {
      const c = s[1].codePointAt(0);
      if (c === undefined) continue;
      if (s[1].length > (c > 0xffff ? 2 : 1)) {
        // Not one character (frames.go never writes that): repeat it as text.
        writeSegments(cp, at, [0, 0, s[1].repeat(s[0])]);
        at += s[0] * [...s[1]].length;
      } else {
        const stop = Math.min(cp.length, at + s[0]);
        cp.fill(c, at, stop);
        at = stop;
      }
    }
  }
}

/** Code points a delta entry writes. */
function entryCells(e: DeltaEntry): number {
  let n = 0;
  for (let k = 2; k < e.length; k++) {
    const s = e[k] as Segment;
    n += typeof s === "string" ? [...s].length : s[0] * [...s[1]].length;
  }
  return n;
}

/** The rows after a delta: copies of the rows it changes, the rest shared. */
export function applyDelta(prev: readonly Row[], delta: DeltaEntry[], h: number): Row[] {
  const rows: Row[] = new Array(h);
  for (let j = 0; j < h; j++) rows[j] = j < prev.length ? prev[j] : { cp: empty };
  const fresh = new Set<number>(); // rows already copied by this delta
  for (const e of delta) {
    const [row, col] = e;
    if (row < 0 || row >= h) continue;
    if (col < 0) {
      const cp = new Uint32Array(entryCells(e));
      writeSegments(cp, 0, e);
      rows[row] = { cp };
      fresh.add(row);
      continue;
    }
    if (!fresh.has(row)) {
      rows[row] = { cp: rows[row].cp.slice() }; // drops escapes: deltas never follow them
      fresh.add(row);
    }
    writeSegments(rows[row].cp as Uint32Array, col, e);
  }
  return rows;
}

/** Plays a frames file: frame(i) for any i, cheap when stepping forward. */
export class FrameModel {
  readonly frames: Frame[];
  /** Indexes of the whole-frame lines. */
  readonly keys: number[] = [];
  private cur: { i: number; rows: Row[] } | null = null;
  /** Deltas applied so far (tests check that stepping does not re-seek). */
  applied = 0;

  constructor(data: Frames) {
    this.frames = data.frames;
    this.frames.forEach((f, i) => { if (f.rows) this.keys.push(i); });
  }

  get length(): number { return this.frames.length; }

  /** The keyframe at or before i. */
  keyAt(i: number): number {
    let lo = 0, hi = this.keys.length - 1, k = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (this.keys[mid] <= i) { k = this.keys[mid]; lo = mid + 1; } else hi = mid - 1;
    }
    return k;
  }

  private rowsAt(i: number): Row[] {
    const k = this.keyAt(i);
    if (k < 0) return []; // parseData never starts with a delta
    let at: { i: number; rows: Row[] };
    if (this.cur && this.cur.i <= i && this.cur.i >= k) at = this.cur;
    else at = { i: k, rows: this.frames[k].rows!.map(rowOf) };
    let rows = at.rows;
    for (let j = at.i + 1; j <= i; j++) {
      const f = this.frames[j];
      if (f.rows) { rows = f.rows.map(rowOf); continue; } // never: k is the last keyframe
      rows = applyDelta(rows, f.delta!, f.h!);
      this.applied++;
    }
    this.cur = { i, rows };
    return rows;
  }

  /** Frame i (clamped to the file). */
  frame(i: number): Shown {
    i = Math.max(0, Math.min(this.frames.length - 1, i));
    const f = this.frames[i];
    const rows = this.rowsAt(i);
    let width = 0, painted = false;
    for (const r of rows) {
      if (r.cp.length > width) width = r.cp.length;
      if (r.raw) painted = true;
    }
    const prevN = i > 0 ? this.frames[i - 1].n : 0;
    const gap = f.n !== undefined && prevN !== undefined ? Math.max(0, f.n - prevN - 1) : 0;
    const out: Shown = { index: i, n: f.n, gap, label: f.label, palette: f.palette, glyphs: f.glyphs, rows, width, painted };
    if (f.heat) { out.heat = f.heat; out.enc = f.enc; }
    if (f.labels) out.labels = f.labels;
    return out;
  }
}

/**
 * The player's frame counter: the run's frame number and the gap before it
 * ("frame 452 · skipped 7541 before"), with the place in the file when the
 * two differ. Old files (no n): "frame 3/40".
 */
export function frameCounter(s: Shown, count: number): string {
  if (s.n === undefined) return `frame ${s.index + 1}/${count}`;
  let out = `frame ${s.n}`;
  if (s.n !== s.index + 1) out += ` (${s.index + 1}/${count} in the file)`;
  if (s.gap > 0) out += ` · skipped ${s.gap} before`;
  return out;
}

/** What the file says about itself: thinned (the end line's tally), or not closed (no end line). */
export function fileNotes(data: Frames): { thinned?: string; open?: string } {
  const e = data.end;
  if (e) return e.dropped > 0 ? { thinned: `thinned: ${e.written} of ${e.frames} frames kept, to stay under the file's budget` } : {};
  // Old files (frames without n) never had an end line: nothing to say.
  if (!data.frames.some((f) => f.n !== undefined)) return {};
  return { open: "not closed: the run did not call Close (or was cut off), so frames held back for the end may be missing" };
}
