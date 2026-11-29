// Zoom and pan for grid-like views (item 34): the pixel and heat views, the
// draw tab's text frames and the replay screen. Content is measured in
// cells; a grid says how big a cell is at 1:1 (one pixel square for the
// pixel views, a character's box for text) and how far fit may enlarge. A
// view is the scale (1: actual size) and where the content's top left
// corner sits in the box. Pure maths here; zoompan.tsx wires it to the
// mouse and keys.

export interface Size { w: number; h: number }
/** fit: follows the box and the content (fit to the box, centred) until the user zooms or pans. */
export interface View { scale: number; x: number; y: number; fit: boolean }
/**
 * A grid's cells: a cell's size in pixels at 1:1, and the largest scale
 * fitting may pick (Infinity: fill the box; 1: never enlarge, as text that
 * already fits stays at its own size). corner: fit puts the content at the
 * top left rather than centring it (text reads from there).
 */
export interface Cells { cell: Size; fitMax: number; corner?: boolean }

/** The pixel views: a cell is a pixel at 1:1, and fit fills the box. */
export const PIXELS: Cells = { cell: { w: 1, h: 1 }, fitMax: Infinity };

/** The largest scale: the cell's smaller side this many pixels. */
export const MAX_SCALE = 96;
/** Pixels of content that stay in the box however far it is panned. */
const KEEP = 48;

/** The content's size in pixels at 1:1. */
export function extent(content: Size, g: Cells = PIXELS): Size {
  return { w: content.w * g.cell.w, h: content.h * g.cell.h };
}

/** The scale that fills the box with the content, uncapped (1 when either is empty). */
function fillScale(content: Size, box: Size, g: Cells): number {
  const e = extent(content, g);
  if (e.w <= 0 || e.h <= 0 || box.w <= 0 || box.h <= 0) return 1;
  return Math.min(box.w / e.w, box.h / e.h);
}

/** The scale that fits content into the box: as large as fits, up to the grid's fitMax. */
export function fitScale(content: Size, box: Size, g: Cells = PIXELS): number {
  return Math.min(g.fitMax, fillScale(content, box, g));
}

/** The smallest scale: half of filling the box or of 1:1, whichever is smaller. */
export function minScale(content: Size, box: Size, g: Cells = PIXELS): number {
  return Math.min(fillScale(content, box, g), 1) / 2;
}

/** The largest scale: a cell's smaller side MAX_SCALE pixels. */
export function maxScale(g: Cells = PIXELS): number {
  return MAX_SCALE / Math.max(1e-9, Math.min(g.cell.w, g.cell.h));
}

/** Content fitted into the box, centred (or at the top left: corner). */
export function fitView(content: Size, box: Size, g: Cells = PIXELS): View {
  const scale = fitScale(content, box, g);
  if (g.corner) return { scale, x: 0, y: 0, fit: true };
  const e = extent(content, g);
  return { scale, x: (box.w - e.w * scale) / 2, y: (box.h - e.h * scale) / 2, fit: true };
}

/** Keeps some content in the box: it cannot be panned out of sight. */
export function clampView(v: View, content: Size, box: Size, g: Cells = PIXELS): View {
  const e = extent(content, g);
  const cw = e.w * v.scale, ch = e.h * v.scale;
  const kx = Math.min(KEEP, cw, box.w), ky = Math.min(KEEP, ch, box.h);
  const x = Math.min(box.w - kx, Math.max(kx - cw, v.x));
  const y = Math.min(box.h - ky, Math.max(ky - ch, v.y));
  return x === v.x && y === v.y ? v : { ...v, x, y };
}

/** Zoomed to scale (clamped), keeping the content point under (px, py) where it is. */
export function zoomTo(v: View, scale: number, px: number, py: number, content: Size, box: Size, g: Cells = PIXELS): View {
  const s = Math.min(maxScale(g), Math.max(minScale(content, box, g), scale));
  const k = s / v.scale;
  return clampView({ scale: s, x: px - (px - v.x) * k, y: py - (py - v.y) * k, fit: false }, content, box, g);
}

/** Zoomed by a factor around (px, py): the mouse wheel. */
export function zoomAt(v: View, factor: number, px: number, py: number, content: Size, box: Size, g: Cells = PIXELS): View {
  return zoomTo(v, v.scale * factor, px, py, content, box, g);
}

/**
 * Where the keys and buttons zoom around: the middle of the content in
 * sight (the box's centre when the content covers it), so a grid fitted
 * into a corner zooms into itself, not into the empty part of the box.
 */
export function focusPoint(v: View, content: Size, box: Size, g: Cells = PIXELS): [number, number] {
  const e = extent(content, g);
  const x0 = Math.max(0, v.x), x1 = Math.min(box.w, v.x + e.w * v.scale);
  const y0 = Math.max(0, v.y), y1 = Math.min(box.h, v.y + e.h * v.scale);
  return [x1 > x0 ? (x0 + x1) / 2 : box.w / 2, y1 > y0 ? (y0 + y1) / 2 : box.h / 2];
}

/** Zoomed by a factor around the focus point: the keys and buttons. */
export function zoomKey(v: View, factor: number, content: Size, box: Size, g: Cells = PIXELS): View {
  const [x, y] = focusPoint(v, content, box, g);
  return zoomAt(v, factor, x, y, content, box, g);
}

/** 1:1 (actual size: a cell its 1:1 size) around the focus point. */
export function actualView(v: View, content: Size, box: Size, g: Cells = PIXELS): View {
  const [x, y] = focusPoint(v, content, box, g);
  return zoomTo(v, 1, x, y, content, box, g);
}

/** Moved by (dx, dy) pixels: dragging. */
export function panBy(v: View, dx: number, dy: number, content: Size, box: Size, g: Cells = PIXELS): View {
  return clampView({ ...v, x: v.x + dx, y: v.y + dy, fit: false }, content, box, g);
}

/** The cells in sight: columns c0..c1 and rows r0..r1 (ends exclusive), within the content. */
export function visibleCells(v: View, content: Size, box: Size, g: Cells = PIXELS): { c0: number; c1: number; r0: number; r1: number } {
  const sw = v.scale * g.cell.w, sh = v.scale * g.cell.h;
  const c0 = Math.max(0, Math.floor(-v.x / sw));
  const r0 = Math.max(0, Math.floor(-v.y / sh));
  const c1 = Math.min(content.w, Math.ceil((box.w - v.x) / sw));
  const r1 = Math.min(content.h, Math.ceil((box.h - v.y) / sh));
  return { c0, c1: Math.max(c0, c1), r0, r1: Math.max(r0, r1) };
}

/** The cell under a point of the box, or null outside the content. */
export function cellAt(v: View, px: number, py: number, content: Size, g: Cells = PIXELS): { r: number; c: number } | null {
  const c = Math.floor((px - v.x) / (v.scale * g.cell.w));
  const r = Math.floor((py - v.y) / (v.scale * g.cell.h));
  return r >= 0 && c >= 0 && r < content.h && c < content.w ? { r, c } : null;
}

/**
 * Whether the content's shape changed enough that a zoomed or panned view
 * no longer means anything (either side grew or shrank by half or more):
 * stepping through frames of about one size keeps the view.
 */
export function shapeChanged(was: Size, now: Size): boolean {
  const off = (a: number, b: number) => Math.max(a, b) / Math.max(1, Math.min(a, b)) >= 1.5;
  return off(was.w, now.w) || off(was.h, now.h);
}

/** A wheel event's zoom factor (deltaMode 1: lines, 2: pages). */
export function wheelFactor(deltaY: number, deltaMode: number): number {
  const px = deltaY * (deltaMode === 1 ? 16 : deltaMode === 2 ? 400 : 1);
  return Math.exp(-Math.max(-300, Math.min(300, px)) * 0.002);
}
