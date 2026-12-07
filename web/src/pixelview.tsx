// The draw tab's pixel view: a frame on a canvas, one cell per character,
// for frames too big to read as text. Only the cells in sight are drawn:
// zoomed out, at one pixel per cell into an image that is then scaled;
// zoomed in, cell by cell, as colour, shape or character by cell size.
import { useLayoutEffect, useMemo, useRef } from "react";
import type { Style } from "./ansi";
import type { Row, Shown } from "./framemodel";
import { autoColours, autoShape, charLooks, contrast, countChars, escLook, levelFor, parseRgb, type CharIndex, type Look } from "./pixels";
import { ResizeHandle, useDrawHeight, useHeightChoice, useViewport, ZoomBar } from "./zoompan";
import { boxHeight, PIXEL_MIN, shapeHeight } from "./boxheight";
import { PIXELS, visibleCells, type Size, type View } from "./viewport";
import { inkBounds, type Rect } from "./exportmodel";
import type { Glyph } from "./viz";
import type { MarkLayer } from "./marks";
import { drawMarksExport, labelLook, paintMarks } from "./markdraw";

const TEXT = "#cccccc"; // --text: a palette entry with no colour of its own
const DIMMED = "#55556a"; // --dim: background characters, when big enough to show

const resolved = new Map<string, [number, number, number, number] | null>();
let probe: CanvasRenderingContext2D | null = null;

/** A CSS colour as [r, g, b, a]: hex and rgb() parsed, names and hsl() by the browser; null when it does not know it. */
export function resolve(css: string): [number, number, number, number] | null {
  const hit = resolved.get(css);
  if (hit !== undefined) return hit;
  let out = parseRgb(css);
  if (!out) {
    probe ??= document.createElement("canvas").getContext("2d");
    if (probe) {
      probe.fillStyle = "#010203";
      probe.fillStyle = css; // ignored when not a colour
      const v = String(probe.fillStyle);
      out = v === "#010203" && css.toLowerCase() !== "#010203" ? null : parseRgb(v);
    }
  }
  resolved.set(css, out);
  return out;
}

/** Adds a glyph's outline to a path (filled) or to strokes (lines), in the cell (x, y, w, h). */
function glyphPath(g: Glyph, p: Path2D, lines: Path2D, x: number, y: number, w: number, h: number) {
  const cx = x + w / 2, cy = y + h / 2, m = Math.min(w, h);
  switch (g) {
    case "block": p.rect(x, y, w, h); break;
    case "square": p.rect(x + w * 0.15, y + h * 0.15, w * 0.7, h * 0.7); break;
    case "dot": p.moveTo(cx + m * 0.18, cy); p.arc(cx, cy, m * 0.18, 0, 2 * Math.PI); break;
    case "circle": p.moveTo(cx + m * 0.4, cy); p.arc(cx, cy, m * 0.4, 0, 2 * Math.PI); break;
    case "ring": lines.moveTo(cx + m * 0.34, cy); lines.arc(cx, cy, m * 0.34, 0, 2 * Math.PI); break;
    case "cross": {
      const d = m * 0.3;
      lines.moveTo(cx - d, cy - d); lines.lineTo(cx + d, cy + d);
      lines.moveTo(cx + d, cy - d); lines.lineTo(cx - d, cy + d);
      break;
    }
    case "plus": {
      const d = m * 0.36;
      lines.moveTo(cx - d, cy); lines.lineTo(cx + d, cy);
      lines.moveTo(cx, cy - d); lines.lineTo(cx, cy + d);
      break;
    }
    case "diamond": {
      const d = m * 0.42;
      p.moveTo(cx, cy - d); p.lineTo(cx + d, cy); p.lineTo(cx, cy + d); p.lineTo(cx - d, cy); p.closePath();
      break;
    }
    default: { // arrows: a triangle pointing its way
      const d = m * 0.38;
      const pts: Record<string, [number, number][]> = {
        "arrow-up": [[0, -d], [d, d], [-d, d]], "arrow-down": [[0, d], [d, -d], [-d, -d]],
        "arrow-left": [[-d, 0], [d, -d], [d, d]], "arrow-right": [[d, 0], [-d, -d], [-d, d]],
      };
      const t = pts[g];
      if (!t) break;
      p.moveTo(cx + t[0][0], cy + t[0][1]); p.lineTo(cx + t[1][0], cy + t[1][1]); p.lineTo(cx + t[2][0], cy + t[2][1]); p.closePath();
    }
  }
}

// One image and its canvas, reused while the visible size stays the same.
let scratch: { canvas: HTMLCanvasElement; img: ImageData; buf: Uint32Array } | null = null;
export function scratchImage(w: number, h: number) {
  if (!scratch || scratch.img.width !== w || scratch.img.height !== h) {
    const canvas = scratch?.canvas ?? document.createElement("canvas");
    canvas.width = w;
    canvas.height = h;
    const img = canvas.getContext("2d")!.createImageData(w, h);
    scratch = { canvas, img, buf: new Uint32Array(img.data.buffer) };
  } else {
    scratch.buf.fill(0);
  }
  return scratch;
}

interface Paint { rows: readonly Row[]; index: CharIndex; looks: Look[]; view: View; content: Size; box: Size }

/** A cell's look: its character's, or its row's escapes' (one look per escape style). */
function lookAtFn(looks: Look[]) {
  const escLooks = new Map<Style, Look>();
  return (row: Row, ci: Uint16Array, c: number): Look => {
    const st = row.esc?.[c];
    const plain = looks[ci[c]];
    if (!st) return plain;
    let l = escLooks.get(st);
    if (!l) { l = escLook(st, plain, resolve, TEXT); escLooks.set(st, l); }
    return l;
  };
}

/** Draws the cells in sight. dpr: device pixels per CSS pixel (an export: 1). */
function paint(canvas: HTMLCanvasElement, p: Paint, dpr = window.devicePixelRatio || 1) {
  const W = Math.max(1, Math.round(p.box.w * dpr)), H = Math.max(1, Math.round(p.box.h * dpr));
  if (canvas.width !== W) canvas.width = W;
  if (canvas.height !== H) canvas.height = H;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, W, H);
  const { c0, c1, r0, r1 } = visibleCells(p.view, p.content, p.box);
  if (c1 <= c0 || r1 <= r0) return;
  const { rows, index, looks } = p;
  // Cells their row's escapes colour (Paint): a look per escape style.
  const lookAt = lookAtFn(looks);
  const S = p.view.scale * dpr, X = p.view.x * dpr, Y = p.view.y * dpr;
  if (S < 4) {
    // Small cells: one pixel per cell, scaled (smoothly when shrinking).
    const w = c1 - c0, h = r1 - r0;
    const { canvas: off, img, buf } = scratchImage(w, h);
    const px = Uint32Array.from(looks, (l) => l.px);
    for (let r = r0; r < r1; r++) {
      const row = rows[r];
      if (!row) continue;
      const ci = index.of(row);
      const end = Math.min(c1, ci.length);
      const base = (r - r0) * w - c0;
      if (row.esc) for (let c = c0; c < end; c++) buf[base + c] = lookAt(row, ci, c).px;
      else for (let c = c0; c < end; c++) buf[base + c] = px[ci[c]];
    }
    off.getContext("2d")!.putImageData(img, 0, 0);
    ctx.imageSmoothingEnabled = S < 1;
    ctx.drawImage(off, 0, 0, w, h, X + c0 * S, Y + r0 * S, w * S, h * S);
    return;
  }
  // Cell edges on whole device pixels, so neighbours meet without seams.
  const xs = new Float64Array(c1 - c0 + 1), ys = new Float64Array(r1 - r0 + 1);
  for (let c = c0; c <= c1; c++) xs[c - c0] = Math.round(X + c * S);
  for (let r = r0; r <= r1; r++) ys[r - r0] = Math.round(Y + r * S);
  const level = levelFor(p.view.scale);
  if (level === "colour" || level === "shape") {
    // One path per look (and per glyph's outline), filled once.
    const fills = new Map<Look, Path2D>(), strokes = new Map<Look, Path2D>();
    const pathOf = (m: Map<Look, Path2D>, l: Look) => { let q = m.get(l); if (!q) { q = new Path2D(); m.set(l, q); } return q; };
    for (let r = r0; r < r1; r++) {
      const row = rows[r];
      if (!row) continue;
      const ci = index.of(row);
      const end = Math.min(c1, ci.length);
      const y = ys[r - r0], hh = ys[r - r0 + 1] - y;
      for (let c = c0; c < end; c++) {
        const l = lookAt(row, ci, c);
        if (!l.css) continue;
        const x = xs[c - c0], ww = xs[c - c0 + 1] - x;
        if (level === "colour") { pathOf(fills, l).rect(x, y, ww, hh); continue; }
        glyphPath(l.glyph ?? autoShape(index.chars[ci[c]]), pathOf(fills, l), pathOf(strokes, l), x, y, ww, hh);
      }
    }
    for (const [l, q] of fills) { ctx.fillStyle = l.css!; ctx.fill(q); }
    ctx.lineWidth = Math.max(1, S * 0.12);
    ctx.lineCap = "round";
    for (const [l, q] of strokes) { ctx.strokeStyle = l.css!; ctx.stroke(q); }
    return;
  }
  // Big cells: the character on its colour; a glyph the palette names is drawn in its colour instead.
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  const size = Math.floor(S * 0.72);
  ctx.lineWidth = Math.max(1, S * 0.1);
  ctx.lineCap = "round";
  for (let r = r0; r < r1; r++) {
    const row = rows[r];
    if (!row) continue;
    const ci = index.of(row);
    const end = Math.min(c1, ci.length);
    const y = ys[r - r0], hh = ys[r - r0 + 1] - y;
    for (let c = c0; c < end; c++) {
      const l = lookAt(row, ci, c);
      const ch = index.chars[ci[c]];
      const x = xs[c - c0], ww = xs[c - c0 + 1] - x;
      if (!l.css) {
        if (ch === " ") continue;
        ctx.font = `400 ${size}px "Source Code Pro", ui-monospace, monospace`;
        ctx.fillStyle = DIMMED;
        ctx.fillText(ch, x + ww / 2, y + hh / 2);
        continue;
      }
      if (l.glyph) {
        // A glyph in its colour on the background, as at the shape level: on
        // its colour, a block would be all ink and hide the colour.
        const f = new Path2D(), s = new Path2D();
        glyphPath(l.glyph, f, s, x, y, ww, hh);
        ctx.fillStyle = l.css;
        ctx.strokeStyle = l.css;
        ctx.fill(f);
        ctx.stroke(s);
        continue;
      }
      ctx.fillStyle = l.css;
      ctx.fillRect(x, y, ww, hh);
      const ink = contrast(l.rgb);
      if (ch === " " || ch === "█") continue;
      ctx.font = `${l.bold ? 700 : 400} ${size}px "Source Code Pro", ui-monospace, monospace`;
      ctx.fillStyle = ink;
      ctx.fillText(ch, x + ww / 2, y + hh / 2);
    }
  }
}

/** A frame's looks: its characters' colours under its palette (indexing the rows first: it may add characters). */
function looksOf(frame: Shown, index: CharIndex): Look[] {
  for (const r of frame.rows) index.of(r);
  return charLooks(index.chars, autoColours(index.chars), frame.palette, frame.glyphs, resolve, TEXT);
}

/** A frame drawn for an export (exportdraw.ts): into canvas, box pixels, as the view draws it at that scale. */
export function drawPixelsExport(canvas: HTMLCanvasElement, frame: Shown, index: CharIndex, content: Size, view: View, box: Size, marks?: readonly MarkLayer[]) {
  paint(canvas, { rows: frame.rows, index, looks: looksOf(frame, index), view, content, box }, 1);
  if (marks?.length || frame.labels) drawMarksExport(canvas, marks, view, content, box, PIXELS, frame.labels);
}

/** A frame's drawn cells: those with a colour (background characters are not drawn). */
export function pixelBounds(frame: Shown, index: CharIndex): Rect | null {
  const lookAt = lookAtFn(looksOf(frame, index));
  const cis = frame.rows.map((r) => index.of(r));
  return inkBounds(frame.rows.length, (r) => cis[r].length, (r, c) => !!lookAt(frame.rows[r], cis[r], c).css);
}

/** A scale as pixels per cell, as short as reads well. */
export function scaleLabel(s: number): string {
  return `${s >= 10 ? Math.round(s) : s >= 1 ? s.toFixed(1) : s.toFixed(2)} px`;
}

/** The characters of a frame with their colour and count: the pixel view's key. */
function Legend(props: { chars: readonly string[]; looks: Look[]; counts: Uint32Array }) {
  const MAX = 16;
  const shown: number[] = [];
  props.counts.forEach((n, i) => { if (n > 0) shown.push(i); });
  shown.sort((a, b) => props.counts[b] - props.counts[a]);
  const name = (ch: string) => (ch === " " ? "space" : ch);
  return (
    <div className="pixel-legend">
      {shown.slice(0, MAX).map((i) => {
        const l = props.looks[i];
        const bg = !l?.css;
        return (
          <span key={i} title={bg ? "background" : undefined}>
            <i className={bg ? "bg" : undefined} style={bg ? undefined : { background: l.css! }} />
            <code>{name(props.chars[i])}</code> <span className="muted">{props.counts[i]}</span>
          </span>
        );
      })}
      {shown.length > MAX && <span className="muted">+{shown.length - MAX} more</span>}
    </div>
  );
}

/**
 * A frame on a canvas, zoomed and panned (zoompan.tsx), with its legend.
 * content: the drawing's largest frame in cells, so the view does not jump
 * while playing. marks: drawn over the cells on a canvas of their own,
 * and the frame's labels over them. name: the drawing's, to remember the
 * box height the handle sets.
 */
export function PixelView(props: { frame: Shown; index: CharIndex; content: Size; marks?: readonly MarkLayer[]; name?: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const over = useRef<HTMLCanvasElement>(null);
  const { frame, index, content, marks } = props;
  const vp = useViewport(content);
  const pick = useHeightChoice(props.name);
  // Count first: indexing the rows may add characters the parse missed.
  const counts = useMemo(() => countChars(frame.rows, index), [frame, index]);
  const n = index.chars.length;
  const auto = useMemo(() => autoColours(index.chars), [index, n]);
  const looks = useMemo(() => charLooks(index.chars, auto, frame.palette, frame.glyphs, resolve, TEXT), [index, auto, frame.palette, frame.glyphs]);
  useLayoutEffect(() => {
    if (canvas.current && vp.box.w > 0) paint(canvas.current, { rows: frame.rows, index, looks, view: vp.view, content, box: vp.box });
  }, [frame, index, looks, vp.view, content, vp.box]);
  const labels = frame.labels;
  const look = useMemo(labelLook, []);
  useLayoutEffect(() => {
    if (over.current && vp.box.w > 0) paintMarks(over.current, marks ?? [], vp.view, content, vp.box, PIXELS, labels, look);
  }, [marks, labels, look, vp.view, content, vp.box]);
  // As tall as the drawing's shape asks at the box's width, within reason, or as the handle set it.
  const maxH = useDrawHeight();
  const height = boxHeight(shapeHeight(vp.box.w, content, maxH), pick.chosen, PIXEL_MIN, maxH);
  return (
    <div className="pixel-view">
      <ZoomBar vp={vp} what="drawing" oneToOne="one pixel per cell" scale={`${scaleLabel(vp.view.scale)} per cell`} />
      <div ref={vp.ref} className="pixel-box" style={{ height }} tabIndex={0}
        aria-label="pixel view: wheel or + and - zoom, drag pans, 0 fits, 1 is one pixel per cell">
        <canvas ref={canvas} />
        {(marks || labels) && <canvas ref={over} className="marks" />}
      </div>
      <ResizeHandle height={height} min={PIXEL_MIN} max={maxH} choice={pick} />
      <Legend chars={index.chars} looks={looks} counts={counts} />
    </div>
  );
}
