// Data a run wrote to AOC_OUT as JSON lines, in one of two shapes:
//
//   points: {"x": 3, "y": 17, "series": "queue"}     one per line; series optional
//   frames: {"frame": ["#..", ".#."], "n": 3, "label": "step 3"}   n and label optional
//
// Frames may be coloured: rows can hold ANSI SGR colour codes, and a
// palette line {"palette": {"#": "green", "O": "#e06c75", ".": "dim"}}
// colours by character every frame after it, until the next palette line.
// A palette value may name a glyph after the colour ("red arrow-up"), drawn
// by the pixel view. A palette line is neither a frame nor a point, and not
// a skipped line.
//
// Compact frames (lib/draw's frames.go writes and defines them): a delta
// line {"delta": [[row, col, segment...]], "h": 4, "n": 2} changes the
// frame before it, and an end line {"end": {"frames", "written",
// "dropped"}} says the run closed the file. n numbers every frame the run
// drew, written or not: gaps are frames thinning dropped. Deltas stay
// compact here; framemodel.ts rebuilds a frame when it is shown.
//
// Heat frames (lib/draw's heat writer; format v1, README "Heat frames"): a
// file whose first line is a header {"heat": {"scale": "gyr"|"gray", "min"?,
// "max"?, "zero": "clear"|"scale"}} holds numbers instead of text. Every
// whole frame names its encoding, "enc": "u<k>" (unsigned), "z<k>" (signed,
// zigzag) or "f6" (float32 bits); a cell is k base64 digits (A-Z a-z 0-9 - _,
// big-endian), so a row of c cells is c*k characters. Deltas are as above,
// in characters (they may start mid-cell), under the enc of the last whole
// frame. A later header replaces the first for the frames after it; palette
// lines are ignored. heat.ts decodes the cells when a frame is shown, so
// here they stay strings; width counts cells, not characters.
//
// Marks and timing (lib/draw's frame options; frames.go's format comment
// is the source of truth): a frame or delta line of a text file may carry
// "marks": [{"cells": [[y, x], ...], "style": "red"}, {"poly": [[y, x],
// ...], "style": "cyan"}] (cells highlighted, a closed outline through cell
// centres), "hold" (ticks of the player) or "hold_ms", and "fade" (ticks) or
// "fade_ms" (its marks fade out over that after the frame ends). They belong
// to that frame only: a delta does not inherit them. A defaults line
// {"defaults": {"hold": 3, "fade_ms": 500}} gives hold and fade to the frames
// after it that name none, until the next defaults line ({} resets); it is
// neither a frame nor a skipped line. marks.ts plays them.
//
// Labels (lib/draw's Label, Labels and LabelGrid): a frame or delta line,
// of a text or a heat file, may carry "labels": [{"cells": [[y, x,
// "text"], ...], "style": "red"}], groups of text on cells, one style per
// group (left out: the view's own colour), drawn in order, later groups on
// top. Like marks they belong to that frame only and do not fade. A heat
// line's labels are the only frame option read there (its marks and timing
// are ignored for now).
//
// Lines that do not fit are skipped; a file is the kind its first fitting
// line says (a heat file: its first line).
import { color256, parseAnsi, type Style } from "./ansi";
import { parseEnc, parseHeatHeader, type HeatHeader } from "./heat";

/** A palette: the style per character (a single code point). */
export type Palette = Record<string, Style>;
/** The glyphs a palette value may name, drawn by the pixel view (lib/draw Palette). */
export const GLYPHS = ["block", "square", "dot", "circle", "ring", "cross", "plus", "diamond", "arrow-up", "arrow-down", "arrow-left", "arrow-right"] as const;
export type Glyph = (typeof GLYPHS)[number];
/** A delta segment: text as is, or [count, "c"], one character repeated. */
export type Segment = string | [number, string];
/**
 * A frame's mark: cells highlighted, or a closed polygon through cell
 * centres. pts: flat [y0, x0, y1, x1, ...] (may lie outside the grid: the
 * viewer clips). color: a CSS colour, null when the style names none (the
 * viewer's accent).
 */
export interface Mark { kind: "cells" | "poly"; pts: number[]; color: string | null }
/**
 * A frame's labels of one style: text on cells. pts: flat [y0, x0, y1, x1,
 * ...] (may lie outside the grid: the viewer clips), texts: one per cell.
 * color: a CSS colour, null when the style names none (the view's own).
 */
export interface LabelGroup { pts: number[]; texts: string[]; color: string | null }
/** A duration in the player's ticks (1000/fps ms each) or in ms. */
export type Timing = { ticks: number } | { ms: number };
/** A delta entry: [row, col, segment...]; col -1 is the whole row. */
export type DeltaEntry = [number, number, ...Segment[]];
/**
 * One frame line: a whole frame (rows), or a delta on the frame before it
 * (delta, h). n: the run's frame number (absent in old files).
 */
export interface Frame {
  label?: string; n?: number; rows?: string[]; delta?: DeltaEntry[]; h?: number;
  palette?: Palette; glyphs?: Record<string, Glyph>;
  /** Heat files: the header in force, and the cell encoding (a delta's: its whole frame's). */
  heat?: HeatHeader; enc?: string;
  /** Text files: the frame's own marks, and its hold and fade (its own, else the defaults line's). */
  marks?: Mark[]; hold?: Timing; fade?: Timing;
  /** The frame's own labels (text and heat files), drawn in order. */
  labels?: LabelGroup[];
}
/** The end line Close writes: frames drawn, written, dropped (thinned). */
export interface End { frames: number; written: number; dropped: number }
export interface Points { kind: "points"; series: { name: string; points: [number, number][] }[]; skipped: number }
export interface Frames {
  kind: "frames"; frames: Frame[]; skipped: number;
  /** The end line; absent when the run did not close the file. */
  end?: End;
  /** Characters in any frame, in order of first appearance (escapes not counted). */
  chars: string[];
  /** The largest frame: most rows, widest row (code points, escapes take no room; heat: cells). */
  width: number; height: number;
  /** A heat file: rows hold encoded numbers (heat.ts), shown in the pixel view only. */
  heat?: true;
}

// The 16 ANSI colour names, as the terminal views draw them (ansi.ts).
const ansiNames = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"];

/**
 * A palette value as a style: one of the 16 ANSI colour names (red,
 * bright_red; "bright red" and "brightRed" too), as the replay draws them;
 * a CSS colour name or hex; or dim / bold. null: not a colour.
 */
export function paletteStyle(v: unknown): Style | null {
  if (typeof v !== "string") return null;
  const t = v.trim();
  const key = t.toLowerCase().replace(/[^a-z]/g, "");
  if (key === "dim") return { dim: true };
  if (key === "bold") return { bold: true };
  const bright = key.startsWith("bright") ? 8 : 0;
  const i = ansiNames.indexOf(bright ? key.slice(6) : key);
  if (i >= 0) return { fg: color256(i + bright) };
  if (/^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(t)) return { fg: t };
  if (/^[a-z]+$/i.test(t)) return { fg: t.toLowerCase() }; // a CSS name; the browser ignores one it does not know
  return null;
}

/** A palette value split into its colour and glyph: "red arrow-up", "arrow-up", "red". */
export function paletteEntry(v: unknown): { style: Style; glyph?: Glyph } | null {
  if (typeof v !== "string") return null;
  const words = v.trim().split(/\s+/);
  const last = words[words.length - 1].toLowerCase();
  const glyph = (GLYPHS as readonly string[]).includes(last) ? (last as Glyph) : undefined;
  if (glyph) words.pop();
  if (words.length === 0) return glyph ? { style: {}, glyph } : null;
  const style = paletteStyle(words.join(" "));
  if (!style) return null;
  return glyph ? { style, glyph } : { style };
}

/** A palette line's map, resolved: single characters only, known colours only. */
export function parsePalette(m: unknown): Palette | undefined {
  return parsePaletteLine(m).palette;
}

/** A palette line's colours and glyphs, each undefined when empty. */
export function parsePaletteLine(m: unknown): { palette?: Palette; glyphs?: Record<string, Glyph> } {
  if (!m || typeof m !== "object" || Array.isArray(m)) return {};
  const palette: Palette = {};
  const glyphs: Record<string, Glyph> = {};
  for (const [ch, v] of Object.entries(m as Record<string, unknown>)) {
    const e = paletteEntry(v);
    if (!e || [...ch].length !== 1) continue;
    palette[ch] = e.style;
    if (e.glyph) glyphs[ch] = e.glyph;
  }
  return {
    palette: Object.keys(palette).length > 0 ? palette : undefined,
    glyphs: Object.keys(glyphs).length > 0 ? glyphs : undefined,
  };
}

const isInt = (v: unknown): v is number => typeof v === "number" && Number.isInteger(v);

/** A line's marks: malformed marks and points left out; undefined when none is left. */
export function parseMarks(v: unknown): Mark[] | undefined {
  if (!Array.isArray(v)) return undefined;
  const out: Mark[] = [];
  for (const m of v) {
    if (!m || typeof m !== "object" || Array.isArray(m)) continue;
    const o = m as Record<string, unknown>;
    const kind = Array.isArray(o.cells) ? "cells" : Array.isArray(o.poly) ? "poly" : null;
    if (!kind) continue;
    const pts: number[] = [];
    for (const p of o[kind] as unknown[]) {
      if (Array.isArray(p) && p.length === 2 && isInt(p[0]) && isInt(p[1])) pts.push(p[0], p[1]);
    }
    if (pts.length === 0) continue;
    out.push({ kind, pts, color: paletteStyle(o.style)?.fg ?? null });
  }
  return out.length > 0 ? out : undefined;
}

/** A line's labels: malformed groups and entries (and empty text) left out; undefined when none is left. */
export function parseLabels(v: unknown): LabelGroup[] | undefined {
  if (!Array.isArray(v)) return undefined;
  const out: LabelGroup[] = [];
  for (const g of v) {
    if (!g || typeof g !== "object" || Array.isArray(g)) continue;
    const o = g as Record<string, unknown>;
    if (!Array.isArray(o.cells)) continue;
    const pts: number[] = [], texts: string[] = [];
    for (const p of o.cells as unknown[]) {
      if (Array.isArray(p) && p.length === 3 && isInt(p[0]) && isInt(p[1]) && typeof p[2] === "string" && p[2] !== "") {
        pts.push(p[0], p[1]);
        texts.push(p[2]);
      }
    }
    if (texts.length === 0) continue;
    out.push({ pts, texts, color: paletteStyle(o.style)?.fg ?? null });
  }
  return out.length > 0 ? out : undefined;
}

/** A line's hold or fade: key in ticks or key_ms in ms (both: ms), a number at least 0; undefined when neither. */
export function parseTiming(r: Record<string, unknown>, key: "hold" | "fade"): Timing | undefined {
  const ok = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v) && v >= 0;
  const ms = r[key + "_ms"], ticks = r[key];
  if (ok(ms)) return { ms };
  if (ok(ticks)) return { ticks };
  return undefined;
}

/** A defaults line's hold and fade (anything else, or nothing usable: none). */
export function parseDefaults(v: unknown): { hold?: Timing; fade?: Timing } {
  if (!v || typeof v !== "object" || Array.isArray(v)) return {};
  const r = v as Record<string, unknown>;
  const out: { hold?: Timing; fade?: Timing } = {};
  const hold = parseTiming(r, "hold"), fade = parseTiming(r, "fade");
  if (hold) out.hold = hold;
  if (fade) out.fade = fade;
  return out;
}

/** A delta line's entries, checked (rows within h); null when any entry is malformed. */
function parseDelta(d: unknown, h: number): DeltaEntry[] | null {
  if (!Array.isArray(d)) return null;
  for (const e of d) {
    if (!Array.isArray(e) || e.length < 2 || !isInt(e[0]) || !isInt(e[1]) || e[0] < 0 || e[0] >= h || e[1] < -1) return null;
    for (let k = 2; k < e.length; k++) {
      const s = e[k];
      if (typeof s === "string") continue;
      if (!Array.isArray(s) || s.length !== 2 || !isInt(s[0]) || s[0] < 0 || typeof s[1] !== "string") return null;
    }
  }
  return d as DeltaEntry[];
}

/** The text a delta entry writes, decoded. */
export function entryText(e: DeltaEntry): string {
  let t = "";
  for (let k = 2; k < e.length; k++) {
    const s = e[k] as Segment;
    t += typeof s === "string" ? s : s[1].repeat(s[0]);
  }
  return t;
}

/** Code points in a decoded entry, without building its text. */
function entryLen(e: DeltaEntry): number {
  let n = 0;
  for (let k = 2; k < e.length; k++) {
    const s = e[k] as Segment;
    n += typeof s === "string" ? cpLen(s) : s[0] * cpLen(s[1]);
  }
  return n;
}

/** Code points in s (a surrogate pair counts once). */
export function cpLen(s: string): number {
  let n = s.length;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c >= 0xd800 && c < 0xdc00) { n--; i++; }
  }
  return n;
}

/** The characters of the frames in order of first appearance, collected fast (big files). */
class CharSet {
  readonly list: string[] = [];
  private bmp = new Uint8Array(65536);
  private astral = new Set<number>();
  add(s: string) {
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) {
        const cp = s.codePointAt(i)!;
        i++;
        if (!this.astral.has(cp)) { this.astral.add(cp); this.list.push(String.fromCodePoint(cp)); }
      } else if (!this.bmp[c]) {
        this.bmp[c] = 1;
        this.list.push(String.fromCharCode(c));
      }
    }
  }
}

export function parseData(text: string): Points | Frames | null {
  const series = new Map<string, [number, number][]>();
  const frames: Frame[] = [];
  let kind: "points" | "frames" | null = null;
  let skipped = 0;
  let pal: { palette?: Palette; glyphs?: Record<string, Glyph> } = {};
  let defaults: { hold?: Timing; fade?: Timing } = {};
  let end: End | undefined;
  const chars = new CharSet();
  let width = 0, height = 0;
  let h = -1; // rows of the frame before (-1: none yet, so a delta has nothing to change)
  // Heat files: the header in force and the last whole frame's encoding.
  let heat: HeatHeader | null = null;
  let enc: { s: string; k: number } | null = null;
  let first = true;
  const push = (f: Frame, n: number | undefined, r: Record<string, unknown>) => {
    if (n !== undefined) f.n = n;
    // The frame's labels (text and heat): its own, never the frame before's.
    const labels = parseLabels(r.labels);
    if (labels) f.labels = labels;
    if (!heat) {
      // A text frame's marks and timing: its own, never the frame before's.
      const marks = parseMarks(r.marks);
      const hold = parseTiming(r, "hold") ?? defaults.hold;
      const fade = parseTiming(r, "fade") ?? defaults.fade;
      if (marks) f.marks = marks;
      if (hold) f.hold = hold;
      if (fade) f.fade = fade;
    }
    if (heat) {
      f.heat = heat;
      f.enc = enc!.s;
    } else {
      if (pal.palette) f.palette = pal.palette;
      if (pal.glyphs) f.glyphs = pal.glyphs;
    }
    frames.push(f);
  };
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    let o: unknown;
    try { o = JSON.parse(t); } catch { skipped++; first = false; continue; }
    if (!o || typeof o !== "object" || Array.isArray(o)) { skipped++; first = false; continue; }
    const r = o as Record<string, unknown>;
    const n = isInt(r.n) ? r.n : undefined;
    const label = typeof r.label === "string" ? r.label : undefined;
    const header = "heat" in r && !("frame" in r) ? parseHeatHeader(r.heat) : null;
    if (first) {
      first = false;
      if (header) { heat = header; continue; }
    }
    if (heat) {
      // A heat file: headers, whole frames with an enc, deltas, the end line.
      if (header) { heat = header; continue; }
      if (("palette" in r || "defaults" in r) && !("frame" in r) && !("delta" in r)) continue; // ignored, not skipped
      const e = typeof r.enc === "string" ? parseEnc(r.enc) : null;
      if (Array.isArray(r.frame) && r.frame.every((x) => typeof x === "string") && e) {
        kind = "frames";
        enc = { s: r.enc as string, k: e.k };
        const rows = r.frame as string[];
        push({ label, rows }, n, r);
        h = rows.length;
        height = Math.max(height, h);
        for (const row of rows) width = Math.max(width, Math.floor(row.length / e.k));
      } else if (enc && isInt(r.h) && r.h >= 0 && parseDelta(r.delta, r.h)) {
        const delta = r.delta as DeltaEntry[];
        push({ label, delta, h: r.h }, n, r);
        h = r.h;
        height = Math.max(height, h);
        for (const d of delta) width = Math.max(width, Math.floor((Math.max(d[1], 0) + entryLen(d)) / enc.k));
      } else if (r.end && typeof r.end === "object" && !Array.isArray(r.end)) {
        const x = r.end as Record<string, unknown>;
        end = isInt(x.frames) && isInt(x.written) && isInt(x.dropped) ? { frames: x.frames, written: x.written, dropped: x.dropped } : { frames: 0, written: 0, dropped: 0 };
      } else {
        skipped++;
      }
      continue;
    }
    if (header) {
      skipped++; // a heat header after the first line: this is not a heat file
    } else if ("palette" in r && !("frame" in r)) {
      pal = parsePaletteLine(r.palette); // {} (or nothing usable) ends the colouring
    } else if ("defaults" in r && !("frame" in r) && !("delta" in r)) {
      defaults = parseDefaults(r.defaults); // {} (or nothing usable) resets
    } else if (r.end && typeof r.end === "object" && !Array.isArray(r.end)) {
      const e = r.end as Record<string, unknown>;
      // A chart's end line has no tally: closed, nothing more to say.
      end = isInt(e.frames) && isInt(e.written) && isInt(e.dropped) ? { frames: e.frames, written: e.written, dropped: e.dropped } : { frames: 0, written: 0, dropped: 0 };
    } else if (kind !== "frames" && typeof r.x === "number" && typeof r.y === "number") {
      kind = "points";
      const name = typeof r.series === "string" ? r.series : "";
      if (!series.has(name)) series.set(name, []);
      series.get(name)!.push([r.x, r.y]);
    } else if (kind !== "points" && Array.isArray(r.frame) && r.frame.every((x) => typeof x === "string")) {
      kind = "frames";
      const rows = r.frame as string[];
      push({ label, rows }, n, r);
      h = rows.length;
      height = Math.max(height, h);
      for (const row of rows) {
        const vis = row.includes("\x1b") ? row.replace(escapes, "") : row;
        chars.add(vis);
        width = Math.max(width, cpLen(vis));
      }
    } else if (kind === "frames" && h >= 0 && isInt(r.h) && r.h >= 0 && parseDelta(r.delta, r.h)) {
      const delta = r.delta as DeltaEntry[];
      push({ label, delta, h: r.h }, n, r);
      h = r.h;
      height = Math.max(height, h);
      for (const e of delta) {
        for (let k = 2; k < e.length; k++) {
          const s = e[k] as Segment;
          chars.add(typeof s === "string" ? s : s[1]);
        }
        width = Math.max(width, Math.max(e[1], 0) + entryLen(e));
      }
    } else {
      skipped++;
    }
  }
  if (kind === "points") return { kind, series: [...series].map(([name, points]) => ({ name, points })), skipped };
  if (kind === "frames") {
    const out: Frames = { kind, frames, skipped, chars: chars.list, width, height };
    if (end) out.end = end;
    if (heat) out.heat = true;
    return out;
  }
  return null;
}

/**
 * Whether text is a heat file: its first line a heat header. parseData is
 * null for one with no frames; this tells that apart from an unknown shape.
 */
export function isHeatFile(text: string): boolean {
  for (const line of text.split("\n", 64)) {
    const t = line.trim();
    if (!t) continue;
    try {
      const r = JSON.parse(t) as unknown;
      return !!r && typeof r === "object" && !Array.isArray(r) && "heat" in r && !("frame" in r) && parseHeatHeader((r as Record<string, unknown>).heat) !== null;
    } catch { return false; }
  }
  return false;
}

// eslint-disable-next-line no-control-regex
export const escapes = /\x1b(?:\[[0-9;?]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

/** A row's width on screen: escape sequences take no room. */
export function rowWidth(row: string): number {
  return [...row.replace(escapes, "")].length;
}

/** Whether a frame needs colour at all (escapes in a row, or a palette). */
export function coloured(f: Frame): boolean {
  return !!f.palette || !!f.rows?.some((r) => r.includes("\x1b"));
}

const plain = (s: Style) => !s.fg && !s.bg && !s.bold && !s.dim && !s.italic && !s.underline;

/**
 * A row as styled runs: its own ANSI codes first; cells they leave plain
 * take the palette's style for their character. Neighbours with the same
 * style are merged.
 */
export function styleRow(row: string, palette?: Palette): { text: string; style: Style }[] {
  const out: { text: string; style: Style }[] = [];
  const push = (text: string, style: Style) => {
    const last = out[out.length - 1];
    if (last && last.style === style) last.text += text;
    else out.push({ text, style });
  };
  for (const seg of parseAnsi(row).segments) {
    if (!palette || !plain(seg.style)) { push(seg.text, seg.style); continue; }
    for (const ch of seg.text) push(ch, palette[ch] ?? seg.style);
  }
  return out;
}

// Data files bigger than this are not loaded for their tab ([open ↗] still
// opens them): a browser tab parses them whole.
// lib/draw keeps a frames file under 32 MiB (thinning), plus its end line.
export const DRAW_MAX = 33 << 20;

/** A series' points sorted by x, with the bounds of x and y (loops: no spread, so no stack limit on big files). */
export function sortedSeries(points: [number, number][]): { pts: [number, number][]; x0: number; x1: number; y0: number; y1: number } {
  const pts = [...points].sort((a, b) => a[0] - b[0]);
  let x0 = Infinity, x1 = -Infinity, y0 = Infinity, y1 = -Infinity;
  for (const [x, y] of pts) {
    if (x < x0) x0 = x;
    if (x > x1) x1 = x;
    if (y < y0) y0 = y;
    if (y > y1) y1 = y;
  }
  return { pts, x0, x1, y0, y1 };
}

/**
 * Points sorted by x, thinned for a line drawn `buckets` columns wide:
 * per column the first, lowest, highest and last point, in x order, so
 * the line keeps every peak and dip it would show at full detail. Short
 * series come back as they are.
 */
export function thinLine(pts: [number, number][], x0: number, x1: number, buckets: number): [number, number][] {
  if (pts.length <= buckets * 4 || buckets < 1) return pts;
  const out: [number, number][] = [];
  const span = x1 - x0 || 1;
  let i = 0;
  while (i < pts.length) {
    const b = Math.min(buckets - 1, Math.floor(((pts[i][0] - x0) / span) * buckets));
    let j = i, lo = i, hi = i;
    while (j < pts.length && Math.min(buckets - 1, Math.floor(((pts[j][0] - x0) / span) * buckets)) === b) {
      if (pts[j][1] < pts[lo][1]) lo = j;
      if (pts[j][1] > pts[hi][1]) hi = j;
      j++;
    }
    for (const k of [...new Set([i, lo, hi, j - 1])].sort((a, c) => a - c)) out.push(pts[k]);
    i = j;
  }
  return out;
}

/** Of points sorted by x (at least one), the one whose x is nearest to x (binary search). */
export function nearestX(pts: [number, number][], x: number): [number, number] {
  let lo = 0, hi = pts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (pts[mid][0] < x) lo = mid + 1;
    else hi = mid;
  }
  return lo > 0 && Math.abs(pts[lo - 1][0] - x) <= Math.abs(pts[lo][0] - x) ? pts[lo - 1] : pts[lo];
}

/** Nice axis bounds and ticks for a range. */
export function ticks(lo: number, hi: number, n = 5): number[] {
  if (lo === hi) { lo -= 1; hi += 1; }
  const raw = (hi - lo) / n;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
  // From the step at or below lo to the step at or above hi, so the data
  // never runs past the last labelled line.
  const out: number[] = [];
  for (let v = Math.floor(lo / step + 1e-9) * step; ; v += step) {
    out.push(Number(v.toPrecision(12)));
    if (v >= hi - step * 1e-9) break;
  }
  return out;
}
