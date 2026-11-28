import { clampPos, defaultPace, fitScale, frameAt, frameIndexes, paces, splitFrames, step, termSize } from "./replay";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import type { Chunk } from "./api";
import { parseAnsi, parseLogLine, type LogLine, type Style } from "./ansi";
import { Term, type Cell } from "./term";
import { cutNote, hiddenNote, tail } from "./outtail";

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

type Tab = "draw" | "all" | "err" | "out" | "logs" | "replay";

const levelClass = (l: string) => (/err|fatal|panic|crit/.test(l) ? "bad" : /warn/.test(l) ? "warn" : /debug|trace/.test(l) ? "muted" : "");

/**
 * What a run printed: everything, one stream, or the structured log lines;
 * with draw (the run's frames files), a draw tab first, open by default.
 */
export function RunOutput(props: { id: string; load: (id: string) => Promise<Chunk[]>; draw?: ReactNode }) {
  const [chunks, setChunks] = useState<Chunk[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [tab, setTabState] = useState<Tab>(props.draw ? "draw" : "all");
  // The drawings load after the output: open on them when they arrive,
  // unless a tab was picked meanwhile.
  const picked = useRef(false);
  const setTab = (t: Tab) => { picked.current = true; setTabState(t); };
  const hasDraw = !!props.draw;
  useEffect(() => { if (hasDraw && !picked.current) setTabState("draw"); }, [hasDraw]);
  const [level, setLevel] = useState("");
  const { id, load } = props;
  useEffect(() => {
    let live = true;
    setChunks(null);
    load(id).then((c) => { if (live) setChunks(c); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [id, load]);

  const build = useMemo(() => (chunks ?? []).filter((c) => c.stream === "build").map((c) => c.data).join(""), [chunks]);
  const cut = useMemo(() => cutNote(chunks ?? []), [chunks]);
  // Each text view draws the end of its text (outtail.ts); the replay all of it.
  const texts = useMemo(() => {
    const of = (s: Tab) => tail((chunks ?? []).filter((c) => (s === "all" ? c.stream === "err" || c.stream === "out" : c.stream === s)).map((c) => c.data).join(""));
    return { all: of("all"), err: of("err"), out: of("out") };
  }, [chunks]);
  const logs = useMemo(() => {
    const out: LogLine[] = [];
    for (const l of texts.all.text.split("\n")) {
      const r = parseLogLine(l);
      if (r) out.push(r);
    }
    return out;
  }, [texts]);
  const levels = useMemo(() => [...new Set(logs.map((l) => l.level).filter(Boolean))], [logs]);

  if (err) return <div className="bad">output: {err}</div>;
  if (!chunks) return <div className="muted">loading output…</div>;
  if (chunks.length === 0 && !props.draw) return <div className="muted">nothing was printed</div>;
  const shown = tab === "all" || tab === "err" || tab === "out" ? texts[tab] : tab === "logs" ? texts.all : null;
  return (
    <div className="run-output">
      <div className="tabs">
        {props.draw && <button className={"link-btn" + (tab === "draw" ? " on" : "")} onClick={() => setTab("draw")}>[draw]</button>}
        {(["all", "err", "out"] as Tab[]).map((t) => (
          <button key={t} className={"link-btn" + (tab === t ? " on" : "")} onClick={() => setTab(t)}>
            [{t === "all" ? "output" : t === "err" ? "stderr" : "stdout"}]
          </button>
        ))}
        {logs.length > 0 && <button className={"link-btn" + (tab === "logs" ? " on" : "")} onClick={() => setTab("logs")}>[logs: {logs.length}]</button>}
        {chunks.filter((c) => c.stream === "err" || c.stream === "out").length > 1 && (
          <button className={"link-btn" + (tab === "replay" ? " on" : "")} onClick={() => setTab("replay")}>[replay]</button>
        )}
        {cut && <span className="warn">{cut}</span>}
      </div>
      {shown && shown.hidden > 0 && <div className="muted">{hiddenNote(shown.hidden)}</div>}
      {build && (
        <details className="build-out"><summary className="muted">build output</summary><pre className="snippet"><AnsiText text={build} /></pre></details>
      )}
      {tab === "draw" && props.draw ? (
        props.draw
      ) : tab === "replay" ? (
        <Replay chunks={chunks} />
      ) : tab !== "logs" ? (
        <pre className="snippet out-text"><AnsiText text={shown?.text || "(empty)"} /></pre>
      ) : (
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
      )}
    </div>
  );
}

// Writes between snapshots, for seeking: at least 200, at most ~50 snapshots
// (each copies the canvas, up to Term.MaxLines lines).
const snapEvery = (n: number) => Math.max(200, Math.ceil(n / 50));

const FIT_KEY = "aoc.replay.fit";
function loadFit(): boolean {
  try { return localStorage.getItem(FIT_KEY) === "1"; } catch { return false; }
}
function saveFit(on: boolean) {
  try { localStorage.setItem(FIT_KEY, on ? "1" : "0"); } catch { /* this tab remembers */ }
}

/**
 * Rows of a screen as styled runs. fit: scaled down (as a picture, so
 * below a pixel a cell still shows) to the panel's width and most of the
 * window's height, lines as tall as a cell is wide, so a grid keeps its
 * shape: a 1000×1000 grid becomes a square you can see at once.
 */
function ScreenView(props: { lines: Cell[][]; fit: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const pre = useRef<HTMLPreElement>(null);
  // squash: lines at cell height (0.6 instead of 1.2), only when the screen
  // does not fit as is; text that fits stays readable.
  const [view, setView] = useState({ scale: 1, h: 0, squash: false });
  const squashed = useRef(false);
  const rows = props.lines.length, cols = props.lines[0]?.length ?? 0;
  useLayoutEffect(() => {
    if (!props.fit || !box.current || !pre.current) return;
    const p = pre.current, b = box.current;
    const measure = () => {
      const w = p.scrollWidth, h = p.scrollHeight * (squashed.current ? 2 : 1); // height at 1.2
      const maxW = b.clientWidth, maxH = Math.max(200, window.innerHeight * 0.8);
      const squash = fitScale(w, h, maxW, maxH) < 1;
      const hh = squash ? h / 2 : h;
      const scale = fitScale(w, hh, maxW, maxH);
      squashed.current = squash;
      setView({ scale, h: hh * scale, squash });
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(b);
    return () => ro.disconnect();
  }, [props.fit, rows, cols]);
  if (props.fit) {
    return (
      <div ref={box} className="replay-fit" style={{ height: view.h || undefined }}>
        <pre ref={pre} className={`snippet replay-screen fit${view.squash ? " squash" : ""}`} style={{ transform: `scale(${view.scale})` }}>
          <ScreenRows lines={props.lines} />
        </pre>
      </div>
    );
  }
  return (
    <pre className="snippet replay-screen">
      <ScreenRows lines={props.lines} />
    </pre>
  );
}

function ScreenRows(props: { lines: Cell[][] }) {
  return (
    <>
      {props.lines.map((line, r) => {
        const runs: { text: string; style: Style }[] = [];
        for (const c of line) {
          const last = runs[runs.length - 1];
          if (last && last.style === c.style) last.text += c.ch;
          else runs.push({ text: c.ch, style: c.style });
        }
        return (
          <div key={r}>
            {runs.length === 0 ? "\u00a0" : runs.map((x, i) => <span key={i} style={css(x.style)}>{x.text}</span>)}
          </div>
        );
      })}
    </>
  );
}

/**
 * Replays what a run printed through a terminal emulator: the screen at any
 * point of the recording, played at its own pace (long pauses shortened),
 * or stepped write by write or frame by frame (a frame starts where the
 * cursor goes home or the screen is cleared).
 */
export function Replay(props: { chunks: Chunk[] }) {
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
  const [fit, setFit] = useState(loadFit);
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
        <button className="link-btn" onClick={() => { saveFit(!fit); setFit(!fit); }} title={fit ? "actual size, scrollable" : "scale the screen to fit"}>[{fit ? "1:1" : "fit"}]</button>
        <span className="muted">
          {fa && <><span className="replay-frame">frame {fa.frame}/{fa.of}{fa.drawing ? " (drawing)" : ""}</span> · </>}
          write {pos}/{writes.length} · {(at / 1e9).toFixed(3)} s
        </span>
      </div>
      <input className="replay-pos" type="range" min={0} max={writes.length} value={pos} aria-label="position"
        onChange={(e) => { setPlaying(false); setPos(Number(e.target.value)); }} />
      <ScreenView lines={screen.view()} fit={fit} />
    </div>
  );
}
