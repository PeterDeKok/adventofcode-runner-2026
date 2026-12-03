// Drawing a frame's marks (marks.ts) over the text and pixel views: a
// highlight fills its cells with the colour at 40% and outlines each in
// full colour (1 px); a poly is a closed line through cell centres. A
// layer's alpha multiplies both. Only what is in sight is drawn, clipped
// to the grid. The views draw marks on a canvas of their own over the
// frame's, so a fade repaints the marks only; an export draws them over
// the frame in the same canvas.
import type { MarkLayer } from "./marks";
import { resolve } from "./pixelview";
import { visibleCells, type Cells, type Size, type View } from "./viewport";

/** A mark whose style names no colour the browser knows: the dashboard's accent (--gold). */
export const MARK_ACCENT = "#ffff66";
/** A highlight's fill, as a share of its colour's alpha. */
const FILL = 0.4;

const colourOf = (c: string | null): string => (c && resolve(c) ? c : MARK_ACCENT);

/** Draws the layers into ctx (not cleared) for a grid of g's cells at view; dpr: device pixels per CSS pixel. */
export function drawMarks(ctx: CanvasRenderingContext2D, layers: readonly MarkLayer[], view: View, content: Size, box: Size, g: Cells, dpr: number) {
  if (layers.length === 0) return;
  const { c0, c1, r0, r1 } = visibleCells(view, content, box, g);
  if (c1 <= c0 || r1 <= r0) return;
  const S = view.scale * dpr, X = view.x * dpr, Y = view.y * dpr;
  const cw = g.cell.w * S, ch = g.cell.h * S;
  const px = Math.max(1, Math.round(dpr));
  ctx.save();
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.beginPath();
  ctx.rect(X, Y, content.w * cw, content.h * ch);
  ctx.clip();
  ctx.lineJoin = "round";
  for (const l of layers) {
    for (const m of l.marks) {
      const colour = colourOf(m.color);
      ctx.fillStyle = colour;
      ctx.strokeStyle = colour;
      const p = m.pts;
      if (m.kind === "cells") {
        const fill = new Path2D(), line = new Path2D();
        let any = false;
        for (let k = 0; k < p.length; k += 2) {
          const r = p[k], c = p[k + 1];
          if (r < r0 || r >= r1 || c < c0 || c >= c1) continue; // out of sight or off the grid
          const x = Math.round(X + c * cw), y = Math.round(Y + r * ch);
          const w = Math.round(X + (c + 1) * cw) - x, h = Math.round(Y + (r + 1) * ch) - y;
          fill.rect(x, y, w, h);
          line.rect(x + px / 2, y + px / 2, Math.max(0, w - px), Math.max(0, h - px));
          any = true;
        }
        if (!any) continue;
        ctx.globalAlpha = FILL * l.alpha;
        ctx.fill(fill);
        ctx.globalAlpha = l.alpha;
        ctx.lineWidth = px;
        ctx.stroke(line);
      } else {
        if (p.length < 4) continue; // one vertex: no outline
        const path = new Path2D();
        for (let k = 0; k < p.length; k += 2) {
          const x = X + (p[k + 1] + 0.5) * cw, y = Y + (p[k] + 0.5) * ch;
          if (k === 0) path.moveTo(x, y); else path.lineTo(x, y);
        }
        path.closePath();
        ctx.globalAlpha = l.alpha;
        ctx.lineWidth = Math.max(1.5 * dpr, Math.min(cw, ch) / 6);
        ctx.stroke(path);
      }
    }
  }
  ctx.restore();
}

/** The marks on a canvas of their own (sized to box, cleared): the views' overlay. */
export function paintMarks(canvas: HTMLCanvasElement, layers: readonly MarkLayer[], view: View, content: Size, box: Size, g: Cells, dpr = window.devicePixelRatio || 1) {
  const W = Math.max(1, Math.round(box.w * dpr)), H = Math.max(1, Math.round(box.h * dpr));
  if (canvas.width !== W) canvas.width = W;
  if (canvas.height !== H) canvas.height = H;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, W, H);
  drawMarks(ctx, layers, view, content, box, g, dpr);
}

/** The marks over an export's frame (exportdraw.ts): the same canvas, one device pixel per pixel. */
export function drawMarksExport(canvas: HTMLCanvasElement, layers: readonly MarkLayer[], view: View, content: Size, box: Size, g: Cells) {
  const ctx = canvas.getContext("2d");
  if (ctx) drawMarks(ctx, layers, view, content, box, g, 1);
}
