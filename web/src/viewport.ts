// Zoom and pan for grid-like views (item 34): the pixel view now, the
// draw tab's text frames and the replay screen later. Content is measured
// in its own units (cells for the pixel view); a view is the scale (screen
// pixels per unit) and where the content's top left corner sits in the
// box. Pure maths here; zoompan.tsx wires it to the mouse and keys.

export interface Size { w: number; h: number }
/** fit: follows the box and the content (fit to the box, centred) until the user zooms or pans. */
export interface View { scale: number; x: number; y: number; fit: boolean }

/** The largest scale: a unit this many pixels wide. */
export const MAX_SCALE = 96;
/** Pixels of content that stay in the box however far it is panned. */
const KEEP = 48;

/** The scale that fits content into the box (1 when either is empty). */
export function fitScale(content: Size, box: Size): number {
  if (content.w <= 0 || content.h <= 0 || box.w <= 0 || box.h <= 0) return 1;
  return Math.min(box.w / content.w, box.h / content.h);
}

/** The smallest scale: half the fit or of 1:1, whichever is smaller. */
export function minScale(content: Size, box: Size): number {
  return Math.min(fitScale(content, box), 1) / 2;
}

/** Content fitted into the box, centred. */
export function fitView(content: Size, box: Size): View {
  const scale = fitScale(content, box);
  return { scale, x: (box.w - content.w * scale) / 2, y: (box.h - content.h * scale) / 2, fit: true };
}

/** Keeps some content in the box: it cannot be panned out of sight. */
export function clampView(v: View, content: Size, box: Size): View {
  const cw = content.w * v.scale, ch = content.h * v.scale;
  const kx = Math.min(KEEP, cw, box.w), ky = Math.min(KEEP, ch, box.h);
  const x = Math.min(box.w - kx, Math.max(kx - cw, v.x));
  const y = Math.min(box.h - ky, Math.max(ky - ch, v.y));
  return x === v.x && y === v.y ? v : { ...v, x, y };
}

/** Zoomed to scale (clamped), keeping the content point under (px, py) where it is. */
export function zoomTo(v: View, scale: number, px: number, py: number, content: Size, box: Size): View {
  const s = Math.min(MAX_SCALE, Math.max(minScale(content, box), scale));
  const k = s / v.scale;
  return clampView({ scale: s, x: px - (px - v.x) * k, y: py - (py - v.y) * k, fit: false }, content, box);
}

/** Zoomed by a factor around (px, py): the mouse wheel. */
export function zoomAt(v: View, factor: number, px: number, py: number, content: Size, box: Size): View {
  return zoomTo(v, v.scale * factor, px, py, content, box);
}

/** 1:1 (one pixel per unit) around the box's centre. */
export function actualView(v: View, content: Size, box: Size): View {
  return zoomTo(v, 1, box.w / 2, box.h / 2, content, box);
}

/** Moved by (dx, dy) pixels: dragging. */
export function panBy(v: View, dx: number, dy: number, content: Size, box: Size): View {
  return clampView({ ...v, x: v.x + dx, y: v.y + dy, fit: false }, content, box);
}

/** The units in sight: columns c0..c1 and rows r0..r1 (ends exclusive), within the content. */
export function visibleCells(v: View, content: Size, box: Size): { c0: number; c1: number; r0: number; r1: number } {
  const c0 = Math.max(0, Math.floor(-v.x / v.scale));
  const r0 = Math.max(0, Math.floor(-v.y / v.scale));
  const c1 = Math.min(content.w, Math.ceil((box.w - v.x) / v.scale));
  const r1 = Math.min(content.h, Math.ceil((box.h - v.y) / v.scale));
  return { c0, c1: Math.max(c0, c1), r0, r1: Math.max(r0, r1) };
}

/** A wheel event's zoom factor (deltaMode 1: lines, 2: pages). */
export function wheelFactor(deltaY: number, deltaMode: number): number {
  const px = deltaY * (deltaMode === 1 ? 16 : deltaMode === 2 ? 400 : 1);
  return Math.exp(-Math.max(-300, Math.min(300, px)) * 0.002);
}
