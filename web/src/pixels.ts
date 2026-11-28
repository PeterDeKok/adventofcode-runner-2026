// The pixel view's colours and shapes, as pure functions (pixelview.tsx
// draws them). A cell's colour: its row's escape colour (Paint), else the
// palette's, else an automatic one per character; space and '.' are
// background unless the palette colours them. How a cell is drawn depends
// on its size on screen: colour only, a shape, or the character itself.
import type { Style } from "./ansi";
import type { Row } from "./framemodel";
import type { Glyph, Palette } from "./viz";

/** Characters that are background unless the palette says otherwise. */
export const isBackground = (ch: string) => ch === " " || ch === ".";

// Categorical colours validated for the dark surface (the dataviz reference
// palette, dark steps; files.tsx draws chart series in the same order).
const CATEGORICAL = ["#3987e5", "#d95926", "#199e70", "#c98500", "#d55181", "#0ca30c", "#9085e9", "#e66767"];

/**
 * Automatic colours by character index: the categorical colours in order of
 * first appearance, then hues a golden angle apart, so every character
 * gets its own. null for the background characters.
 */
export function autoColours(chars: readonly string[]): (string | null)[] {
  let k = 0;
  return chars.map((ch) => {
    if (isBackground(ch)) return null;
    const i = k++;
    if (i < CATEGORICAL.length) return CATEGORICAL[i];
    const hue = Math.round(((i - CATEGORICAL.length) * 137.508 + 20) % 360);
    return `hsl(${hue}, 62%, ${i % 2 ? 66 : 56}%)`;
  });
}

export type Level = "colour" | "shape" | "char";

/** Cells under 6 pixels: colour only; under 14: a shape; bigger: the character. */
export function levelFor(cellPx: number): Level {
  return cellPx < 6 ? "colour" : cellPx < 14 ? "shape" : "char";
}

/** The shape a character gets when the palette names none: a block for walls, a circle for round things, else a dot. */
export function autoShape(ch: string): Glyph {
  if (ch === "#" || ch === "█" || ch === "▓") return "block";
  if (ch === "O" || ch === "o" || ch === "@" || ch === "0") return "circle";
  return "dot";
}

/** A colour as [r, g, b, a] (0..255) from hex, rgb() or rgba(); null for anything else (names: the browser resolves them). */
export function parseRgb(css: string): [number, number, number, number] | null {
  const t = css.trim().toLowerCase();
  let m = /^#([0-9a-f]{3,4})$/.exec(t);
  if (m) {
    const d = [...m[1]].map((c) => parseInt(c + c, 16));
    return [d[0], d[1], d[2], d[3] ?? 255];
  }
  m = /^#([0-9a-f]{6})([0-9a-f]{2})?$/.exec(t);
  if (m) {
    const v = parseInt(m[1], 16);
    return [(v >> 16) & 255, (v >> 8) & 255, v & 255, m[2] ? parseInt(m[2], 16) : 255];
  }
  m = /^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)\s*(?:,\s*([\d.]+)\s*)?\)$/.exec(t);
  if (m) return [+m[1], +m[2], +m[3], m[4] === undefined ? 255 : Math.round(+m[4] * 255)].map((x) => Math.max(0, Math.min(255, Math.round(x)))) as [number, number, number, number];
  return null;
}

/** [r, g, b, a] as one pixel of an ImageData's Uint32Array view (little-endian: ABGR). */
export function pack(c: readonly number[]): number {
  return ((c[3] << 24) | (c[2] << 16) | (c[1] << 8) | c[0]) >>> 0;
}

/** Text that reads on a background of this colour: dark on light colours, light on dark. */
export function contrast(c: readonly number[]): string {
  const lum = (0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]) / 255;
  return lum > 0.5 ? "#0f0f23" : "#ffffff";
}

/** How the cells of one character (or one escape style) are drawn. */
export interface Look {
  /** CSS colour; null: background (nothing drawn but, when big, the character dimly). */
  css: string | null;
  /** The same as an ImageData pixel (0: transparent). */
  px: number;
  /** The colour as [r, g, b, a]; for the character's contrast. */
  rgb: readonly number[];
  glyph?: Glyph;
  bold?: boolean;
}

export type Resolve = (css: string) => [number, number, number, number] | null;

const DIM = 0.6; // as the text views' opacity for dim

/** A look from a colour (or none) and a style's dim/bold. */
function look(colour: string | null, st: Style | undefined, resolve: Resolve, fallback: string): Look {
  if (colour === null) return { css: null, px: 0, rgb: [0, 0, 0, 0] };
  const rgb = resolve(colour) ?? resolve(fallback) ?? [204, 204, 204, 255];
  const a = Math.round(rgb[3] * (st?.dim ? DIM : 1));
  const c = [rgb[0], rgb[1], rgb[2], a];
  return { css: `rgba(${c[0]}, ${c[1]}, ${c[2]}, ${(a / 255).toFixed(3)})`, px: pack(c), rgb: c, bold: st?.bold };
}

/**
 * The look of each character (by index into chars) under a palette: the
 * palette's colour (a palette entry without one, like "dim", keeps the
 * automatic colour, or the text colour for a background character), else
 * the automatic colour; the palette's glyph when it names one.
 */
export function charLooks(chars: readonly string[], auto: readonly (string | null)[], palette: Palette | undefined, glyphs: Record<string, Glyph> | undefined, resolve: Resolve, text: string): Look[] {
  return chars.map((ch, i) => {
    const st = palette?.[ch];
    const a = auto[i] ?? null;
    const l = st ? look(st.fg ?? a ?? text, st, resolve, a ?? text) : look(a, undefined, resolve, text);
    const g = glyphs?.[ch];
    return g ? { ...l, glyph: g } : l;
  });
}

/** The look of a cell its row's escapes coloured: their colour (else the background colour they set), dim and bold. */
export function escLook(st: Style, plain: Look, resolve: Resolve, text: string): Look {
  const colour = st.fg ?? st.bg;
  if (!colour) return st.dim || st.bold ? look(plain.css ?? text, st, resolve, text) : plain;
  return look(colour, st, resolve, plain.css ?? text);
}

/**
 * Character indexes of rows' cells, for colour lookups by index; cached per
 * row (rows are never changed, see framemodel.ts). Characters it has not
 * seen (the parse collects all, but escapes can hide some) are added.
 */
export class CharIndex {
  readonly chars: string[];
  private bmp = new Int32Array(65536).fill(-1);
  private astral = new Map<number, number>();
  private cache = new WeakMap<Row, Uint16Array>();

  constructor(chars: readonly string[]) {
    this.chars = [];
    for (const ch of chars) this.index(ch.codePointAt(0)!);
  }

  /** The index of a code point, added when new. */
  index(cp: number): number {
    if (cp < 65536) {
      const i = this.bmp[cp];
      if (i >= 0) return i;
      this.chars.push(String.fromCharCode(cp));
      return (this.bmp[cp] = this.chars.length - 1);
    }
    let i = this.astral.get(cp);
    if (i === undefined) {
      this.chars.push(String.fromCodePoint(cp));
      i = this.chars.length - 1;
      this.astral.set(cp, i);
    }
    return i;
  }

  /** A row's character indexes, one per cell. */
  of(row: Row): Uint16Array {
    let ci = this.cache.get(row);
    if (!ci) {
      const cp = row.cp;
      ci = new Uint16Array(cp.length);
      const bmp = this.bmp;
      for (let c = 0; c < cp.length; c++) {
        const v = cp[c];
        const i = v < 65536 ? bmp[v] : -1;
        ci[c] = i >= 0 ? i : this.index(v);
      }
      this.cache.set(row, ci);
    }
    return ci;
  }
}

/** Cells per character index in a frame (escape-coloured cells counted by their character). */
export function countChars(rows: readonly Row[], index: CharIndex): Uint32Array {
  const cis = rows.map((r) => index.of(r)); // first: indexing may add characters
  const counts = new Uint32Array(index.chars.length);
  for (const ci of cis) for (let c = 0; c < ci.length; c++) counts[ci[c]]++;
  return counts;
}

/** The draw tab's two views of a frame. */
export type DrawMode = "text" | "pixels";

/** Pixels for a drawing whose largest frame is wider than 200 or taller than 100 cells, else text. */
export function autoMode(d: { width: number; height: number }): DrawMode {
  return d.width > 200 || d.height > 100 ? "pixels" : "text";
}

const MODE_KEY = "aoc.draw.view.";

/** The view picked for a drawing (by its file name) before; null: none, or no storage. */
export function loadMode(name: string): DrawMode | null {
  try {
    const v = localStorage.getItem(MODE_KEY + name);
    return v === "text" || v === "pixels" ? v : null;
  } catch {
    return null;
  }
}

export function saveMode(name: string, m: DrawMode) {
  try { localStorage.setItem(MODE_KEY + name, m); } catch { /* this tab remembers */ }
}
