// Text as a grid of cells, for the text views on a canvas (textview.tsx):
// the draw tab's text frames and the replay screen. Pure parts here: the
// two sources as one shape, the cells' runs of one style, and a cell's
// colour in the zoomed-out overview.
import type { Style } from "./ansi";
import { rowText, type Shown } from "./framemodel";
import type { Cell } from "./term";
import type { Cells } from "./viewport";

/** The dashboard's text size (.snippet), in CSS pixels: 1:1. */
export const FONT = 13;
/** A monospace character's box: 0.6em wide, lines 1.2em apart. */
export const TEXT: Cells = { cell: { w: FONT * 0.6, h: FONT * 1.2 }, fitMax: 1, corner: true };
/**
 * Square cells as tall as a line (item 31's squash), for a screen that does
 * not fit as text: a grid keeps its shape. Characters keep their size, centred.
 */
export const SQUARE_TEXT: Cells = { cell: { w: FONT * 1.2, h: FONT * 1.2 }, fitMax: 1, corner: true };

/** One line of a grid. */
export interface TextLine {
  /** The same object while the line is unchanged: the overview redraws only lines that changed. */
  readonly id: object;
  readonly length: number;
  cp(c: number): number;
  /** The cell's style; undefined (or one with nothing set): plain. */
  style(c: number): Style | undefined;
}

export interface TextGrid {
  readonly rows: number;
  line(r: number): TextLine | undefined;
  /** What the lines' styles depend on besides the lines (a frame's palette): a new key redraws every line. */
  readonly key: unknown;
  /** The grid as plain text. */
  text(): string;
}

// Lines by palette (its JSON: every frame line carries its own palette
// object, the same from frame to frame) and row.
const wrapped = new Map<string, WeakMap<object, TextLine>>();

/** A draw frame: a row's escapes colour it, its palette the cells they leave plain (as viz.ts styleRow). */
export function frameGrid(f: Shown): TextGrid {
  const pal = f.palette;
  let byCp: Map<number, Style> | undefined;
  if (pal) {
    byCp = new Map();
    for (const [ch, st] of Object.entries(pal)) {
      const cp = ch.codePointAt(0);
      if (cp !== undefined && ch.length === String.fromCodePoint(cp).length) byCp.set(cp, st);
    }
  }
  const key = pal ? JSON.stringify(pal) : "";
  let lines = wrapped.get(key);
  if (!lines) { lines = new WeakMap(); wrapped.set(key, lines); }
  const cache = lines;
  return {
    rows: f.rows.length,
    key,
    line(r) {
      const row = f.rows[r];
      if (!row) return undefined;
      let l = cache.get(row);
      if (!l) {
        const { cp, esc } = row;
        l = {
          id: row, length: cp.length,
          cp: (c) => cp[c],
          style: byCp ? (c) => esc?.[c] ?? byCp.get(cp[c]) : (c) => esc?.[c],
        };
        cache.set(row, l);
      }
      return l;
    },
    text: () => f.rows.map(rowText).join("\n"),
  };
}

/** The replay's screen (term.ts view()). */
export function screenGrid(lines: Cell[][]): TextGrid {
  return {
    rows: lines.length,
    key: null,
    line(r) {
      const cells = lines[r];
      if (!cells) return undefined;
      return { id: cells, length: cells.length, cp: (c) => cells[c].ch.codePointAt(0) ?? 32, style: (c) => cells[c].style };
    },
    text: () => lines.map((l) => l.map((c) => c.ch).join("").replace(/\s+$/, "")).join("\n"),
  };
}

/** Whether a style draws like plain text. */
export function plainStyle(st: Style | undefined): boolean {
  return !st || (!st.fg && !st.bg && !st.bold && !st.dim && !st.italic && !st.underline);
}

/** Characters as wide as two cells or more in a terminal: drawn on their own, centred, so a run keeps its columns. */
export function wide(cp: number): boolean {
  return cp >= 0x1100;
}

export interface Run { c0: number; c1: number; style: Style | undefined; text: string; single: boolean }

/** A line's cells c0..c1 (end exclusive) as runs of one style; a wide character is a run of its own. */
export function runsOf(line: TextLine, c0: number, c1: number): Run[] {
  const out: Run[] = [];
  const end = Math.min(c1, line.length);
  let cur: Run | null = null;
  for (let c = c0; c < end; c++) {
    const cp = line.cp(c);
    const st = line.style(c);
    const single = wide(cp);
    if (!cur || single || cur.single || cur.style !== st) {
      cur = { c0: c, c1: c + 1, style: st, text: String.fromCodePoint(cp), single };
      out.push(cur);
    } else {
      cur.c1 = c + 1;
      cur.text += String.fromCodePoint(cp);
    }
  }
  return out;
}

/**
 * A cell's colour in the overview, as [r, g, b, a]: its ink (the share of
 * the cell its character covers, 0..1) in its colour, over its background
 * when it has one. Dim ink is fainter.
 */
export function overviewRgba(ink: number, fg: readonly number[], bg: readonly number[] | null, dim: boolean): [number, number, number, number] {
  const a = Math.max(0, Math.min(1, ink)) * (dim ? 0.6 : 1) * (fg[3] / 255);
  if (bg) {
    const mix = (i: number) => Math.round(bg[i] * (1 - a) + fg[i] * a);
    return [mix(0), mix(1), mix(2), 255];
  }
  return [fg[0], fg[1], fg[2], Math.round(a * 255)];
}

/** A glyph's measured coverage of its cell as ink: about a block's for dense characters, faint for dots. */
export function inkOf(coverage: number): number {
  return Math.min(1, coverage / 0.35);
}
