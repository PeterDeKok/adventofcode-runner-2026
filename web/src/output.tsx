import { clampPos, defaultPace, frameAt, frameIndexes, paces, splitFrames, step, termSize } from "./replay";
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import type { Chunk, OutputView } from "./api";
import { parseAnsi, parseLogLine, type LogLine } from "./ansi";
import { Term } from "./term";
import { screenGrid } from "./textgrid";
import { TextView } from "./textview";
import type { Start } from "./zoompan";
import { cutNote, indexNotes } from "./outtail";
import { shownTab, STREAM_TABS, type Tab } from "./runtab";
import { replaySchedule, type ExportCtx } from "./exportmodel";
import { readTheme, textStill, type Movie } from "./exportdraw";
import { ExportButtons } from "./exportdialog";
import { LiveLog, pageLines, PagedSource, type LineSource, type PageIndex } from "./outview";
import { css, OutViewer } from "./outviewer";

export { css };

/** Text with ANSI colours rendered (other escape sequences dropped). */
export function AnsiText(props: { text: string; className?: string }) {
  const { segments } = useMemo(() => parseAnsi(props.text), [props.text]);
  return (
    <>
      {segments.map((s, i) => {
        const st = css(s.style);
        return st ? <span key={i} style={st} className={props.className}>{s.text}</span> : <span key={i} className={props.className}>{s.text}</span>;
      })}
    </>
  );
}


const levelClass = (l: string) => (/err|fatal|panic|crit/.test(l) ? "bad" : /warn/.test(l) ? "warn" : /debug|trace/.test(l) ? "muted" : "");

/** A tab of the run details beyond the output's: one per AOC_OUT file; lead: before the output's (a profile run's profile tab). */
export interface ExtraTab { tab: Tab; label: string; title?: string; lead?: boolean }

/**
 * How the details read a run's recording in pages (the day's runs; App
 * provides it). Without it, the whole recording is loaded and drawn from
 * memory.
 */
export interface OutputPages {
  index(id: string, view: OutputView): Promise<PageIndex>;
  page(id: string, view: OutputView, k: number, v: string): Promise<string>;
  search(id: string, view: OutputView, q: string, from: number, prev: boolean, v: string): Promise<number>;
}
export const OutputPagesCtx = createContext<OutputPages | null>(null);

/** How much of the output's end the logs tab reads (its last pages). */
const logsBytes = 2 << 20;

const VIEW: Record<"output" | "stdout" | "stderr", OutputView> = { output: "all", stdout: "out", stderr: "err" };

/** One view of a recording as a line source: paged from the daemon, or (no pages) from the chunks in memory. */
function useViewSource(id: string, view: OutputView, on: boolean, pages: OutputPages | null, chunks: Chunk[] | null): { src: LineSource | null; idx: PageIndex | null; err: string } {
  const [got, setGot] = useState<{ key: string; src: LineSource; idx: PageIndex | null } | null>(null);
  const [err, setErr] = useState("");
  const [again, setAgain] = useState(0); // the recording changed: read its index again
  const key = `${id}\x00${view}`;
  useEffect(() => {
    if (!on || !pages) return;
    let live = true;
    setErr("");
    pages.index(id, view).then((idx) => {
      if (!live) return;
      const src = new PagedSource(idx, {
        page: (k) => pages.page(id, view, k, idx.v),
        search: (q, from, prev) => pages.search(id, view, q, from, prev, idx.v),
      });
      src.onError = (e) => { if (live && /changed/.test(String(e instanceof Error ? e.message : e))) setAgain((n) => n + 1); };
      setGot({ key, src, idx });
    }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [id, view, on, pages, key, again]);
  const mem = useMemo(() => {
    if (pages || !chunks) return null;
    const streams = view === "all" ? ["out", "err"] : view === "out" ? ["out"] : view === "err" ? ["err"] : ["build"];
    const log = new LiveLog(Infinity);
    for (const c of chunks) if (streams.includes(c.stream)) log.append(c.data);
    return log;
  }, [pages, chunks, view]);
  if (!pages) return { src: mem, idx: null, err: "" };
  return got && got.key === key ? { src: got.src, idx: got.idx, err } : { src: null, idx: null, err };
}

/**
 * A run's details tabs: what it printed (all of it, stdout, stderr), then
 * one tab per file it wrote (extra, drawn by renderExtra), then the
 * structured log lines and the replay when there is something for them.
 * The tab is the caller's (it stays picked across runs: runtab.ts).
 *
 * The text views draw the recording a screen at a time, read in pages
 * (OutputPagesCtx), whatever its size; the replay loads all of it, only
 * when it is opened.
 */
export function RunOutput(props: {
  id: string; load: (id: string) => Promise<Chunk[]>; hasOutput: boolean;
  tab: Tab; onTab: (t: Tab) => void;
  extra: ExtraTab[]; renderExtra: (t: Tab) => ReactNode;
  /** The right side of the tab row (copy path, open, close). */
  acts?: (t: Tab) => ReactNode;
  /** What an export says it shows (the run's year, day, part). */
  ctx?: ExportCtx;
}) {
  const pages = useContext(OutputPagesCtx);
  const [chunks, setChunks] = useState<Chunk[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [level, setLevel] = useState("");
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [buildOpen, setBuildOpen] = useState(false);
  const { id, load, hasOutput } = props;
  const wantChunks = hasOutput && (!pages || props.tab === "replay");
  useEffect(() => {
    let live = true;
    setChunks(null);
    setErr(null);
    if (!wantChunks) return;
    load(id).then((c) => { if (live) setChunks(c); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [id, load, wantChunks]);

  const textTab = props.tab === "output" || props.tab === "stdout" || props.tab === "stderr" ? props.tab : "output";
  const all = useViewSource(id, "all", hasOutput, pages, chunks);
  const shownView = useViewSource(id, VIEW[textTab], hasOutput && textTab !== "output", pages, chunks);
  const build = useViewSource(id, "build", hasOutput, pages, chunks);
  const text = textTab === "output" ? all : shownView;

  // The logs tab: structured lines in the output's end (its last pages).
  useEffect(() => {
    setLogs([]);
    const idx = all.idx;
    if (!hasOutput) return;
    let live = true;
    const parse = (t: string) => {
      const out: LogLine[] = [];
      for (const l of pageLines(t)) { const r = parseLogLine(l); if (r) out.push(r); }
      return out;
    };
    if (!pages) {
      if (chunks) setLogs(parse(chunks.filter((c) => c.stream === "out" || c.stream === "err").map((c) => c.data).join("").slice(-logsBytes)));
      return;
    }
    if (!idx || idx.pages.length === 0) return;
    const n = Math.max(1, Math.min(idx.pages.length, Math.ceil(logsBytes / Math.max(1, idx.bytes / idx.pages.length))));
    const ks = Array.from({ length: n }, (_, i) => idx.pages.length - n + i);
    Promise.all(ks.map((k) => pages.page(id, "all", k, idx.v))).then((ts) => { if (live) setLogs(parse(ts.join(""))); }, () => undefined);
    return () => { live = false; };
  }, [id, hasOutput, pages, chunks, all.idx]);

  const levels = useMemo(() => [...new Set(logs.map((l) => l.level).filter(Boolean))], [logs]);
  const writes = all.idx ? all.idx.writes : (chunks ?? []).filter((c) => c.stream === "err" || c.stream === "out").length;
  const replay = writes > 1;
  const notes = all.idx ? indexNotes(all.idx) : chunks ? [cutNote(chunks)].filter(Boolean) : [];
  const leads = props.extra.filter((e) => e.lead), files = props.extra.filter((e) => !e.lead);
  const available = [...leads.map((e) => e.tab), ...STREAM_TABS, ...files.map((e) => e.tab), ...(logs.length ? ["logs"] : []), ...(replay || props.tab === "replay" ? ["replay"] : [])];
  // While the output loads, a file tab the run has can already show.
  const loading = hasOutput && !all.src && !all.err && !err;
  const tab = loading && props.extra.some((e) => e.tab === props.tab) ? props.tab : shownTab(props.tab, available);
  const extraTab = props.extra.some((e) => e.tab === tab);
  const btn = (t: Tab, label: string, title?: string) => (
    <button key={t} className={"link-btn" + (tab === t ? " on" : "")} title={title} onClick={() => props.onTab(t)}>{label}</button>
  );
  const isText = tab === "output" || tab === "stderr" || tab === "stdout";
  const loadErr = err ?? (all.err || text.err || "");
  let body: ReactNode;
  if (extraTab) body = props.renderExtra(tab);
  else if (!hasOutput) body = <div className="muted">what it printed was not recorded</div>;
  else if (loadErr) body = <div className="bad">output: {loadErr}</div>;
  else if (tab === "replay") body = chunks ? <Replay chunks={chunks} ctx={props.ctx} /> : <div className="muted">loading the whole recording for the replay…</div>;
  else if (tab === "logs") {
    body = (
      <div className="logs">
        {levels.length > 1 && (
          <div className="tabs">
            <button className={"link-btn" + (level === "" ? " on" : "")} onClick={() => setLevel("")}>[all]</button>
            {levels.map((l) => <button key={l} className={"link-btn" + (level === l ? " on" : "")} onClick={() => setLevel(l)}>[{l}]</button>)}
          </div>
        )}
        <table className="log-table">
          <tbody>
            {logs.filter((l) => !level || l.level === level).map((l, i) => (
              <tr key={i}>
                {l.time !== undefined && <td className="muted">{l.time}</td>}
                <td className={levelClass(l.level)}>{l.level || "–"}</td>
                <td>{l.msg}</td>
                <td className="fields">{l.fields.map(([k, v]) => <span key={k}><span className="muted">{k}=</span>{v} </span>)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  } else if (isText && text.src) {
    const nothing = all.src && all.src.count === 0 && (build.src?.count ?? 0) === 0;
    body = <OutViewer source={text.src} height={420} empty={nothing ? "(nothing was printed)" : "(empty)"} />;
  } else body = <div className="muted">loading output…</div>;
  const sep = <span className="sep" aria-hidden="true">·</span>;
  return (
    <div className="run-output">
      <div className="dtabs">
        {leads.map((e) => <span key={e.tab} className="dtab-lead">{btn(e.tab, e.label, e.title)}<span className="sep bar" aria-hidden="true">│</span></span>)}
        {btn("output", "output")}{sep}{btn("stdout", "stdout")}{sep}{btn("stderr", "stderr")}
        {files.length > 0 && <span className="sep bar" aria-hidden="true">│</span>}
        {files.map((e, i) => <span key={e.tab} className="dtab-file">{i > 0 && sep}{btn(e.tab, e.label, e.title)}</span>)}
        {(logs.length > 0 || replay) && <span className="sep bar" aria-hidden="true">│</span>}
        {logs.length > 0 && btn("logs", `logs ${logs.length}`, logs.length && all.idx && all.idx.bytes > logsBytes ? "structured lines in the last 2 MiB of the output" : undefined)}
        {logs.length > 0 && replay && sep}
        {replay && btn("replay", "replay", "what it printed, played through a terminal (loads all of it)")}
        {notes.map((n) => <span key={n} className="warn">{n}</span>)}
        {props.acts && <span className="acts">{props.acts(tab)}</span>}
      </div>
      {build.src && build.src.count > 0 && !extraTab && (
        <details className="build-out" open={buildOpen} onToggle={(e) => setBuildOpen(e.currentTarget.open)}>
          <summary className="muted">build output</summary>
          {buildOpen && <OutViewer source={build.src} height={260} />}
        </details>
      )}
      {body}
    </div>
  );
}

// Writes between snapshots, for seeking: at least 200, at most ~50 snapshots
// (each copies the canvas, up to Term.MaxLines lines).
const snapEvery = (n: number) => Math.max(200, Math.ceil(n / 50));

// The replay's view to start in, as last picked with [fit] or [1:1]: fit unless 1:1 was.
const FIT_KEY = "aoc.replay.fit";
function loadStart(): Start {
  try { return localStorage.getItem(FIT_KEY) === "0" ? "actual" : "fit"; } catch { return "fit"; }
}
function saveStart(s: Start) {
  try { localStorage.setItem(FIT_KEY, s === "fit" ? "1" : "0"); } catch { /* this tab remembers */ }
}

const themeFg = () => readTheme().fg;

/** Where a replay is, for an export's caption and file name: ["frame 12/40", "frame-12"], or by write without frames. */
function placeOf(frames: number[], pos: number, n: number): [string, string] {
  const fa = frameAt(frames, pos, n);
  return fa ? [`frame ${fa.frame}/${fa.of}`, `frame-${fa.frame}`] : [`write ${pos}/${n}`, `write-${pos}`];
}

/**
 * Replays what a run printed through a terminal emulator: the screen at any
 * point of the recording, played at its own pace (long pauses shortened),
 * or stepped write by write or frame by frame (a frame starts where the
 * cursor goes home or the screen is cleared).
 */
export function Replay(props: { chunks: Chunk[]; ctx?: ExportCtx }) {
  const [streams, setStreams] = useState<"all" | "err" | "out">("all");
  // Steps: the writes, split at each frame start (one write often holds many).
  const writes = useMemo(() => splitFrames(props.chunks.filter((c) => (streams === "all" ? c.stream === "err" || c.stream === "out" : c.stream === streams))), [props.chunks, streams]);
  const frames = useMemo(() => frameIndexes(writes), [writes]);
  // Sized to the output: a grid taller than a 60-line window redraws in place.
  const size = useMemo(() => termSize(writes, frames), [writes, frames]);
  // Snapshots of the terminal before write k*every.
  const every = snapEvery(writes.length);
  const snaps = useMemo(() => {
    const t = new Term(size.cols, size.rows);
    const out: Term[] = [];
    writes.forEach((w, i) => {
      if (i % every === 0) out.push(t.clone());
      t.write(w.data);
    });
    return out;
  }, [writes, every, size]);
  const [rawPos, setPos] = useState(0); // writes applied
  // Switching to one stream shortens writes before the effect below resets
  // the position: clamp, or the screen reads past the end (a blank page).
  const pos = clampPos(rawPos, writes.length);
  const [playing, setPlaying] = useState(false);
  const [start] = useState(loadStart);
  const [paceKey, setPaceKey] = useState<string | null>(null); // null: the default for this output
  // One object per choice: a new one each render would restart the timer.
  const hasFrames = frames.length > 1;
  const pace = useMemo(() => paces.find((p) => p.value === paceKey)?.pace ?? defaultPace(hasFrames ? 2 : 0), [paceKey, hasFrames]);
  const paceValue = paceKey ?? (hasFrames ? "f10" : "t1");
  useEffect(() => { setPos(writes.length); setPlaying(false); }, [writes]);

  const screen = useMemo(() => {
    const k = Math.min(Math.floor(pos / every), snaps.length - 1);
    if (k < 0) return new Term(size.cols, size.rows);
    const t = snaps[k].clone();
    for (let i = k * every; i < pos; i++) t.write(writes[i].data);
    return t;
  }, [pos, snaps, writes, every, size]);

  // The screen as a grid: as wide as its widest line, as tall as it is.
  const lines = useMemo(() => screen.view(), [screen]);
  const grid = useMemo(() => screenGrid(lines), [lines]);
  const cols = useMemo(() => Math.max(1, ...lines.map((l) => l.length)), [lines]);
  const content = useMemo(() => ({ w: cols, h: Math.max(1, lines.length) }), [cols, lines.length]);

  const times = useMemo(() => writes.map((w) => w.at_ns), [writes]);
  useEffect(() => {
    if (!playing) return;
    const next = step(times, frames, pos, pace);
    if (!next) { setPlaying(false); return; }
    const t = setTimeout(() => setPos(next.pos), next.wait);
    return () => clearTimeout(t);
  }, [playing, pos, pace, times, frames]);

  // pos at a frame's first write shows the frame before it complete.
  const nextFrame = () => { setPlaying(false); setPos(frames.find((i) => i > pos) ?? writes.length); };
  const prevFrame = () => {
    setPlaying(false);
    const before = frames.filter((i) => i < pos);
    setPos(before.length ? before[before.length - 1] : 0);
  };
  const fa = frameAt(frames, pos, writes.length);

  // Export: the screen shown, and the whole replay at the pace picked (chunks
  // are what the page was given: in public mode already faked, publicApi).
  const exportCtx = useMemo(() => props.ctx ?? {}, [props.ctx]);
  const still = useMemo(() => {
    const [where, tag] = placeOf(frames, pos, writes.length);
    return textStill(grid, content, where, tag, themeFg);
  }, [grid, content, frames, pos, writes.length]);
  const movie = useMemo(() => {
    if (writes.length < 2) return undefined;
    return (): Movie => {
      const sched = replaySchedule(writes.length, (p) => step(times, frames, p, pace));
      let term = new Term(size.cols, size.rows), applied = 0;
      return {
        times: sched.times, last: sched.last,
        at(k) {
          const target = sched.pos[k] ?? writes.length;
          if (target < applied) { term = new Term(size.cols, size.rows); applied = 0; }
          while (applied < target) term.write(writes[applied++].data);
          const lines = term.view();
          let w = 1;
          for (const l of lines) if (l.length > w) w = l.length;
          const [where, tag] = placeOf(frames, target, writes.length);
          return textStill(screenGrid(lines), { w, h: Math.max(1, lines.length) }, where, tag, themeFg);
        },
      };
    };
  }, [writes, times, frames, pace, size]);

  const at = pos > 0 && writes.length ? writes[Math.min(pos, writes.length) - 1].at_ns : 0;
  if (writes.length === 0) return <div className="muted">nothing on this stream</div>;
  return (
    <div className="replay">
      <div className="tabs">
        <button className="link-btn" onClick={() => { if (pos >= writes.length) setPos(0); setPlaying(!playing); }}>[{playing ? "pause" : "play"}]</button>
        {frames.length > 0 && <button className="link-btn" onClick={prevFrame} title="previous frame">[⏮ frame]</button>}
        <button className="link-btn" onClick={() => { setPlaying(false); setPos(Math.max(0, pos - 1)); }} title="one write back">[◀ write]</button>
        <button className="link-btn" onClick={() => { setPlaying(false); setPos(Math.min(writes.length, pos + 1)); }} title="one write on">[write ▶]</button>
        {frames.length > 0 && <button className="link-btn" onClick={nextFrame} title="next frame">[frame ⏭]</button>}
        <select aria-label="pace" value={paceValue} onChange={(e) => setPaceKey(e.target.value)}>
          {paces.filter((p) => p.pace.kind === "time" || hasFrames).map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
        </select>
        <select aria-label="streams" value={streams} onChange={(e) => setStreams(e.target.value as "all" | "err" | "out")}>
          <option value="all">stdout + stderr</option><option value="err">stderr</option><option value="out">stdout</option>
        </select>
        <ExportButtons still={still} movie={movie} ctx={exportCtx} />
        <span className="muted">
          {fa && <><span className="replay-frame">frame {fa.frame}/{fa.of}{fa.drawing ? " (drawing)" : ""}</span> · </>}
          write {pos}/{writes.length} · {(at / 1e9).toFixed(3)} s
        </span>
      </div>
      <input className="replay-pos" type="range" min={0} max={writes.length} value={pos} aria-label="position"
        onChange={(e) => { setPlaying(false); setPos(Number(e.target.value)); }} />
      <TextView grid={grid} content={content} what="screen" start={start} onStart={saveStart} />
    </div>
  );
}
