import { clampPos, defaultPace, frameAt, frameIndexes, paces, splitFrames, step, termSize } from "./replay";
import { useEffect, useMemo, useState, type CSSProperties, type ReactNode } from "react";
import type { Chunk } from "./api";
import { parseAnsi, parseLogLine, type LogLine, type Style } from "./ansi";
import { Term } from "./term";
import { screenGrid } from "./textgrid";
import { TextView } from "./textview";
import type { Start } from "./zoompan";
import { cutNote, hiddenNote, tail } from "./outtail";
import { shownTab, STREAM_TABS, type Tab } from "./runtab";
import { replaySchedule, type ExportCtx } from "./exportmodel";
import { readTheme, textStill, type Movie } from "./exportdraw";
import { ExportButtons } from "./exportdialog";

/** A style as inline CSS (undefined: plain). */
export function css(s: Style): CSSProperties | undefined {
  if (!s.fg && !s.bg && !s.bold && !s.dim && !s.italic && !s.underline) return undefined;
  return {
    color: s.fg, background: s.bg, fontWeight: s.bold ? 700 : undefined, opacity: s.dim ? 0.6 : undefined,
    fontStyle: s.italic ? "italic" : undefined, textDecoration: s.underline ? "underline" : undefined,
  };
}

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
 * A run's details tabs: what it printed (all of it, stdout, stderr), then
 * one tab per file it wrote (extra, drawn by renderExtra), then the
 * structured log lines and the replay when there is something for them.
 * The tab is the caller's (it stays picked across runs: runtab.ts).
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
  const [chunks, setChunks] = useState<Chunk[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [level, setLevel] = useState("");
  const { id, load, hasOutput } = props;
  useEffect(() => {
    let live = true;
    setChunks(null);
    setErr(null);
    if (!hasOutput) { setChunks([]); return; }
    load(id).then((c) => { if (live) setChunks(c); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [id, load, hasOutput]);

  const build = useMemo(() => (chunks ?? []).filter((c) => c.stream === "build").map((c) => c.data).join(""), [chunks]);
  const cut = useMemo(() => cutNote(chunks ?? []), [chunks]);
  // Each text view draws the end of its text (outtail.ts); the replay all of it.
  const texts = useMemo(() => {
    const of = (s: "all" | "err" | "out") => tail((chunks ?? []).filter((c) => (s === "all" ? c.stream === "err" || c.stream === "out" : c.stream === s)).map((c) => c.data).join(""));
    return { output: of("all"), stderr: of("err"), stdout: of("out") };
  }, [chunks]);
  const logs = useMemo(() => {
    const out: LogLine[] = [];
    for (const l of texts.output.text.split("\n")) {
      const r = parseLogLine(l);
      if (r) out.push(r);
    }
    return out;
  }, [texts]);
  const levels = useMemo(() => [...new Set(logs.map((l) => l.level).filter(Boolean))], [logs]);
  const replay = (chunks ?? []).filter((c) => c.stream === "err" || c.stream === "out").length > 1;
  const leads = props.extra.filter((e) => e.lead), files = props.extra.filter((e) => !e.lead);
  const available = [...leads.map((e) => e.tab), ...STREAM_TABS, ...files.map((e) => e.tab), ...(logs.length ? ["logs"] : []), ...(replay ? ["replay"] : [])];
  // While the output loads, a file tab the run has can already show.
  const tab = chunks === null && props.extra.some((e) => e.tab === props.tab) ? props.tab : shownTab(props.tab, available);
  const extraTab = props.extra.some((e) => e.tab === tab);
  const btn = (t: Tab, label: string, title?: string) => (
    <button key={t} className={"link-btn" + (tab === t ? " on" : "")} title={title} onClick={() => props.onTab(t)}>{label}</button>
  );
  const shown = tab === "output" || tab === "stderr" || tab === "stdout" ? texts[tab] : null;
  let body: ReactNode;
  if (extraTab) body = props.renderExtra(tab);
  else if (err) body = <div className="bad">output: {err}</div>;
  else if (!chunks) body = <div className="muted">loading output…</div>;
  else if (!hasOutput) body = <div className="muted">what it printed was not recorded</div>;
  else if (tab === "replay") body = <Replay chunks={chunks} ctx={props.ctx} />;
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
  } else body = <pre className="snippet out-text"><AnsiText text={shown?.text || (chunks.length === 0 ? "(nothing was printed)" : "(empty)")} /></pre>;
  const sep = <span className="sep" aria-hidden="true">·</span>;
  return (
    <div className="run-output">
      <div className="dtabs">
        {leads.map((e) => <span key={e.tab} className="dtab-lead">{btn(e.tab, e.label, e.title)}<span className="sep bar" aria-hidden="true">│</span></span>)}
        {btn("output", "output")}{sep}{btn("stdout", "stdout")}{sep}{btn("stderr", "stderr")}
        {files.length > 0 && <span className="sep bar" aria-hidden="true">│</span>}
        {files.map((e, i) => <span key={e.tab} className="dtab-file">{i > 0 && sep}{btn(e.tab, e.label, e.title)}</span>)}
        {(logs.length > 0 || replay) && <span className="sep bar" aria-hidden="true">│</span>}
        {logs.length > 0 && btn("logs", `logs ${logs.length}`)}
        {logs.length > 0 && replay && sep}
        {replay && btn("replay", "replay", "what it printed, played through a terminal")}
        {cut && <span className="warn">{cut}</span>}
        {props.acts && <span className="acts">{props.acts(tab)}</span>}
      </div>
      {shown && shown.hidden > 0 && <div className="muted">{hiddenNote(shown.hidden)}</div>}
      {build && !extraTab && (
        <details className="build-out"><summary className="muted">build output</summary><pre className="snippet"><AnsiText text={build} /></pre></details>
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
