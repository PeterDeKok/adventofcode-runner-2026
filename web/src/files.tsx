import { useEffect, useMemo, useState, type ReactNode } from "react";
import type { Api } from "./api";
import { drawCandidates, drawings, nearestX, parseData, sortedSeries, thinLine, ticks, type Drawing, type Frames, type Points } from "./viz";
import { fileNotes, frameCounter, FrameModel } from "./framemodel";
import { autoMode, CharIndex, loadMode, saveMode, type DrawMode } from "./pixels";
import { PixelView } from "./pixelview";
import { HeatView } from "./heatview";
import { frameGrid } from "./textgrid";
import { TextView } from "./textview";

// Categorical order, validated for the dark surface (dataviz reference
// palette, dark steps): identity follows the series, never its rank.
const SERIES = ["#3987e5", "#d95926", "#199e70", "#c98500", "#d55181", "#0ca30c", "#9085e9", "#e66767"];

const imageExt = /\.(png|jpe?g|gif|webp|svg|avif|bmp)$/i;
const pageExt = /\.html?$/i;
const dataExt = /\.(jsonl|ndjson)$/i;

function size(n: number): string {
  return n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KiB` : `${(n / (1 << 20)).toFixed(1)} MiB`;
}

interface FileList { base: string; files: { name: string; size: number }[] }

/**
 * The run's drawings, loaded when it wrote files (count > 0): null while
 * loading or when there are none to look at, so the details only switch to
 * the draw tab once there is something to play.
 */
export function useDrawings(api: Api | undefined, day: number | undefined, id: string, count: number): Drawing[] | null {
  const [got, setGot] = useState<Drawing[] | null>(null);
  useEffect(() => {
    setGot(null);
    if (!api || !day || count <= 0) return;
    let live = true;
    (async () => {
      const list = await api.runFiles(day, id);
      const names = drawCandidates(list.files);
      const texts = await Promise.all(names.map(async (name) => ({ name, text: await api.runFile(day, id, name) })));
      if (live) setGot(drawings(texts));
    })().catch(() => { /* the files list says what went wrong */ });
    return () => { live = false; };
  }, [api, day, id, count]);
  return got && got.length > 0 ? got : null;
}

/**
 * The draw tab: one player per frames file, then one chart per points
 * file (the same chart as the files list's [draw]), each under its name.
 */
export function DrawPanel(props: { drawings: Drawing[] }): ReactNode {
  return (
    <div className="draw-panel">
      {props.drawings.map((d) => {
        const skipped = d.data.skipped > 0 ? ` · ${d.data.skipped} line(s) skipped` : "";
        if (d.data.kind === "points") {
          const n = d.data.series.reduce((a, s) => a + s.points.length, 0);
          const k = d.data.series.length;
          return (
            <div key={d.name} className="drawing chart-drawing">
              <div className="muted"><code>{d.name}</code> · chart · {n} point{n === 1 ? "" : "s"}{k > 1 ? ` · ${k} series` : ""}{skipped}</div>
              <PointsChart data={d.data} />
            </div>
          );
        }
        const frames = d.data.frames.length;
        return (
          <div key={d.name} className="drawing">
            <div className="muted"><code>{d.name}</code> · {frames} frame{frames === 1 ? "" : "s"}{skipped}</div>
            <FramesPlayer data={d.data} name={d.name} />
          </div>
        );
      })}
    </div>
  );
}

/**
 * What a run wrote to AOC_OUT. Images and pages load from the files origin
 * (sandboxed, no network); data files in a known shape are drawn here.
 */
export function RunFiles(props: { api: Api; day: number; id: string; cut?: boolean; note?: string }) {
  const { api, day, id } = props;
  const [list, setList] = useState<FileList | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    setList(null);
    api.runFiles(day, id).then((l) => { if (live) setList(l); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [api, day, id]);
  if (err) return <div className="bad">files: {err}</div>;
  if (!list) return <div className="muted">loading files…</div>;
  const images = list.files.filter((f) => imageExt.test(f.name));
  return (
    <div className="run-files">
      <div className="muted">files from $AOC_OUT{props.note ? ` (${props.note})` : props.cut ? " (some were dropped: over 1000 files or 64 MiB, or links)" : ""}</div>
      {images.length > 0 && list.base && (
        <div className="thumbs">
          {images.map((f) => (
            <a key={f.name} href={list.base + f.name} target="_blank" rel="noopener noreferrer" title={f.name}>
              <img src={list.base + f.name} alt={f.name} loading="lazy" />
            </a>
          ))}
        </div>
      )}
      <table className="file-table">
        <tbody>
          {list.files.map((f) => (
            <tr key={f.name}>
              <td><code>{f.name}</code></td>
              <td className="num muted">{size(f.size)}</td>
              <td>
                {pageExt.test(f.name) && <button className="link-btn" onClick={() => setOpen(open === f.name ? null : f.name)}>[{open === f.name ? "hide" : "show"}]</button>}
                {dataExt.test(f.name) && <button className="link-btn" onClick={() => setOpen(open === f.name ? null : f.name)}>[{open === f.name ? "hide" : "draw"}]</button>}
                {list.base && <a className="link-btn" href={list.base + f.name} target="_blank" rel="noopener noreferrer">[open ↗]</a>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {open && pageExt.test(open) && list.base && (
        // The page's own origin already sandboxes it (CSP); the iframe adds the same.
        <iframe className="page-frame" title={open} src={list.base + open} sandbox="allow-scripts" referrerPolicy="no-referrer" />
      )}
      {open && dataExt.test(open) && <DataView api={api} day={day} id={id} name={open} />}
    </div>
  );
}

function DataView(props: { api: Api; day: number; id: string; name: string }) {
  const [text, setText] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const { api, day, id, name } = props;
  useEffect(() => {
    let live = true;
    api.runFile(day, id, name).then((t) => { if (live) setText(t); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [api, day, id, name]);
  const data = useMemo(() => (text === null ? null : parseData(text)), [text]);
  if (err) return <div className="bad">{err}</div>;
  if (text === null) return <div className="muted">loading…</div>;
  if (!data) return <div className="muted">not a known shape: one JSON object per line, either {"{\"x\": 1, \"y\": 2, \"series\": \"name\"}"} or {"{\"frame\": [\"row\", …], \"label\": \"…\"}"}</div>;
  return (
    <div className="data-view">
      {data.kind === "points" ? <PointsChart data={data} /> : <FramesPlayer data={data} name={name} />}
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

/**
 * Frames (rows of text) played as an animation, rebuilt from the file's
 * compact lines as they are shown; as text, or as pixels (automatically
 * for big drawings; the choice is remembered per drawing name). A heat
 * file is numbers, not text: always the heat view, no text view.
 */
export function FramesPlayer(props: { data: Frames; name?: string }) {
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
  useEffect(() => {
    if (!playing) return;
    if (i >= count - 1) { setPlaying(false); return; }
    const t = setTimeout(() => setI((x) => x + 1), 1000 / fps);
    return () => clearTimeout(t);
  }, [playing, i, fps, count]);
  const f = useMemo(() => model.frame(i), [model, i]);
  const grid = useMemo(() => frameGrid(f), [f]);
  const notes = useMemo(() => fileNotes(props.data), [props.data]);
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
        <span className="muted"><span className="replay-frame">{frameCounter(f, count)}</span>{f.label ? ` · ${f.label}` : ""}</span>
      </div>
      {notes.thinned && <div className="muted">{notes.thinned}</div>}
      {notes.open && <div className="warn">{notes.open}</div>}
      <input className="replay-pos" type="range" min={0} max={count - 1} value={i} aria-label="frame"
        onChange={(e) => { setPlaying(false); setI(Number(e.target.value)); }} />
      {data.heat ? (
        <HeatView data={data} frame={f} content={content} />
      ) : mode === "pixels" ? (
        <PixelView frame={f} index={index} content={content} />
      ) : (
        <TextView grid={grid} content={content} what="drawing" />
      )}
    </div>
  );
}
