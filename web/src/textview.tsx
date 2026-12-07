// Text on a canvas, zoomed and panned like the pixel views (zoompan.tsx):
// the draw tab's text frames and the replay screen. Canvas, not DOM text:
// a 1000×1000 frame would be a million characters to lay out per frame,
// and a CSS transform scales the laid-out text without making it cheaper.
// Here a paint costs what is in sight. Zoomed in far enough to read, the
// visible cells are drawn as text, a run of one style per call, at the
// zoomed size (so it stays crisp). Smaller than that, every cell is one
// pixel of an overview image, its character's ink in its colour, scaled:
// the image is kept per grid and only lines that changed are redrawn, so
// panning costs one drawImage and a frame step the rows it changed.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { pack, parseRgb } from "./pixels";
import { resolve } from "./pixelview";
import { FONT, inkOf, overviewRgba, plainStyle, runsOf, SQUARE_TEXT, TEXT, type TextGrid } from "./textgrid";
import { extent, fitScale, maxScale, visibleCells, type Cells, type Size, type View } from "./viewport";
import { ResizeHandle, useDrawHeight, useHeightChoice, useViewport, ZoomBar, type Start } from "./zoompan";
import { boxHeight } from "./boxheight";
import type { Style } from "./ansi";
import type { MarkLayer } from "./marks";
import { drawMarksExport, labelLook, paintMarks } from "./markdraw";
import type { LabelGroup } from "./viz";

const FAMILY = `"Source Code Pro", ui-monospace, monospace`;
/** Below this many device pixels a character is not drawn as text: the overview instead. */
const MIN_FONT = 7;
/** Overview images up to this many cells are kept; bigger grids draw what is in sight each time. */
const KEEP_CELLS = 1 << 24;

// A character's ink: the share of its cell it covers, measured once per character and font load.
let inkFont = -1;
const inks = new Map<number, number>();
let inkCanvas: CanvasRenderingContext2D | null | undefined;
function inkFor(cp: number, fontGen: number): number {
  if (cp === 32 || cp === 0xa0 || cp === 0) return 0;
  if (inkFont !== fontGen) { inks.clear(); inkFont = fontGen; }
  let v = inks.get(cp);
  if (v !== undefined) return v;
  if (inkCanvas === undefined) {
    const c = document.createElement("canvas");
    c.width = 12;
    c.height = 24;
    inkCanvas = c.getContext("2d", { willReadFrequently: true });
  }
  if (!inkCanvas) v = 0.6;
  else {
    const ctx = inkCanvas;
    ctx.clearRect(0, 0, 12, 24);
    ctx.font = `400 20px ${FAMILY}`;
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillStyle = "#000";
    ctx.fillText(String.fromCodePoint(cp), 6, 12);
    const d = ctx.getImageData(0, 0, 12, 24).data;
    let sum = 0;
    for (let i = 3; i < d.length; i += 4) sum += d[i];
    v = inkOf(sum / (255 * 12 * 24));
  }
  inks.set(cp, v);
  return v;
}

/** The overview image of a grid, kept between paints. */
interface Overview {
  canvas: HTMLCanvasElement;
  img: ImageData;
  buf: Uint32Array;
  /** Per row, the line drawn there (its id). */
  ids: (object | undefined)[];
  key: unknown;
  fg: string;
  fontGen: number;
}

/** Per paint: a cell's overview pixel by style and code point. */
function pixelCache(fg: readonly number[], fontGen: number) {
  const byStyle = new Map<Style | undefined, Map<number, number>>();
  let lastStyle: Style | undefined | null = null, last: Map<number, number> | undefined;
  // Plain cells, the most of most grids, by table: -1 not worked out yet.
  const plain = new Float64Array(65536).fill(-1);
  const work = (st: Style | undefined, cp: number): number => {
    const ink = inkFor(cp, fontGen);
    const f = (st?.fg && resolve(st.fg)) || fg;
    const bg = st?.bg ? resolve(st.bg) : null;
    return ink === 0 && !bg ? 0 : pack(overviewRgba(ink, f, bg, !!st?.dim));
  };
  return (st: Style | undefined, cp: number): number => {
    if (st === undefined && cp < 65536) {
      const v = plain[cp];
      return v >= 0 ? v : (plain[cp] = work(undefined, cp));
    }
    if (st !== lastStyle) {
      lastStyle = st;
      last = byStyle.get(st);
      if (!last) { last = new Map(); byStyle.set(st, last); }
    }
    let px = last!.get(cp);
    if (px === undefined) {
      px = work(st, cp);
      last!.set(cp, px);
    }
    return px;
  };
}

/** Writes rows r0..r1, columns c0..c1 of the grid into buf (stride w, starting at column c0); skip: rows already right. */
function fillRows(grid: TextGrid, buf: Uint32Array, w: number, r0: number, r1: number, c0: number, c1: number, px: ReturnType<typeof pixelCache>, skip?: (r: number, id: object | undefined) => boolean): [number, number] {
  let lo = r1, hi = r0 - 1;
  for (let r = r0; r < r1; r++) {
    const line = grid.line(r);
    if (skip?.(r, line?.id)) continue;
    lo = Math.min(lo, r);
    hi = r;
    const base = (r - r0) * w - c0;
    const end = line ? Math.min(c1, line.length) : c0;
    for (let c = c0; c < end; c++) buf[base + c] = px(line!.style(c), line!.cp(c));
    buf.fill(0, base + Math.max(c0, end), base + c1);
  }
  return [lo, hi];
}

interface Paint { grid: TextGrid; view: View; content: Size; box: Size; g: Cells; fg: string; fontGen: number }

/** Draws the cells in sight; ov keeps the overview image between paints. dpr: device pixels per CSS pixel (an export: 1). */
function paint(canvas: HTMLCanvasElement, p: Paint, ov: { current: Overview | null }, dpr = window.devicePixelRatio || 1) {
  const W = Math.max(1, Math.round(p.box.w * dpr)), H = Math.max(1, Math.round(p.box.h * dpr));
  if (canvas.width !== W) canvas.width = W;
  if (canvas.height !== H) canvas.height = H;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, W, H);
  const { grid, g, content } = p;
  const { c0, c1, r0, r1 } = visibleCells(p.view, content, p.box, g);
  if (c1 <= c0 || r1 <= r0) return;
  const S = p.view.scale * dpr, X = p.view.x * dpr, Y = p.view.y * dpr;
  const cw = g.cell.w * S, ch = g.cell.h * S;
  const size = FONT * S;
  const fgRgba = parseRgb(p.fg) ?? [204, 204, 204, 255];

  if (size < MIN_FONT) {
    ctx.imageSmoothingEnabled = cw < 1 || ch < 1; // smooth only when shrinking
    const w = content.w, h = content.h;
    if (w * h > KEEP_CELLS) {
      // Too big to keep: what is in sight, one pixel per cell.
      const vw = c1 - c0, vh = r1 - r0;
      const off = document.createElement("canvas");
      off.width = vw;
      off.height = vh;
      const octx = off.getContext("2d")!;
      const img = octx.createImageData(vw, vh);
      fillRows(grid, new Uint32Array(img.data.buffer), vw, r0, r1, c0, c1, pixelCache(fgRgba, p.fontGen));
      octx.putImageData(img, 0, 0);
      ctx.drawImage(off, 0, 0, vw, vh, X + c0 * cw, Y + r0 * ch, vw * cw, vh * ch);
      return;
    }
    let o = ov.current;
    if (!o || o.img.width !== w || o.img.height !== h) {
      const oc = o?.canvas ?? document.createElement("canvas");
      oc.width = w;
      oc.height = h;
      const img = oc.getContext("2d")!.createImageData(w, h);
      o = { canvas: oc, img, buf: new Uint32Array(img.data.buffer), ids: [], key: undefined, fg: "", fontGen: -1 };
      ov.current = o;
    }
    if (o.key !== grid.key || o.fg !== p.fg || o.fontGen !== p.fontGen) {
      o.ids = [];
      o.key = grid.key;
      o.fg = p.fg;
      o.fontGen = p.fontGen;
    }
    const ids = o.ids;
    const [lo, hi] = fillRows(grid, o.buf, w, 0, h, 0, w, pixelCache(fgRgba, p.fontGen), (r, id) => {
      if (id !== undefined && ids[r] === id) return true;
      if (id === undefined && r in ids && ids[r] === undefined) return true;
      ids[r] = id;
      return false;
    });
    if (hi >= lo) o.canvas.getContext("2d")!.putImageData(o.img, 0, 0, 0, lo, w, hi - lo + 1);
    ctx.drawImage(o.canvas, 0, 0, w, h, X, Y, w * cw, h * ch);
    return;
  }

  // Text: backgrounds first, then the characters, a run per call.
  const square = Math.abs(g.cell.w / g.cell.h - 0.5) > 0.01; // not a character's own box: centred one by one
  const advance = new Map<string, number>();
  ctx.textBaseline = "middle";
  let font = "";
  for (let r = r0; r < r1; r++) {
    const line = grid.line(r);
    if (!line) continue;
    const y = Y + r * ch;
    for (const run of runsOf(line, c0, c1)) {
      const st = run.style;
      const x = X + run.c0 * cw, n = run.c1 - run.c0;
      if (st?.bg) {
        ctx.fillStyle = st.bg;
        ctx.fillRect(Math.floor(x), Math.floor(y), Math.ceil(x + n * cw) - Math.floor(x), Math.ceil(y + ch) - Math.floor(y));
      }
      if (/^\s*$/.test(run.text) && !st?.underline) continue;
      const plain = plainStyle(st);
      const f = `${!plain && st!.italic ? "italic " : ""}${!plain && st!.bold ? 700 : 400} ${size}px ${FAMILY}`;
      if (f !== font) { ctx.font = f; font = f; }
      ctx.fillStyle = st?.fg ?? p.fg;
      ctx.globalAlpha = st?.dim ? 0.6 : 1;
      if (square || run.single) {
        ctx.textAlign = "center";
        let c = run.c0;
        for (const chr of run.text) { if (chr !== " ") ctx.fillText(chr, x + (c - run.c0) * cw + cw / 2, y + ch / 2); c++; }
      } else {
        // The font's advance may differ from the cell a little (a fallback
        // font): squeeze or stretch the run to its cells.
        let adv = advance.get(f);
        if (adv === undefined) { adv = ctx.measureText("0").width; advance.set(f, adv); }
        const k = adv > 0 ? cw / adv : 1;
        ctx.textAlign = "left";
        if (Math.abs(k - 1) > 0.002) {
          ctx.setTransform(k, 0, 0, 1, x, 0);
          ctx.fillText(run.text, 0, y + ch / 2);
          ctx.setTransform(1, 0, 0, 1, 0, 0);
        } else {
          ctx.fillText(run.text, x, y + ch / 2);
        }
      }
      if (st?.underline) ctx.fillRect(x, y + ch * 0.88, n * cw, Math.max(1, S));
    }
  }
  ctx.globalAlpha = 1;
}

// The font generation the views paint with (the ink cache is kept per generation): exports use the same.
let fontGenNow = 0;

/** Bumps when the page's fonts finish loading: text drawn before used a fallback. */
function useFontGen(): number {
  const [gen, setGen] = useState(0);
  useEffect(() => {
    let live = true;
    document.fonts?.ready.then(() => { if (live) setGen((x) => { fontGenNow = Math.max(fontGenNow, x + 1); return x + 1; }); }, () => { /* keep the fallback */ });
    return () => { live = false; };
  }, []);
  return gen;
}

/**
 * A text grid drawn for an export (exportdraw.ts): into canvas, box CSS
 * pixels at one device pixel each, as the view draws it (text cells, not
 * squashed), in fg. ov: the overview image, kept across a video's frames.
 */
export function drawTextExport(canvas: HTMLCanvasElement, grid: TextGrid, content: Size, view: View, box: Size, fg: string, ov: { current: Overview | null }, marks?: readonly MarkLayer[], labels?: readonly LabelGroup[]) {
  paint(canvas, { grid, view: { ...view }, content, box, g: TEXT, fg, fontGen: fontGenNow }, ov, 1);
  if (marks?.length || labels?.length) drawMarksExport(canvas, marks, view, content, box, TEXT, labels, { bg: labelLook().bg, fg });
}
export type { Overview };

// The text grids once the user has set the box's height: fit fills the box, enlarging too (up to the zoom limit).
const TEXT_FILL: Cells = { ...TEXT, fitMax: maxScale(TEXT) };
const SQUARE_FILL: Cells = { ...SQUARE_TEXT, fitMax: maxScale(SQUARE_TEXT) };

/** A scale as a percentage of actual size. */
function percent(s: number): string {
  return `${s >= 0.1 ? Math.round(s * 100) : (s * 100).toFixed(1)}%`;
}

/**
 * A text grid on a canvas, zoomed and panned. content: in cells, the
 * largest the grid gets (a drawing's largest frame), so stepping through
 * frames keeps the view. Fit by default, never enlarging: text that fits
 * shows at its own size. A grid that does not fit as text gets square
 * cells (item 31's squash), so it keeps its shape. start: the view to start
 * in; onStart: told when the [fit] or [1:1] button is used. marks: drawn
 * over the text on a canvas of their own (a fade repaints only them), and
 * the frame's labels over them (public mode passes none: they would show
 * real text next to the fakes).
 *
 * The box is as tall as the fitted text until the handle under it sets a
 * height (name: the drawing's, to remember it). Then fit fills the box,
 * enlarging too: a small frame in a box made taller grows with it.
 */
export function TextView(props: { grid: TextGrid; content: Size; what: string; start?: Start; onStart?: (s: Start) => void; marks?: readonly MarkLayer[]; labels?: readonly LabelGroup[]; name?: string }) {
  const { grid, content, marks, labels } = props;
  const canvas = useRef<HTMLCanvasElement>(null);
  const over = useRef<HTMLCanvasElement>(null);
  const ov = useRef<Overview | null>(null);
  const fontGen = useFontGen();
  const maxH = useDrawHeight();
  const pick = useHeightChoice(props.name);
  const [squash, setSquash] = useState(false);
  const g = pick.chosen === null ? (squash ? SQUARE_TEXT : TEXT) : (squash ? SQUARE_FILL : TEXT_FILL);
  const vp = useViewport(content, g, props.start);
  // Squash when the screen does not fit as text in the widest box it can have.
  const want = vp.box.w > 0 && fitScale(content, { w: vp.box.w, h: maxH }, TEXT) < 1;
  if (want !== squash) setSquash(want);
  const [fg, setFg] = useState("");
  useLayoutEffect(() => {
    if (canvas.current) setFg(getComputedStyle(canvas.current).color);
  }, []);
  useLayoutEffect(() => {
    if (canvas.current && vp.box.w > 0 && fg) paint(canvas.current, { grid, view: vp.view, content, box: vp.box, g, fg, fontGen }, ov);
  }, [grid, vp.view, content, vp.box, g, fg, fontGen]);
  const look = useMemo(() => (fg ? { bg: labelLook().bg, fg } : undefined), [fg]);
  useLayoutEffect(() => {
    if (over.current && vp.box.w > 0) paintMarks(over.current, marks ?? [], vp.view, content, vp.box, g, labels, look);
  }, [marks, labels, look, vp.view, content, vp.box, g]);
  // As tall as the fitted text, within reason, plus the box's border (the box measures inside it); or as the handle set it.
  const e = useMemo(() => extent(content, g), [content, g]);
  const minH = FONT * 3 + 2, topH = maxH + 2;
  const auto = vp.box.w > 0 ? Math.ceil(Math.min(maxH, Math.max(FONT * 3, e.h * Math.min(1, vp.box.w / e.w)))) + 2 : 240;
  const height = boxHeight(auto, pick.chosen, minH, topH);
  const [copied, setCopied] = useState(false);
  const copy = () => {
    navigator.clipboard?.writeText(grid.text()).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); }, () => { /* nothing to say */ });
  };
  return (
    <div className="text-view">
      <ZoomBar vp={vp} what={props.what} oneToOne="characters at their own size" scale={percent(vp.view.scale) + (squash ? " · square cells" : "")}
        onFit={() => props.onStart?.("fit")} onActual={() => props.onStart?.("actual")}>
        <button className="link-btn" onClick={copy} title="copy the text (a canvas cannot be selected)">[{copied ? "copied" : "copy"}]</button>
      </ZoomBar>
      <div ref={vp.ref} className="pixel-box text-box" style={{ height }} tabIndex={0}
        aria-label={`${props.what}: wheel or + and - zoom, drag pans, 0 fits, 1 is actual size`}>
        <canvas ref={canvas} />
        {(marks || labels) && <canvas ref={over} className="marks" />}
      </div>
      <ResizeHandle height={height} min={minH} max={topH} choice={pick} />
    </div>
  );
}
