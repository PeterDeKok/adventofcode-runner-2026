// The pixel view of a heat file (heat.ts): every cell a colour on the
// header's scale, at every zoom level. Zoomed out, one pixel per cell into
// an image that is then scaled (as pixelview.tsx); zoomed in, one path per
// colour, and the value as text in a contrast colour where it fits. The
// whole-run range is scanned once per file, a slice at a time, so a big
// file opens at once (coloured by the frame's own range until it is done).
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Row, Shown } from "./framemodel";
import { cellText, decodedRow, exactValue, frameStats, gradientCss, LUT, lutOf, norm, pickRange, scanRun, wholeRun, type Lut, type Range, type RunStats, type Stats, type ZeroMode } from "./heat";
import { inkBounds, type Rect } from "./exportmodel";
import { contrast } from "./pixels";
import { scaleLabel, scratchImage } from "./pixelview";
import { visibleCells, type Size, type View } from "./viewport";
import type { Frames } from "./viz";
import { drawHeight, useViewport, ZoomBar } from "./zoompan";

// Once per file: the stats survive the view being closed and opened again.
const scanned = new WeakMap<Frames, RunStats>();

/** Every frame's stats, scanned in slices of ~20 ms; null until done, with the frames done so far. */
function useRunScan(data: Frames): { stats: RunStats | null; done: number } {
  const [state, setState] = useState<{ data: Frames; stats: RunStats | null; done: number }>(() => ({ data, stats: scanned.get(data) ?? null, done: 0 }));
  useEffect(() => {
    if (scanned.has(data)) { setState({ data, stats: scanned.get(data)!, done: data.frames.length }); return; }
    const g = scanRun(data);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const step = () => {
      const t0 = performance.now();
      let r = g.next();
      while (!r.done && performance.now() - t0 < 20) r = g.next();
      if (r.done) {
        scanned.set(data, r.value);
        setState({ data, stats: r.value, done: data.frames.length });
      } else {
        const done = r.value;
        setState((s) => ({ data, stats: null, done: s.data === data ? Math.max(s.done, done) : done }));
        timer = setTimeout(step, 0);
      }
    };
    timer = setTimeout(step, 0);
    return () => clearTimeout(timer);
  }, [data]);
  return state.data === data ? state : { stats: null, done: 0 };
}

interface Paint { rows: readonly Row[]; enc: string; range: Range | null; log: boolean; zero: ZeroMode; lut: Lut; view: View; content: Size; box: Size }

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
  const { rows, enc, range, log, zero, lut } = p;
  if (c1 <= c0 || r1 <= r0 || !range) return;
  // A value's colour index in the table; -1: not drawn.
  const idx = (v: number) => {
    const t = norm(v, range, log, zero);
    return t === t ? Math.round(t * LUT) : -1;
  };
  const S = p.view.scale * dpr, X = p.view.x * dpr, Y = p.view.y * dpr;
  if (S < 4) {
    // Small cells: one pixel per cell, scaled (smoothly when shrinking).
    const w = c1 - c0, h = r1 - r0;
    const { canvas: off, img, buf } = scratchImage(w, h);
    for (let r = r0; r < r1; r++) {
      const row = rows[r];
      if (!row) continue;
      const vals = decodedRow(row, enc).vals;
      const end = Math.min(c1, vals.length);
      const base = (r - r0) * w - c0;
      for (let c = c0; c < end; c++) {
        const i = idx(vals[c]);
        if (i >= 0) buf[base + c] = lut.px[i];
      }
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
  const fills = new Map<number, Path2D>();
  const text = p.view.scale >= 14; // as the pixel view's character level
  const labels: { x: number; y: number; w: number; h: number; v: number; i: number }[] = [];
  for (let r = r0; r < r1; r++) {
    const row = rows[r];
    if (!row) continue;
    const vals = decodedRow(row, enc).vals;
    const end = Math.min(c1, vals.length);
    const y = ys[r - r0], hh = ys[r - r0 + 1] - y;
    for (let c = c0; c < end; c++) {
      const i = idx(vals[c]);
      if (i < 0) continue;
      const x = xs[c - c0], ww = xs[c - c0 + 1] - x;
      let q = fills.get(i);
      if (!q) { q = new Path2D(); fills.set(i, q); }
      q.rect(x, y, ww, hh);
      if (text) labels.push({ x, y, w: ww, h: hh, v: vals[c], i });
    }
  }
  for (const [i, q] of fills) { ctx.fillStyle = lut.css[i]; ctx.fill(q); }
  if (labels.length === 0) return;
  // The value where it fits: smaller for longer values, none below 9 px.
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  for (const l of labels) {
    const t = cellText(l.v);
    const size = Math.floor(Math.min(l.h * 0.55, (l.w * 0.9) / (t.length * 0.62)));
    if (size < 9 * dpr) continue;
    ctx.font = `400 ${size}px "Source Code Pro", ui-monospace, monospace`;
    ctx.fillStyle = contrast(lut.rgb[l.i]);
    ctx.fillText(t, l.x + l.w / 2, l.y + l.h / 2);
  }
}

/** The heat view's choices, for an export: each frame is coloured as the view would colour it. */
export interface HeatLook { log: boolean; perFrame: boolean; zeroPick: ZeroMode | null; run: Stats | null }

/** How a frame is coloured under the view's choices: the header in force, its zero, range and scale. */
function heatPaintOf(frame: Shown, look: HeatLook) {
  const header = frame.heat;
  const enc = frame.enc ?? "u1";
  const zero: ZeroMode = look.zeroPick ?? header?.zero ?? "clear";
  const range = pickRange({ header, zero, perFrame: look.perFrame, frame: frameStats(frame.rows, enc), run: look.run });
  return { rows: frame.rows, enc, range, log: look.log, zero, lut: lutOf(header?.scale ?? "gyr") };
}

/** A frame drawn for an export (exportdraw.ts): into canvas, box pixels, as the view draws it at that scale. */
export function drawHeatExport(canvas: HTMLCanvasElement, frame: Shown, look: HeatLook, content: Size, view: View, box: Size) {
  paint(canvas, { ...heatPaintOf(frame, look), view, content, box }, 1);
}

/** A frame's drawn cells: those with a colour (clear zeros, NaN and Inf are not drawn). */
export function heatBounds(frame: Shown, look: HeatLook): Rect | null {
  const p = heatPaintOf(frame, look);
  const range = p.range;
  if (!range) return null;
  const vals = p.rows.map((r) => decodedRow(r, p.enc).vals);
  return inkBounds(vals.length, (r) => vals[r].length, (r, c) => !Number.isNaN(norm(vals[r][c], range, p.log, p.zero)));
}

/** A range end, short. */
function endLabel(v: number): string {
  return Number.isInteger(v) ? String(v) : String(Number(v.toPrecision(4)));
}

/**
 * A heat frame on a canvas, zoomed and panned (zoompan.tsx), with the
 * range controls, the legend and the value under the pointer. content: the
 * file's largest frame in cells.
 */
export function HeatView(props: { data: Frames; frame: Shown; content: Size; lookRef?: { current: HeatLook | null } }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const { data, frame, content } = props;
  const vp = useViewport(content);
  const header = frame.heat;
  const enc = frame.enc ?? "u1";
  const [perFrame, setPerFrame] = useState(false);
  const [log, setLog] = useState(false);
  const [zeroPick, setZeroPick] = useState<ZeroMode | null>(null); // null: the header's
  const zero: ZeroMode = zeroPick ?? header?.zero ?? "clear";
  const scan = useRunScan(data);
  const fixed = header?.min !== undefined && header?.max !== undefined;
  const fstats = useMemo(() => frameStats(frame.rows, enc), [frame, enc]);
  const run = useMemo(() => (scan.stats ? wholeRun(scan.stats, zeroPick) : null), [scan.stats, zeroPick]);
  const range = pickRange({ header, zero, perFrame, frame: fstats, run });
  const lut = lutOf(header?.scale ?? "gyr");
  const rangeKey = range ? `${range.lo}:${range.hi}` : "";
  // The choices, for an export of what is shown.
  const lookRef = props.lookRef;
  useLayoutEffect(() => {
    if (lookRef) lookRef.current = { log, perFrame, zeroPick, run };
  }, [lookRef, log, perFrame, zeroPick, run]);
  useLayoutEffect(() => {
    if (canvas.current && vp.box.w > 0) paint(canvas.current, { rows: frame.rows, enc, range, log, zero, lut, view: vp.view, content, box: vp.box });
    // range by value: a new object each render
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [frame, enc, rangeKey, log, zero, lut, vp.view, content, vp.box]);
  const [hover, setHover] = useState<{ r: number; c: number } | null>(null);
  const onMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const b = e.currentTarget.getBoundingClientRect();
    const c = Math.floor((e.clientX - b.left - vp.view.x) / vp.view.scale);
    const r = Math.floor((e.clientY - b.top - vp.view.y) / vp.view.scale);
    setHover(r >= 0 && c >= 0 && r < content.h && c < content.w ? { r, c } : null);
  };
  let tip = "";
  if (hover) {
    const row = frame.rows[hover.r];
    const vals = row ? decodedRow(row, enc).vals : null;
    const v = vals && hover.c < vals.length ? vals[hover.c] : undefined;
    const what = v === undefined ? "no cell" : exactValue(v, enc) + (v === 0 && zero === "clear" ? " (clear)" : Number.isFinite(v) ? "" : " (not drawn)");
    tip = `row ${hover.r} · col ${hover.c}: ${what}`;
  }
  const height = vp.box.w > 0 ? Math.round(Math.min(drawHeight(), Math.max(160, (vp.box.w * content.h) / content.w))) : 240;
  const scanning = !fixed && !perFrame && !scan.stats;
  return (
    <div className="pixel-view">
      <ZoomBar vp={vp} what="drawing" oneToOne="one pixel per cell" scale={`${scaleLabel(vp.view.scale)} per cell`} />
      <div className="tabs">
        <button className={"link-btn" + (perFrame && !fixed ? " on" : "")} disabled={fixed} onClick={() => setPerFrame(!perFrame)}
          title={fixed ? "the file fixes the range (min and max in its heat line)" : "scale each frame by its own values, not the whole run's"}>[per frame]</button>
        <button className={"link-btn" + (log ? " on" : "")} onClick={() => setLog(!log)} title="log scale: log(1 + v - min)">[log]</button>
        <button className="link-btn" onClick={() => setZeroPick(zero === "clear" ? "scale" : "clear")}
          title={"0 cells: clear (not drawn) or on the scale; the file says " + (header?.zero ?? "clear")}>[zero: {zero}]</button>
      </div>
      <div ref={vp.ref} className="pixel-box" style={{ height }} tabIndex={0} onPointerMove={onMove} onPointerLeave={() => setHover(null)}
        aria-label="heat view: wheel or + and - zoom, drag pans, 0 fits, 1 is one pixel per cell">
        <canvas ref={canvas} />
      </div>
      <div className="pixel-legend heat-legend">
        {range ? (
          <span>
            <code>{endLabel(range.lo)}</code>
            <i className="heat-bar" style={{ background: gradientCss(header?.scale ?? "gyr") }} />
            <code>{endLabel(range.hi)}</code>
          </span>
        ) : <span className="muted">no values to draw</span>}
        {range?.fixed && <span className="muted">fixed by the file</span>}
        {perFrame && !fixed && <span className="muted">per frame</span>}
        {scanning && <span className="muted">this frame's range: scanning the run {scan.done}/{data.frames.length}</span>}
        {log && <span className="muted">log</span>}
        {zero === "clear" && <span className="muted">0: clear</span>}
        <span className="heat-tip">{tip}</span>
      </div>
    </div>
  );
}
