// Data a run wrote to AOC_OUT as JSON lines, in one of two shapes:
//
//   points: {"x": 3, "y": 17, "series": "queue"}     one per line; series optional
//   frames: {"frame": ["#..", ".#."], "label": "step 3"}   label optional
//
// Frames may be coloured: rows can hold ANSI SGR colour codes, and a
// palette line {"palette": {"#": "green", "O": "#e06c75", ".": "dim"}}
// colours by character every frame after it, until the next palette line.
// A palette line is neither a frame nor a point, and not a skipped line.
//
// Lines that do not fit are skipped; a file is the kind its first fitting
// line says.
import { color256, parseAnsi, type Style } from "./ansi";

/** A palette: the style per character (a single code point). */
export type Palette = Record<string, Style>;
export interface Frame { label?: string; rows: string[]; palette?: Palette }
export interface Points { kind: "points"; series: { name: string; points: [number, number][] }[]; skipped: number }
export interface Frames { kind: "frames"; frames: Frame[]; skipped: number }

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

/** A palette line's map, resolved: single characters only, known colours only. */
export function parsePalette(m: unknown): Palette | undefined {
  if (!m || typeof m !== "object" || Array.isArray(m)) return undefined;
  const out: Palette = {};
  for (const [ch, v] of Object.entries(m as Record<string, unknown>)) {
    const st = paletteStyle(v);
    if (st && [...ch].length === 1) out[ch] = st;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

export function parseData(text: string): Points | Frames | null {
  const series = new Map<string, [number, number][]>();
  const frames: Frame[] = [];
  let kind: "points" | "frames" | null = null;
  let skipped = 0;
  let palette: Palette | undefined;
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    let o: unknown;
    try { o = JSON.parse(t); } catch { skipped++; continue; }
    if (!o || typeof o !== "object" || Array.isArray(o)) { skipped++; continue; }
    const r = o as Record<string, unknown>;
    if ("palette" in r && !("frame" in r)) {
      palette = parsePalette(r.palette); // {} (or nothing usable) ends the colouring
    } else if (kind !== "frames" && typeof r.x === "number" && typeof r.y === "number") {
      kind = "points";
      const name = typeof r.series === "string" ? r.series : "";
      if (!series.has(name)) series.set(name, []);
      series.get(name)!.push([r.x, r.y]);
    } else if (kind !== "points" && Array.isArray(r.frame) && r.frame.every((x) => typeof x === "string")) {
      kind = "frames";
      const f: Frame = { label: typeof r.label === "string" ? r.label : undefined, rows: r.frame as string[] };
      if (palette) f.palette = palette;
      frames.push(f);
    } else {
      skipped++;
    }
  }
  if (kind === "points") return { kind, series: [...series].map(([name, points]) => ({ name, points })), skipped };
  if (kind === "frames") return { kind, frames, skipped };
  return null;
}

// eslint-disable-next-line no-control-regex
const escapes = /\x1b(?:\[[0-9;?]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

/** A row's width on screen: escape sequences take no room. */
export function rowWidth(row: string): number {
  return [...row.replace(escapes, "")].length;
}

/** Whether a frame needs colour at all (escapes in a row, or a palette). */
export function coloured(f: Frame): boolean {
  return !!f.palette || f.rows.some((r) => r.includes("\x1b"));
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

/** A drawing: a frames file among a run's files, parsed. */
export interface Drawing { name: string; data: Frames }

// Data files bigger than this are not loaded for the draw tab (the files
// list can still draw them on request): a browser tab parses them whole.
const DRAW_MAX = 16 << 20;

/** The run's data files worth loading for the draw tab, in name order. */
export function drawCandidates(files: { name: string; size: number }[]): string[] {
  return files.filter((f) => /\.(jsonl|ndjson)$/i.test(f.name) && f.size <= DRAW_MAX).map((f) => f.name).sort();
}

/** Of the loaded data files, the frames files: one player each. Points files are charts, not drawings. */
export function drawings(texts: { name: string; text: string }[]): Drawing[] {
  const out: Drawing[] = [];
  for (const t of texts) {
    const d = parseData(t.text);
    if (d?.kind === "frames" && d.frames.length > 0) out.push({ name: t.name, data: d });
  }
  return out;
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
