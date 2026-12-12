// The output viewer: lines from a LineSource (outview.ts) drawn a screen at
// a time, so a 256 MiB recording or a command printing for minutes costs
// what a screenful does. Jump to start or end, search with next/previous,
// and (live) follow the end while you are at it.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MutableRefObject, type ReactNode } from "react";
import { parseAnsi, type Style } from "./ansi";
import { atEnd, scrollTopFor, windowAt, type LineSource, type ViewLine } from "./outview";

/** A line's height in px (.outview .ol in styles.css). */
export const LINE_H = 18;

/** A style as inline CSS (undefined: plain). */
export function css(s: Style): CSSProperties | undefined {
  if (!s.fg && !s.bg && !s.bold && !s.dim && !s.italic && !s.underline) return undefined;
  return {
    color: s.fg, background: s.bg, fontWeight: s.bold ? 700 : undefined, opacity: s.dim ? 0.6 : undefined,
    fontStyle: s.italic ? "italic" : undefined, textDecoration: s.underline ? "underline" : undefined,
  };
}

function Line(props: { line: ViewLine; text: string }) {
  const segs = useMemo(() => parseAnsi(props.text, props.line.style).segments, [props.text, props.line.style]);
  return <>{segs.map((s, i) => <span key={i} style={css(s.style)}>{s.text}</span>)}</>;
}

/** The viewer's keys, for the command bar (barkeys.ts ViewerOp). */
export interface OutViewerCtl {
  start(): void; end(): void; search(): void; next(): void; prev(): void;
  /** Scrolls a screen up (-1) or down (1). */
  page(dir: -1 | 1): void;
  hasQuery(): boolean;
}

/**
 * Draws source in a box at most height px tall (shorter when the lines are
 * fewer). live: follows the end while scrolled to it (scrolling up stops
 * that; [end] or scrolling back down resumes it). mask: the text to draw
 * for a line (public mode). note: said after the line count.
 * ctl: set to the viewer's keys while it is shown. onEscape: esc in the
 * search box (default: leave the box).
 */
export function OutViewer(props: {
  source: LineSource; height: number; live?: boolean;
  mask?: (l: ViewLine) => string; note?: string; empty?: string; tools?: ReactNode;
  ctl?: MutableRefObject<OutViewerCtl | null>; onEscape?: () => void;
}) {
  const { source } = props;
  const [, setTick] = useState(0);
  useEffect(() => source.subscribe(() => setTick((t) => t + 1)), [source]);
  const box = useRef<HTMLDivElement>(null);
  // Where the viewer itself last scrolled to (following): the scroll event
  // that follows says nothing of the reader, even when more lines came in
  // meanwhile and that is no longer the end.
  const ours = useRef<number | null>(null);
  const [top, setTop] = useState(0);
  const [follow, setFollow] = useState(!!props.live);
  const [q, setQ] = useState("");
  const [hit, setHit] = useState<number | null>(null);
  const [searchNote, setSearchNote] = useState("");
  const count = source.count;
  const boxH = Math.max(LINE_H, Math.min(props.height, count * LINE_H + 2));
  const [viewH, setViewH] = useState(boxH);
  const win = windowAt(top, viewH, count, LINE_H);

  // A new source (another run, another view) starts at the top, or at the end when live.
  useEffect(() => {
    setTop(0); setHit(null); setSearchNote(""); setFollow(!!props.live);
    if (box.current) { ours.current = 0; box.current.scrollTop = 0; } // ours: not the reader scrolling up
  }, [source, props.live]);
  useEffect(() => { source.want(win.first, win.first + win.n); }, [source, win.first, win.n, count]);
  // Following: every change scrolls to the end, before the paint.
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    if (el.clientHeight && el.clientHeight !== viewH) setViewH(el.clientHeight);
    if (follow && props.live) {
      const end = Math.max(0, win.total - el.clientHeight);
      if (Math.abs(el.scrollTop - end) > 1) el.scrollTop = end;
      ours.current = el.scrollTop;
      if (top !== el.scrollTop) setTop(el.scrollTop);
    }
  });

  const onScroll = () => {
    const el = box.current;
    if (!el) return;
    setTop(el.scrollTop);
    if (!props.live) return;
    if (ours.current !== null && Math.abs(el.scrollTop - ours.current) < 2) return;
    ours.current = null;
    setFollow(atEnd(el.scrollTop, el.clientHeight, win.total));
  };
  const jump = (line: number, place = 0) => {
    const el = box.current;
    if (!el) return;
    const st = scrollTopFor(Math.max(0, line - place), el.clientHeight, count, LINE_H);
    el.scrollTop = st;
    setTop(st);
  };
  const toStart = () => { setFollow(false); jump(0); };
  const toEnd = () => {
    const el = box.current;
    if (!el) return;
    el.scrollTop = win.total;
    setTop(el.scrollTop);
    if (props.live) setFollow(true);
  };
  const find = async (prev: boolean) => {
    const query = q.trim() ? q : "";
    if (!query) return;
    const from = hit ?? (prev ? win.first + win.n : win.first - 1);
    setSearchNote("searching…");
    try {
      let n = await source.search(query, from, prev);
      let note = "";
      if (n === null) { // wrap around
        n = await source.search(query, prev ? count : -1, prev);
        note = n === null ? "no match" : prev ? "from the end" : "from the start";
      }
      setSearchNote(note);
      if (n !== null) {
        setHit(n);
        setFollow(false);
        jump(n, Math.floor(viewH / LINE_H / 3));
      }
    } catch (e) {
      setSearchNote(String(e instanceof Error ? e.message : e));
    }
  };

  const qBox = useRef<HTMLInputElement>(null);
  // Fresh closures every render (find reads q and hit).
  useEffect(() => {
    if (!props.ctl) return;
    props.ctl.current = {
      start: toStart, end: toEnd, search: () => qBox.current?.focus({ preventScroll: true }),
      next: () => void find(false), prev: () => void find(true), hasQuery: () => q.trim() !== "",
      page: (dir) => { const el = box.current; if (el) el.scrollTop += dir * Math.max(LINE_H, el.clientHeight - LINE_H); }, // onScroll follows
    };
  });
  useEffect(() => {
    const ctl = props.ctl;
    return () => { if (ctl) ctl.current = null; };
  }, [props.ctl]);

  const rows: ReactNode[] = [];
  for (let i = win.first; i < win.first + win.n; i++) {
    const l = source.line(i);
    const cls = "ol" + (l?.err ? " err" : "") + (l?.note ? " note" : "") + (i === hit ? " hit" : "");
    rows.push(<div key={i} className={cls}>{l ? <Line line={l} text={props.mask ? props.mask(l) : l.text} /> : <span className="muted">…</span>}</div>);
  }
  const shownTo = Math.min(count, win.first + win.n);
  return (
    <div className="outview">
      <div className="outview-bar">
        {props.tools}
        <button className="link-btn" onClick={toStart} title="the first line">[start]</button>
        <button className="link-btn" onClick={toEnd} title={props.live ? "the last line, and follow it" : "the last line"}>[end]</button>
        <input ref={qBox} className="outview-q" value={q} placeholder="search" aria-label="search the output" spellCheck={false}
          onChange={(e) => { setQ(e.target.value); setHit(null); setSearchNote(""); }}
          onKeyDown={(e) => {
            if (e.key === "Enter") { e.preventDefault(); void find(e.shiftKey); }
            else if (e.key === "Escape") { e.preventDefault(); if (props.onEscape) props.onEscape(); else e.currentTarget.blur(); }
            e.stopPropagation();
          }} />
        <button className="link-btn" onClick={() => void find(true)} title="previous match (shift-enter)" disabled={!q}>[prev]</button>
        <button className="link-btn" onClick={() => void find(false)} title="next match (enter)" disabled={!q}>[next]</button>
        {searchNote && <span className="muted">{searchNote}</span>}
        <span className="muted outview-pos">
          {count === 0 ? props.empty ?? "(nothing)" : `${(win.first + 1).toLocaleString()}–${shownTo.toLocaleString()} of ${count.toLocaleString()} lines`}
          {props.note ? ` · ${props.note}` : ""}
          {props.live && (follow ? " · following" : "")}
        </span>
      </div>
      <div ref={box} className="outview-box" style={{ height: boxH }} onScroll={onScroll} tabIndex={0}>
        <div style={{ height: win.total, position: "relative" }}>
          <div className="outview-lines" style={{ top: Math.max(0, top) + win.offset }}>{rows}</div>
        </div>
      </div>
    </div>
  );
}
