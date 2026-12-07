// A drawing box's height, as pure functions (zoompan.tsx's ResizeHandle
// and useBoxHeight wire them up). Every view works out an automatic height
// (as tall as its content asks, within reason); the handle under the box
// lets the user pick another, remembered per drawing name. Whatever is
// picked, the box stays between the view's minimum and the most a drawing
// may be tall (drawHeight), so it never outgrows the window.
import type { Size } from "./viewport";

/** h within [min, max]; max wins when they cross (a window too small for the minimum). */
export function clampHeight(h: number, min: number, max: number): number {
  return Math.round(Math.min(max, Math.max(min, h)));
}

/** The box's height: the chosen one (null: none) within [min, max], else the automatic one. */
export function boxHeight(auto: number, chosen: number | null, min: number, max: number): number {
  return chosen === null ? auto : clampHeight(chosen, min, max);
}

/** The pixel and heat boxes' least height. */
export const PIXEL_MIN = 160;

/** The pixel and heat views' automatic height: as tall as the drawing's shape asks at the box's width, within [PIXEL_MIN, max]; 240 until the box is measured. */
export function shapeHeight(boxW: number, content: Size, max: number): number {
  return boxW > 0 ? Math.round(Math.min(max, Math.max(PIXEL_MIN, (boxW * content.h) / content.w))) : 240;
}

/** Pixels an arrow key moves the handle; with shift, four times as far. */
export const HEIGHT_STEP = 24;

/** The height after a key on the handle (ArrowUp shrinks, ArrowDown grows); null: not a resizing key. */
export function stepHeight(h: number, key: string, shift: boolean, min: number, max: number): number | null {
  const d = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
  if (!d) return null;
  return clampHeight(h + d * HEIGHT_STEP * (shift ? 4 : 1), min, max);
}

const HEIGHT_KEY = "aoc.draw.height.";

/** The box height picked for a drawing (by its file name) before; null: none, or no storage. */
export function loadHeight(name: string): number | null {
  try {
    const v = Number(localStorage.getItem(HEIGHT_KEY + name) ?? "");
    return Number.isFinite(v) && v > 0 ? Math.round(v) : null;
  } catch {
    return null;
  }
}

/** Remembers a drawing's box height; null forgets it (back to automatic). */
export function saveHeight(name: string, h: number | null) {
  try {
    if (h === null) localStorage.removeItem(HEIGHT_KEY + name);
    else localStorage.setItem(HEIGHT_KEY + name, String(Math.round(h)));
  } catch { /* this tab remembers */ }
}
