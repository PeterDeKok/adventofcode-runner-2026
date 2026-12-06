// Exporting a canvas view: the drawing glue around exportmodel.ts. A view
// hands over a Still (the frame it shows, and how to draw it at any scale
// into a canvas of its own) and, where something moves, a Movie (its steps
// at their own pace). Nothing here draws on the view's canvas: everything
// goes into offscreen canvases, at one device pixel per pixel, on the
// theme's background.
import {
  captionText, exportFilename, gridBounds, layout, ownMs, pickMime, rectSize, sampledSteps, speedText, stepAt, unionRect, VIDEO_CAP, VIDEO_FPS, videoMs, videoPace,
  type ExportCtx, type ExportSettings, type Layout, type Rect,
} from "./exportmodel";
import type { Shown } from "./framemodel";
import { labelsBounds, marksBounds, type MarkLayer } from "./marks";
import { drawHeatExport, heatBounds, type HeatLook } from "./heatview";
import type { CharIndex } from "./pixels";
import { drawPixelsExport, pixelBounds } from "./pixelview";
import { TEXT, type TextGrid } from "./textgrid";
import { drawTextExport, type Overview } from "./textview";
import { PIXELS, type Size, type View } from "./viewport";
import { patchWebmDuration } from "./webmduration";
import type { LabelGroup } from "./viz";

/** One frame to export. */
export interface Still {
  /** A cell's size in pixels at 1:1. */
  cell: Size;
  /** The frame's size in cells. */
  content: Size;
  /** The cells that draw something. */
  bounds(): Rect | null;
  /** Draws the cells in sight into canvas (sized to box, cleared): as the view does, at view's scale. */
  draw(canvas: HTMLCanvasElement, view: View, box: Size): void;
  /** For the caption: "frame 12/40". */
  where: string;
  /** For the file name: "frame-12". */
  tag: string;
}

/** Something that moves: its steps (the times they show at their own pace, ms from 0), and each as a Still. */
export interface Movie {
  times: number[];
  /** How long the last step shows at its own pace. */
  last: number;
  /** Step k; called with k never going back, so a replay steps its terminal forward. */
  at(k: number): Still;
}

/**
 * A text grid (the replay screen, a drawing's text view). ov: the overview
 * image, kept across a movie's frames. marks: a drawing's marks at that
 * moment, drawn over it (and inside the crop), and labels: its frame's
 * labels, over the marks (public mode passes none).
 */
export function textStill(grid: TextGrid, content: Size, where: string, tag: string, fg: () => string, ov: { current: Overview | null } = { current: null }, marks?: readonly MarkLayer[], labels?: readonly LabelGroup[]): Still {
  let b: Rect | null | undefined;
  return {
    cell: TEXT.cell, content, where, tag,
    bounds: () => (b === undefined ? (b = unionRect(unionRect(gridBounds(grid), marks ? marksBounds(marks, content) : null), labelsBounds(labels, content))) : b),
    draw: (canvas, view, box) => drawTextExport(canvas, grid, content, view, box, fg(), ov, marks, labels),
  };
}

/** A drawing's frame in the pixel view, with its marks at that moment and its labels. */
export function pixelStill(frame: Shown, index: CharIndex, content: Size, where: string, tag: string, marks?: readonly MarkLayer[]): Still {
  return {
    cell: PIXELS.cell, content, where, tag,
    bounds: () => unionRect(unionRect(pixelBounds(frame, index), marks ? marksBounds(marks, content) : null), labelsBounds(frame.labels, content)),
    draw: (canvas, view, box) => drawPixelsExport(canvas, frame, index, content, view, box, marks),
  };
}

const plainHeat: HeatLook = { log: false, perFrame: false, zeroPick: null, run: null };

/** A heat frame with its labels, coloured by the view's choices as they are when it is drawn (null: the defaults). */
export function heatStill(frame: Shown, look: () => HeatLook | null, content: Size, where: string, tag: string): Still {
  return {
    cell: PIXELS.cell, content, where, tag,
    bounds: () => heatBounds(frame, look() ?? plainHeat, content),
    draw: (canvas, view, box) => drawHeatExport(canvas, frame, look() ?? plainHeat, content, view, box),
  };
}

// ---- the theme ----

export interface Theme { bg: string; fg: string; caption: string }

/** The dashboard's colours as shown now: the page background, text, muted text (the tokens on :root). */
export function readTheme(): Theme {
  const st = getComputedStyle(document.documentElement);
  const v = (name: string, dflt: string) => st.getPropertyValue(name).trim() || dflt;
  return { bg: v("--ground", "#0f0f23"), fg: v("--bright", "#ffffff"), caption: v("--muted", "#8a8aa0") };
}

/** The page's fonts loaded (a caption drawn before would use a fallback). */
export function fontsReady(): Promise<unknown> {
  return document.fonts?.ready.catch(() => undefined) ?? Promise.resolve();
}

// ---- drawing ----

/** The layout for a still (or a movie's crop). */
export function stillLayout(still: Still, crop: Rect | null, s: ExportSettings, video = false): Layout {
  const cells = rectSize(crop);
  return layout({ w: cells.w * still.cell.w, h: cells.h * still.cell.h }, s.frame, { caption: s.caption, cap: video ? VIDEO_CAP : undefined, evenSize: video });
}

/** Draws the still's crop into content (a canvas of the layout's content size). */
function drawContent(content: HTMLCanvasElement, still: Still, crop: Rect | null, lay: Layout) {
  const r = crop ?? { c0: 0, r0: 0, c1: 1, r1: 1 };
  const view: View = { scale: lay.scale, x: -r.c0 * still.cell.w * lay.scale, y: -r.r0 * still.cell.h * lay.scale, fit: false };
  still.draw(content, view, { w: lay.cw, h: lay.ch });
}

/** The whole image: background, the content, the caption. */
function compose(target: HTMLCanvasElement, content: HTMLCanvasElement, lay: Layout, theme: Theme, caption: string | null) {
  if (target.width !== lay.w) target.width = lay.w;
  if (target.height !== lay.h) target.height = lay.h;
  const ctx = target.getContext("2d");
  if (!ctx) return;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.globalAlpha = 1;
  ctx.fillStyle = theme.bg;
  ctx.fillRect(0, 0, lay.w, lay.h);
  ctx.imageSmoothingEnabled = false;
  ctx.drawImage(content, lay.x, lay.y);
  const c = lay.caption;
  if (c && caption) {
    let size = c.size;
    ctx.font = `400 ${size}px "Source Code Pro", ui-monospace, monospace`;
    const w = ctx.measureText(caption).width;
    if (w > c.maxW) { size = Math.max(8, Math.floor((size * c.maxW) / w)); ctx.font = `400 ${size}px "Source Code Pro", ui-monospace, monospace`; }
    ctx.fillStyle = theme.caption;
    ctx.textAlign = "left";
    ctx.textBaseline = "middle";
    ctx.fillText(caption, c.x, c.y);
  }
}

/** Draws a still into target as exported (a PNG, the preview): cropped to what it draws. */
export function renderStill(target: HTMLCanvasElement, still: Still, s: ExportSettings, ctx: ExportCtx, theme: Theme): Layout {
  const crop = still.bounds();
  const lay = stillLayout(still, crop, s);
  const content = document.createElement("canvas");
  drawContent(content, still, crop, lay);
  compose(target, content, lay, theme, s.caption ? captionText(ctx, still.where) : null);
  return lay;
}

/** The still as a PNG and its file name. */
export async function stillPng(still: Still, s: ExportSettings, ctx: ExportCtx): Promise<{ blob: Blob; name: string }> {
  await fontsReady();
  const canvas = document.createElement("canvas");
  renderStill(canvas, still, s, ctx, readTheme());
  const blob = await new Promise<Blob | null>((res) => canvas.toBlob(res, "image/png"));
  if (!blob) throw new Error("the browser could not make the PNG");
  return { blob, name: exportFilename(ctx, "png", still.tag) };
}

/** Hands the browser a file to save. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.rel = "noopener";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

/** Why an image cannot be copied here, or null when it can. */
export function copyBlocked(): string | null {
  if (typeof window === "undefined" || !window.isSecureContext) return "copying an image needs https or localhost";
  if (typeof ClipboardItem === "undefined" || !navigator.clipboard?.write) return "this browser cannot copy images";
  const supports = (ClipboardItem as unknown as { supports?: (t: string) => boolean }).supports;
  if (supports && !supports("image/png")) return "this browser cannot copy PNG images";
  return null;
}

export async function copyPng(blob: Blob): Promise<void> {
  await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
}

// ---- video ----

/** Why a video cannot be recorded here, or null. */
export function videoBlocked(): string | null {
  if (typeof MediaRecorder === "undefined") return "this browser cannot record video";
  if (typeof HTMLCanvasElement.prototype.captureStream !== "function") return "this browser cannot record a canvas";
  if (!pickMime((t) => MediaRecorder.isTypeSupported(t))) return "this browser records no MP4 or WebM";
  return null;
}

export interface Recording {
  /** Resolves with the file (null when cancelled). */
  done: Promise<{ blob: Blob; name: string; note?: string } | null>;
  cancel(): void;
}

const tick = () => new Promise<void>((res) => setTimeout(res, 0));

/**
 * Records a movie: its steps played at the chosen pace (videoPace) into an offscreen
 * canvas, captured live by MediaRecorder. First every step the video will
 * show is visited once for the crop (the union of what they draw), so the
 * frame stays put. progress: ms recorded of total; preparing first.
 */
export function recordMovie(make: () => Movie, s: ExportSettings, ctx: ExportCtx, progress: (p: { phase: "preparing" | "recording"; done: number; total: number }) => void): Recording {
  let cancelled = false;
  let stop: (() => void) | null = null;
  const done = (async () => {
    const fmt = pickMime((t) => MediaRecorder.isTypeSupported(t));
    if (!fmt) throw new Error("this browser records no MP4 or WebM");
    await fontsReady();
    const theme = readTheme();
    const scan = make();
    const pace = videoPace(ownMs(scan.times, scan.last), s.length);
    const total = videoMs(pace);
    // The crop: every step shown, once. Yields now and then, so the page stays responsive.
    const steps = sampledSteps(scan.times, pace, total);
    let crop: Rect | null = null;
    let t0 = performance.now();
    for (let i = 0; i < steps.length; i++) {
      crop = unionRect(crop, scan.at(steps[i]).bounds());
      if (performance.now() - t0 > 30) {
        progress({ phase: "preparing", done: i, total: steps.length });
        await tick();
        if (cancelled) return null;
        t0 = performance.now();
      }
    }
    const movie = make();
    const first = movie.at(0);
    const lay = stillLayout(first, crop, s, true);
    const canvas = document.createElement("canvas");
    canvas.width = lay.w;
    canvas.height = lay.h;
    const content = document.createElement("canvas");
    let k = 0, still = first;
    drawContent(content, still, crop, lay);
    // A sped-up video says how fast it plays at the moment (own pace: no multiplier).
    const caption = (t: number) => {
      if (!s.caption) return null;
      const text = captionText(ctx, still.where);
      return pace.top > 1 ? `${text} · ${speedText(pace.speed(t))}` : text;
    };
    compose(canvas, content, lay, theme, caption(0));

    const stream = canvas.captureStream(VIDEO_FPS);
    const rec = new MediaRecorder(stream, { mimeType: fmt.mime, videoBitsPerSecond: 8_000_000 });
    const chunks: Blob[] = [];
    rec.ondataavailable = (e) => { if (e.data.size > 0) chunks.push(e.data); };
    const stopped = new Promise<void>((res) => { rec.onstop = () => res(); });
    let raf = 0;
    stop = () => { cancelAnimationFrame(raf); if (rec.state !== "inactive") rec.stop(); };
    rec.start(1000);
    const start = performance.now();
    let end = start;
    const frame = () => {
      const t = performance.now() - start;
      const want = stepAt(movie.times, pace.own(t));
      if (want > k) {
        k = want;
        still = movie.at(k);
        drawContent(content, still, crop, lay);
      }
      // Composed every frame, so the stream keeps getting frames while a step holds.
      compose(canvas, content, lay, theme, caption(t));
      progress({ phase: "recording", done: t, total });
      if (t >= total) { end = performance.now(); stop!(); return; }
      raf = requestAnimationFrame(frame);
    };
    raf = requestAnimationFrame(frame);
    await stopped;
    for (const tr of stream.getTracks()) tr.stop();
    if (cancelled) return null;
    let blob = new Blob(chunks, { type: fmt.mime });
    let note: string | undefined;
    if (fmt.ext === "webm") {
      // MediaRecorder leaves the Duration out: players could not seek.
      const r = patchWebmDuration(new Uint8Array(await blob.arrayBuffer()), end - start);
      if (r.patched) blob = new Blob([r.bytes as BlobPart], { type: fmt.mime });
      else note = `saved without a duration (players may not seek it): ${r.why}`;
    }
    return { blob, name: exportFilename(ctx, fmt.ext), note };
  })();
  return { done, cancel: () => { cancelled = true; stop?.(); } };
}
