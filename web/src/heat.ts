// Heat frames (format v1, shared with lib/draw's writer; README "Heat
// frames"): the header, the cell encodings, the range and the colours, as
// pure functions. viz.ts parses the lines and keeps rows as strings;
// framemodel.ts applies deltas as characters, so a delta may start or end
// mid-cell; the cells are decoded here, per row, when a frame is shown.
// Rows are never changed once built (framemodel.ts), so a row's decoded
// values are cached on the row and a delta only decodes the rows it touched.
import { FrameModel, type Row } from "./framemodel";
import type { Frames } from "./viz";

export type HeatScale = "gyr" | "gray";
export type ZeroMode = "clear" | "scale";
/** The header line: scale, an optional fixed range (both ends or none), what 0 means. */
export interface HeatHeader { scale: HeatScale; min?: number; max?: number; zero: ZeroMode }
/** A cell encoding: u (unsigned), z (zigzag signed) or f (float32 bits), k digits a cell. */
export interface Enc { type: "u" | "z" | "f"; k: number }

/** A header line's value; null when it is not an object. Unknown values fall back to the defaults. */
export function parseHeatHeader(v: unknown): HeatHeader | null {
  if (!v || typeof v !== "object" || Array.isArray(v)) return null;
  const o = v as Record<string, unknown>;
  const h: HeatHeader = { scale: o.scale === "gray" ? "gray" : "gyr", zero: o.zero === "scale" ? "scale" : "clear" };
  // Both or neither: one end alone is not a range.
  if (typeof o.min === "number" && typeof o.max === "number" && Number.isFinite(o.min) && Number.isFinite(o.max) && o.min <= o.max) {
    h.min = o.min;
    h.max = o.max;
  }
  return h;
}

/** "u2", "z3", "f6": u and z take 1 to 11 digits, f exactly 6. null for anything else. */
export function parseEnc(s: string): Enc | null {
  const m = /^([uz])([1-9]|1[01])$/.exec(s);
  if (m) return { type: m[1] as "u" | "z", k: Number(m[2]) };
  return s === "f6" ? { type: "f", k: 6 } : null;
}

/** The digit alphabet: A = 0 … _ = 63. */
export const ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
const DIGIT = new Int8Array(128).fill(-1);
for (let i = 0; i < 64; i++) DIGIT[ALPHABET.charCodeAt(i)] = i;

const f32 = new Float32Array(1);
const u32 = new Uint32Array(f32.buffer);

/**
 * A row's cells as numbers, from its characters (code points). A trailing
 * part of a cell is left out; a cell with a character outside the alphabet
 * is NaN (not drawn). Integers are exact up to 2^53, rounded beyond.
 */
export function decodeCells(cp: ArrayLike<number>, enc: Enc): Float64Array {
  const k = enc.k;
  const n = Math.floor(cp.length / k);
  const out = new Float64Array(n);
  for (let c = 0, at = 0; c < n; c++) {
    // All digits but the last, then the last on its own: z needs its parity,
    // and for an odd code, hi * 64 + (last + 1) is even, so exact while the
    // value (half of it) is within 2^53.
    let hi = 0, bad = false;
    for (let j = 0; j < k - 1; j++) {
      const ch = cp[at++];
      const d = ch < 128 ? DIGIT[ch] : -1;
      if (d < 0) bad = true;
      hi = hi * 64 + d;
    }
    const ch = cp[at++];
    const d = ch < 128 ? DIGIT[ch] : -1;
    if (bad || d < 0) { out[c] = NaN; continue; }
    if (enc.type === "u") out[c] = hi * 64 + d;
    else if (enc.type === "z") out[c] = d & 1 ? -(hi * 64 + (d + 1)) / 2 : (hi * 64 + d) / 2;
    else {
      const bits = hi * 64 + d;
      if (bits > 0xffffffff) { out[c] = NaN; continue; } // the top 4 bits must be 0
      u32[0] = bits;
      out[c] = f32[0];
    }
  }
  return out;
}

/** What a frame (or row) holds: the smallest and largest finite non-zero value, and whether any cell is exactly 0. */
export interface Stats { lo: number; hi: number; zero: boolean }
export const noStats = (): Stats => ({ lo: Infinity, hi: -Infinity, zero: false });

export function addStats(into: Stats, s: Stats): Stats {
  if (s.lo < into.lo) into.lo = s.lo;
  if (s.hi > into.hi) into.hi = s.hi;
  if (s.zero) into.zero = true;
  return into;
}

/** Stats of some values: NaN and ±Inf left out, 0 counted apart. */
export function statsOf(vals: ArrayLike<number>): Stats {
  let lo = Infinity, hi = -Infinity, zero = false;
  for (let i = 0; i < vals.length; i++) {
    const v = vals[i];
    if (v === 0) { zero = true; continue; }
    if (!Number.isFinite(v)) continue;
    if (v < lo) lo = v;
    if (v > hi) hi = v;
  }
  return { lo, hi, zero };
}

interface Decoded { enc: string; vals: Float64Array; stats: Stats }
const decodedCache = new WeakMap<Row, Decoded>();

/** A row's values and stats under an encoding, cached on the row. */
export function decodedRow(row: Row, encName: string): Decoded {
  let d = decodedCache.get(row);
  if (!d || d.enc !== encName) {
    const enc = parseEnc(encName) ?? { type: "u", k: 1 };
    const vals = decodeCells(row.cp, enc);
    d = { enc: encName, vals, stats: statsOf(vals) };
    decodedCache.set(row, d);
  }
  return d;
}

/** A frame's stats, from its rows'. */
export function frameStats(rows: readonly Row[], encName: string): Stats {
  const s = noStats();
  for (const r of rows) addStats(s, decodedRow(r, encName).stats);
  return s;
}

/** Every frame's stats, for the whole-run range: per frame lo, hi and whether it has a 0. */
export interface RunStats { lo: Float64Array; hi: Float64Array; zero: Uint8Array; zeroScale: Uint8Array }

/**
 * Walks the file once, frame by frame, yielding after each (the caller
 * spreads the work over time); returns every frame's stats. A model of its
 * own steps forward, so a delta decodes only the rows it touched.
 */
export function* scanRun(data: Frames): Generator<number, RunStats> {
  const model = new FrameModel(data);
  const n = model.length;
  const out: RunStats = { lo: new Float64Array(n), hi: new Float64Array(n), zero: new Uint8Array(n), zeroScale: new Uint8Array(n) };
  for (let i = 0; i < n; i++) {
    const f = model.frame(i);
    const s = frameStats(f.rows, f.enc ?? "u1");
    out.lo[i] = s.lo;
    out.hi[i] = s.hi;
    out.zero[i] = s.zero ? 1 : 0;
    out.zeroScale[i] = f.heat?.zero === "scale" ? 1 : 0;
    yield i + 1;
  }
  return out;
}

/** scanRun at once (tests; small files). */
export function runStats(data: Frames): RunStats {
  const g = scanRun(data);
  for (;;) {
    const r = g.next();
    if (r.done) return r.value;
  }
}

/** The whole run's stats; zero: null follows each frame's header, else the viewer's choice for all. */
export function wholeRun(rs: RunStats, zero: ZeroMode | null): Stats {
  const s = noStats();
  for (let i = 0; i < rs.lo.length; i++) {
    addStats(s, { lo: rs.lo[i], hi: rs.hi[i], zero: false });
    if (rs.zero[i] && (zero === "scale" || (zero === null && rs.zeroScale[i]))) s.zero = true;
  }
  return s;
}

/** A range to colour by: lo and hi; fixed: the header's. */
export interface Range { lo: number; hi: number; fixed: boolean }

/** A range from stats under a zero mode: 0 counts only when it is on the scale. null: nothing to draw. */
export function rangeOf(s: Stats, zero: ZeroMode): Range | null {
  let lo = s.lo, hi = s.hi;
  if (zero === "scale" && s.zero) { lo = Math.min(lo, 0); hi = Math.max(hi, 0); }
  return lo <= hi ? { lo, hi, fixed: false } : null;
}

/**
 * The range a frame is coloured by: the header's min/max when it has them;
 * else this frame's own values (perFrame) or the whole run's (run: null
 * while the scan is still going, so the frame's own until then).
 */
export function pickRange(o: { header?: HeatHeader; zero: ZeroMode; perFrame: boolean; frame: Stats; run: Stats | null }): Range | null {
  const h = o.header;
  if (h && h.min !== undefined && h.max !== undefined) return { lo: h.min, hi: h.max, fixed: true };
  return rangeOf(o.perFrame || !o.run ? o.frame : o.run, o.zero);
}

/**
 * A value's place on the scale, 0..1: clamped to the range; log maps
 * log(1 + v - lo). NaN for what is not drawn (NaN, ±Inf, a clear 0). A
 * range of one value puts everything at the top: a grid of 0s and 1s with
 * clear zeros reads as lit cells on the background (red, or white on gray).
 */
export function norm(v: number, r: Range, log: boolean, zero: ZeroMode): number {
  if (!Number.isFinite(v) || (v === 0 && zero === "clear")) return NaN;
  const span = r.hi - r.lo;
  if (!(span > 0)) return 1;
  const x = Math.min(span, Math.max(0, v - r.lo));
  return log ? Math.log1p(x) / Math.log1p(span) : x / span;
}

// The scales' stops, interpolated in RGB. Not flipped in the light theme: the colours may mean something.
const STOPS: Record<HeatScale, [number, number, number][]> = {
  gyr: [[26, 152, 80], [250, 204, 21], [215, 48, 39]], // green, yellow, red
  gray: [[0, 0, 0], [255, 255, 255]],
};

/** The colour at t (0..1, clamped) on a scale, as [r, g, b]. */
export function scaleRgb(scale: HeatScale, t: number): [number, number, number] {
  const s = STOPS[scale];
  const x = Math.min(1, Math.max(0, t)) * (s.length - 1);
  const i = Math.min(s.length - 2, Math.floor(x));
  const f = x - i;
  return [0, 1, 2].map((j) => Math.round(s[i][j] + (s[i + 1][j] - s[i][j]) * f)) as [number, number, number];
}

/** Steps in a lookup table: index round(t * LUT), so 0, 0.5 and 1 land on the stops. */
export const LUT = 1024;

/** A scale as LUT + 1 colours: ImageData pixels (ABGR), CSS and [r, g, b, a], by index round(t * LUT). */
export interface Lut { px: Uint32Array; css: string[]; rgb: [number, number, number, number][] }
const luts = new Map<HeatScale, Lut>();
export function lutOf(scale: HeatScale): Lut {
  let l = luts.get(scale);
  if (!l) {
    l = { px: new Uint32Array(LUT + 1), css: [], rgb: [] };
    for (let i = 0; i <= LUT; i++) {
      const [r, g, b] = scaleRgb(scale, i / LUT);
      l.px[i] = ((255 << 24) | (b << 16) | (g << 8) | r) >>> 0;
      l.css.push(`rgb(${r}, ${g}, ${b})`);
      l.rgb.push([r, g, b, 255]);
    }
    luts.set(scale, l);
  }
  return l;
}

/** The legend's gradient as CSS. */
export function gradientCss(scale: HeatScale): string {
  const stops = STOPS[scale].map((c, i, a) => `rgb(${c.join(", ")}) ${Math.round((i / (a.length - 1)) * 100)}%`);
  return `linear-gradient(to right, ${stops.join(", ")})`;
}

/** A value exactly: integers as they are; a float32 as the shortest decimal that reads back as the same float32. */
export function exactValue(v: number, enc: string): string {
  if (Number.isNaN(v)) return "NaN";
  if (!Number.isFinite(v)) return v > 0 ? "+Inf" : "-Inf";
  if (enc !== "f6") return Math.abs(v) > Number.MAX_SAFE_INTEGER ? `≈${v}` : String(v);
  for (let p = 1; p <= 9; p++) {
    const s = Number(v.toPrecision(p));
    if (Math.fround(s) === v) return String(s);
  }
  return String(v);
}

/** A value short enough for a cell: integers as they are (exponent past 6 digits), floats to 3 significant digits. */
export function cellText(v: number): string {
  if (Number.isInteger(v) && Math.abs(v) < 1e6) return String(v);
  const a = Math.abs(v);
  if (a >= 1e6 || (a > 0 && a < 1e-3)) return v.toExponential(1).replace("e+", "e");
  return String(Number(v.toPrecision(3)));
}
