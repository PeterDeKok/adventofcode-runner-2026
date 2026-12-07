import { useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "./api";
import { DRAW_MAX, isHeatFile, nearestX, parseData, sortedSeries, thinLine, ticks, type Frames, type Points } from "./viz";
import { fileView } from "./runtab";
import { fileNotes, frameCounter, FrameModel, type Shown } from "./framemodel";
import { exportSteps, Timeline, type MarkLayer } from "./marks";
import { drawingGrids, exportBlocked, type ExportCtx } from "./exportmodel";
import { heatStill, pixelStill, readTheme, textStill, type Movie, type Still } from "./exportdraw";
import { ExportButtons } from "./exportdialog";
import type { HeatLook } from "./heatview";
import { autoMode, CharIndex, loadMode, saveMode, type DrawMode } from "./pixels";
import { PixelView } from "./pixelview";
import { HeatView } from "./heatview";
import { frameGrid, type TextGrid } from "./textgrid";
import { TextView } from "./textview";
import { gridMasker } from "./publicmode";
import { Covered, usePublic } from "./publicview";

// Categorical order, validated for the dark surface (dataviz reference
// palette, dark steps): identity follows the series, never its rank.
const SERIES = ["#3987e5", "#d95926", "#199e70", "#c98500", "#d55181", "#0ca30c", "#9085e9", "#e66767"];

function size(n: number): string {
  return n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KiB` : `${(n / (1 << 20)).toFixed(1)} MiB`;
}

/** A run's AOC_OUT files: where to load them from (base URL), the folder on disk, and the names. */
export interface FileList { base: string; dir?: string; files: { name: string; size: number }[] }

/** The run's files list, loaded when it wrote any (count > 0): null while loading or without files. */
export function useRunFiles(api: Api | undefined, day: number | undefined, id: string, count: number): { list: FileList | null; err: string | null } {
  const [list, setList] = useState<FileList | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    setList(null);
    setErr(null);
    if (!api || !day || count <= 0) return;
    let live = true;
    api.runFiles(day, id).then((l) => { if (live) setList(l); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [api, day, id, count]);
  return { list, err };
}

/**
 * One file's tab: frames play in the player, points draw as a chart,
 * images and pages show from the files origin (sandboxed, no network),
 * text shows as text; anything else is reached through [open ↗] and the
 * copied path.
 */
export function FileTab(props: { api: Api; day: number; id: string; name: string; list: FileList; ctx?: ExportCtx }) {
  const { api, day, id, name, list } = props;
  const view = fileView(name);
  const big = (list.files.find((f) => f.name === name)?.size ?? 0) > DRAW_MAX;
  const [text, setText] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    setText(null);
    setErr(null);
    if ((view !== "data" && view !== "text") || big) return;
    api.runFile(day, id, name).then((t) => { if (live) setText(t); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [api, day, id, name, view, big]);
  const data = useMemo(() => (view === "data" && text !== null ? parseData(text) : null), [text, view]);
  const pub = !!usePublic();
  if (err) return <div className="bad">{name}: {err}</div>;
  if (big) return <div className="muted">{name} is too big to draw here ({size(DRAW_MAX)} at most): [open ↗] or copy its path</div>;
  if (view === "image") return list.base ? <Covered on={pub} what="an image your run drew"><img className="file-image" src={list.base + name} alt={name} /></Covered> :<div className="muted">no files origin to show it from</div>;
  if (view === "page") {
    // The page's own origin already sandboxes it (CSP); the iframe adds the same.
    return list.base ? <Covered on={pub} what="a page your run wrote"><iframe className="page-frame" title={name} src={list.base + name} sandbox="allow-scripts" referrerPolicy="no-referrer" /></Covered> :<div className="muted">no files origin to show it from</div>;
  }
  if (view === "none") return <div className="muted">no viewer for this kind of file here: [open ↗] opens it, or copy its path</div>;
  if (text === null) return <div className="muted">loading {name}…</div>;
  if (view === "text") return <pre className="snippet out-text">{text || "(empty)"}</pre>;
  if (!data && isHeatFile(text)) return <div className="muted">a heat file with no frames: nothing was drawn to it</div>;
  if (!data) return <div className="muted">not a known shape: one JSON object per line, either {"{\"x\": 1, \"y\": 2, \"series\": \"name\"}"} or {"{\"frame\": [\"row\", …], \"label\": \"…\"}"}</div>;
  return (
    <div className="data-view">
      {data.kind === "points" ? <Covered on={pub} what="a chart of values from your input"><PointsChart data={data} /></Covered> : <FramesPlayer data={data} name={name} ctx={props.ctx} />}
      {data.skipped > 0 && <div className="muted">{data.skipped} line(s) skipped</div>}
    </div>
  );
}

/**
 * One line per series, shared axes; hover shows the values at an x. Big
 * series stay quick: sorted and thinned to the chart's width once per
 * file (thinLine keeps every peak), hover finds its points by binary
 * search, and only the hover marks redraw as the mouse moves.
 */
export function PointsChart(props: { data: Points }) {
  const W = 760, H = 280, L = 56, T = 12, B = 28;
  const [hover, setHover] = useState<number | null>(null);
  const g = useMemo(() => {
    const series = props.data.series.slice(0, SERIES.length).filter((s) => s.points.length > 0).map((s) => ({ name: s.name, ...sortedSeries(s.points) }));
    const R = series.length > 1 && series.length <= 4 ? 90 : 16;
    let minX = Infinity, maxX = -Infinity, minY = 0, maxY = -Infinity;
    for (const s of series) {
      minX = Math.min(minX, s.x0); maxX = Math.max(maxX, s.x1);
      minY = Math.min(minY, s.y0); maxY = Math.max(maxY, s.y1);
    }
    const xt = ticks(minX, maxX), yt = ticks(minY, maxY);
    const x0 = Math.min(xt[0], minX), x1 = Math.max(xt[xt.length - 1], maxX);
    const y0 = Math.min(yt[0], minY), y1 = Math.max(yt[yt.length - 1], maxY);
    const sx = (v: number) => L + ((v - x0) / (x1 - x0 || 1)) * (W - L - R);
    const sy = (v: number) => H - B - ((v - y0) / (y1 - y0 || 1)) * (H - T - B);
    const fmt = (v: number) => (Math.abs(v) >= 1e6 ? v.toExponential(2) : String(Number(v.toPrecision(6))));
    const lines = (
      <>
        {yt.map((v) => (
          <g key={"y" + v}>
            <line x1={L} x2={W - R} y1={sy(v)} y2={sy(v)} className="grid" />
            <text x={L - 6} y={sy(v) + 4} textAnchor="end" className="axis">{fmt(v)}</text>
          </g>
        ))}
        {xt.map((v) => <text key={"x" + v} x={sx(v)} y={H - 8} textAnchor="middle" className="axis">{fmt(v)}</text>)}
        {series.map((s, i) => {
          const last = s.pts[s.pts.length - 1];
          const shown = thinLine(s.pts, x0, x1, Math.ceil(W - L - R));
          return (
            <g key={s.name}>
              <polyline fill="none" stroke={SERIES[i]} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round"
                points={shown.map((p) => `${sx(p[0]).toFixed(1)},${sy(p[1]).toFixed(1)}`).join(" ")} />
              {s.pts.length === 1 && <circle cx={sx(s.pts[0][0])} cy={sy(s.pts[0][1])} r={4} fill={SERIES[i]} />}
              {series.length > 1 && series.length <= 4 && (
                <text x={sx(last[0]) + 6} y={sy(last[1]) + 4} className="label">{s.name || "(unnamed)"}</text>
              )}
            </g>
          );
        })}
      </>
    );
    return { series, R, x0, x1, sx, sy, fmt, lines };
  }, [props.data]);
  const { series, R, x0, x1, sx, sy, fmt } = g;
  if (series.length === 0) return <div className="chart muted">no points to draw</div>;
  const atX = hover === null ? [] : series.map((s) => nearestX(s.pts, hover));
  return (
    <div className="chart">
      {series.length > 1 && (
        <div className="legend">
          {series.map((s, i) => <span key={s.name}><i style={{ background: SERIES[i] }} /> {s.name || "(unnamed)"}</span>)}
          {props.data.series.length > SERIES.length && <span className="muted">+{props.data.series.length - SERIES.length} more not drawn</span>}
        </div>
      )}
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`line chart of ${series.map((s) => s.name || "values").join(", ")}`}
        onMouseMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          const px = ((e.clientX - r.left) / r.width) * W;
          setHover(x0 + ((px - L) / (W - L - R)) * (x1 - x0));
        }}
        onMouseLeave={() => setHover(null)}>
        {g.lines}
        {hover !== null && atX.length > 0 && (
          <g>
            <line x1={sx(atX[0][0])} x2={sx(atX[0][0])} y1={T} y2={H - B} className="crosshair" />
            {atX.map((p, i) => <circle key={i} cx={sx(p[0])} cy={sy(p[1])} r={4} fill={SERIES[i]} stroke="var(--panel)" strokeWidth={2} />)}
          </g>
        )}
      </svg>
      {hover !== null && atX.length > 0 && (
        <div className="tip">
          x {fmt(atX[0][0])}: {atX.map((p, i) => <span key={i}> <i style={{ background: SERIES[i] }} /> {series[i].name || "y"} {fmt(p[1])}</span>)}
        </div>
      )}
    </div>
  );
}

const themeFg = () => readTheme().fg;

/**
 * Frames (rows of text) played as an animation, rebuilt from the file's
 * compact lines as they are shown; as text, or as pixels (automatically
 * for big drawings; the choice is remembered per drawing name). A heat
 * file is numbers, not text: always the heat view, no text view.
 *
 * Frames play along their timeline (marks.ts): a frame lasts its hold,
 * one tick (1000/fps ms) unless the file says otherwise. While playing,
 * the moment advances every animation frame, so fading marks fade
 * smoothly; paused, the player shows the moment frame i starts.
 */
export function FramesPlayer(props: { data: Frames; name?: string; ctx?: ExportCtx }) {
  const { data, name } = props;
  const model = useMemo(() => new FrameModel(data), [data]);
  const index = useMemo(() => new CharIndex(data.chars), [data]);
  const content = useMemo(() => ({ w: Math.max(1, data.width), h: Math.max(1, data.height) }), [data]);
  const [mode, setModeState] = useState<DrawMode>(() => (name && loadMode(name)) || autoMode(data));
  const setMode = (m: DrawMode) => { if (name) saveMode(name, m); setModeState(m); };
  const count = model.length;
  const [i, setI] = useState(count - 1);
  const [playing, setPlaying] = useState(false);
  const [fps, setFps] = useState(10);
  const tl = useMemo(() => new Timeline(data.frames, fps), [data, fps]);
  const hasMarks = useMemo(() => data.frames.some((x) => x.marks), [data]);
  // While playing, the moment on the timeline (ms) when marks fade; otherwise null: the moment frame i starts.
  const [t, setT] = useState<number | null>(null);
  const iRef = useRef(i);
  iRef.current = i;
  useEffect(() => {
    if (!playing) return;
    if (iRef.current >= count - 1) { setPlaying(false); return; }
    let now = tl.start[iRef.current], last = performance.now(), raf = 0;
    const step = (ts: number) => {
      now += Math.min(250, Math.max(0, ts - last)); // a hidden tab pauses the clock rather than leaping on
      last = ts;
      const k = tl.indexAt(now);
      if (k >= count - 1) { setI(count - 1); setPlaying(false); return; }
      setI(k);
      if (tl.fades) setT(now);
      raf = requestAnimationFrame(step);
    };
    raf = requestAnimationFrame(step);
    return () => { cancelAnimationFrame(raf); setT(null); };
  }, [playing, tl, count]);
  const f = useMemo(() => model.frame(i), [model, i]);
  const layers = useMemo(() => (hasMarks ? tl.layers(i, t ?? tl.start[i]) : undefined), [hasMarks, tl, i, t]);
  // Public mode: the text faked cell by cell, colours kept (publicmode.ts gridMasker).
  const pub = usePublic();
  const mask = useMemo(() => (pub ? gridMasker(pub) : null), [pub]);
  const grid = useMemo(() => (mask ? mask(frameGrid(f)) : frameGrid(f)), [f, mask]);
  const notes = useMemo(() => fileNotes(props.data), [props.data]);

  // Export: the frame shown (its marks as they are now), in the view shown,
  // and all frames along the timeline at the player's pace, with in-between
  // stills a tick apart where marks fade (marks.ts exportSteps).
  // Text carries public mode's fakes (drawingGrids) and no labels (real
  // text next to fakes); pixels and heat are covered then, so not exported.
  const view = data.heat ? "heat" : mode === "pixels" ? "pixels" : "text";
  const blocked = exportBlocked(!!pub, view);
  const heatLook = useRef<HeatLook | null>(null);
  const exportCtx = useMemo(() => ({ ...props.ctx, name: name ?? "drawing" }), [props.ctx, name]);
  const placeOf = (s: Shown): [string, string] => [frameCounter(s, count), `frame-${s.n ?? s.index + 1}`];
  const stillOf = (s: Shown, g: TextGrid | null, ml?: readonly MarkLayer[]): Still => {
    const [where, tag] = placeOf(s);
    if (view === "text") return textStill(g ?? frameGrid(s), content, where, tag, themeFg, undefined, ml, pub ? undefined : s.labels);
    if (view === "pixels") return pixelStill(s, index, content, where, tag, ml);
    return heatStill(s, () => heatLook.current, content, where, tag);
  };
  const still = useMemo(() => (blocked ? null : stillOf(f, grid, layers)), [f, grid, layers, view, blocked, index, content, count, pub]);
  const movie = useMemo(() => {
    if (blocked || count < 2) return undefined;
    return (): Movie => {
      const m = new FrameModel(data);
      const grids = drawingGrids(m, pub);
      const ov = { current: null };
      const line = new Timeline(data.frames, fps);
      const steps = exportSteps(line);
      return {
        times: steps.times, last: steps.last,
        at(k) {
          const fi = steps.frame[k];
          const s = m.frame(fi);
          const ml = hasMarks ? line.layers(fi, steps.times[k]) : undefined;
          if (view !== "text") return stillOf(s, null, ml);
          const [where, tag] = placeOf(s);
          return textStill(grids(fi), content, where, tag, themeFg, ov, ml, pub ? undefined : s.labels);
        },
      };
    };
  }, [blocked, count, data, pub, fps, view, index, content, hasMarks]);
  return (
    <div className="replay">
      <div className="tabs">
        <button className="link-btn" onClick={() => { if (i >= count - 1) setI(0); setPlaying(!playing); }}>[{playing ? "pause" : "play"}]</button>
        <button className="link-btn" onClick={() => { setPlaying(false); setI(Math.max(0, i - 1)); }}>[◀]</button>
        <button className="link-btn" onClick={() => { setPlaying(false); setI(Math.min(count - 1, i + 1)); }}>[▶]</button>
        <select aria-label="frames per second" value={fps} onChange={(e) => setFps(Number(e.target.value))}>
          {[2, 5, 10, 20, 50].map((v) => <option key={v} value={v}>{v}/s</option>)}
        </select>
        {!data.heat && <>
          <button className={"link-btn" + (mode === "text" ? " on" : "")} onClick={() => setMode("text")} title="the frame as text">[text]</button>
          <button className={"link-btn" + (mode === "pixels" ? " on" : "")} onClick={() => setMode("pixels")} title="one cell per character, coloured">[pixels]</button>
        </>}
        <ExportButtons still={still} movie={movie} ctx={exportCtx} blocked={blocked} />
        <span className="muted"><span className="replay-frame">{frameCounter(f, count)}</span>{f.label ? ` · ${pub ? pub.text(f.label) : f.label}` : ""}</span>
      </div>
      {notes.thinned && <div className="muted">{notes.thinned}</div>}
      {notes.open && <div className="warn">{notes.open}</div>}
      <input className="replay-pos" type="range" min={0} max={count - 1} value={i} aria-label="frame"
        onChange={(e) => { setPlaying(false); setI(Number(e.target.value)); }} />
      {data.heat ? (
        <Covered on={!!pub} what="a heat map of values from your input"><HeatView data={data} frame={f} content={content} lookRef={heatLook} name={name} /></Covered>
      ) : mode === "pixels" ? (
        <Covered on={!!pub} what="a drawing of your input ([text] shows it faked)"><PixelView frame={f} index={index} content={content} marks={layers} name={name} /></Covered>
      ) : (
        <TextView grid={grid} content={content} what="drawing" marks={layers} labels={pub ? undefined : f.labels} name={name} />
      )}
    </div>
  );
}
