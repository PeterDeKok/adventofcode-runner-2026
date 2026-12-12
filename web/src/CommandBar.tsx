import { useEffect, useRef, useState } from "react";
import type { Api, CommandResult, Completion } from "./api";
import { LiveLog, type ViewLine } from "./outview";
import { OutViewer, type OutViewerCtl } from "./outviewer";
import { completeDash, dashCommands, profileCommand, scope, scopePrefixes, type DashCtx } from "./dashcmd";
import { sameItems, scrollToShow } from "./cmdlist";
import { barDone, barItems, barKey, barType, current, initBar, listShown, viewerKey, type BarAction } from "./barkeys";

const HISTORY_KEY = "aoc.history";

function loadHistory(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(HISTORY_KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function saveHistory(h: string[]) {
  try { localStorage.setItem(HISTORY_KEY, JSON.stringify(h.slice(-100))); } catch { /* per-viewer convenience only */ }
}

/**
 * The `:` command bar. It sends exactly what was typed to the local service,
 * which parses it with the aoc CLI grammar; there is no shell.
 *
 * Like vim's command line it is an overlay fixed to the bottom of the window,
 * over the status line, with its suggestions and output opening upwards.
 * Opening and closing it never moves the page, and closing it gives the focus
 * back to whatever had it before.
 */
export function CommandBar(props: {
  api: Api; initial: string; onClose: () => void; onRun: (line: string) => Promise<CommandResult | null>;
  last: CmdOut | null;
  /** The text to draw for a line of output (public mode fakes it). */
  mask?: (l: ViewLine) => string;
  day?: number; // the day in view: suggested where a command takes a DAY
  dash?: DashCtx; // for the dashboard-only commands (goto, view, ...)
  running?: boolean; // a command started from the bar runs (it may have been closed and opened again meanwhile)
  confirming?: boolean; // the page's confirm dialog asks: enter / esc are its answer, not the bar's
}) {
  const [st, setSt] = useState(() => initBar(props.initial, loadHistory()));
  const input = useRef<HTMLInputElement>(null);
  const viewer = useRef<OutViewerCtl | null>(null);
  const focusInput = () => input.current?.focus({ preventScroll: true });
  const line = st.line;
  const busy = st.busy || !!props.running;
  const items = current(st);
  const shown = listShown(st);

  useEffect(() => {
    const before = document.activeElement;
    focusInput();
    return () => {
      if (before instanceof HTMLElement && before !== document.body && before.isConnected) before.focus({ preventScroll: true });
    };
  }, []);
  // The dashboard re-renders every second and reloads its state now and then,
  // which refreshes this list. Only a new line, or moving the selection,
  // scrolls the list: a refresh leaves where the user scrolled it alone.
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const l = list.current;
    if (!l) return;
    const it = l.querySelector<HTMLElement>('[aria-selected="true"]');
    if (it) l.scrollTop = scrollToShow(it.offsetTop, it.offsetHeight, l.scrollTop, l.clientHeight);
    else if (st.sel === null) l.scrollTop = 0;
  }, [st.sel, st.itemsFor]);
  useEffect(() => {
    let live = true;
    const t = setTimeout(() => {
      // Every match, CLI and dashboard commands in one sorted list (the
      // list scrolls; an empty line shows all commands).
      // "aoc …" / "dashboard …" narrow the suggestions to one kind.
      const sc = scope(line);
      const pre = (c: Completion[]) => c.map((x) => ({ ...x, text: sc.prefix + x.text }));
      const dash = sc.only !== "aoc" && props.dash ? pre(completeDash(sc.rest, props.dash)) : [];
      const prefixes = sc.only === null && !line.includes(" ") ? scopePrefixes.filter((p) => p.text.startsWith(line.trimStart())) : [];
      // A dashboard entry wins over the CLI's of the same text (the day view's profile).
      const merge = (c: Completion[]) => [...prefixes, ...dash, ...pre(c).filter((x) => !dash.some((d) => d.text === x.text))].sort((a, b) => a.text.localeCompare(b.text));
      const show = (c: Completion[]) => {
        const next = merge(c);
        setSt((s) => {
          const n = barItems(s, next, line);
          return n.itemsFor === s.itemsFor && sameItems(s.items, next) && n.sel === s.sel ? s : n;
        });
      };
      if (sc.only === "dashboard") { show([]); return; }
      props.api.complete(sc.rest, props.day)
        .then((c) => { if (live) show(c); })
        .catch(() => { if (live) show([]); });
    }, 60);
    return () => { live = false; clearTimeout(t); };
  }, [line, props.api, props.day, props.dash]);

  async function run(l: string) {
    let ok = false;
    try {
      const res = await props.onRun(l);
      ok = !!res && res.code === 0;
    } finally {
      setSt((s) => barDone(s, ok));
      // The input is never disabled, so the focus can come back here.
      focusInput();
    }
  }

  function act(a: BarAction | undefined) {
    if (!a) return;
    switch (a.kind) {
      case "run": void run(a.line); return;
      case "close": props.onClose(); return;
      case "viewer": {
        const v = viewer.current;
        if (!v) return;
        switch (a.op) {
          case "start": v.start(); return;
          case "end": v.end(); return;
          case "search": v.search(); return;
          case "next": v.next(); return;
          case "prev": v.prev(); return;
          case "pageUp": v.page(-1); return;
          case "pageDown": v.page(1); return;
        }
      }
    }
  }

  function onKey(e: React.KeyboardEvent<HTMLInputElement>) {
    if (props.confirming && (e.key === "Enter" || e.key === "Escape")) return; // the page answers the dialog
    const r = barKey({ ...st, busy }, { key: e.key, ctrl: e.ctrlKey, shift: e.shiftKey, alt: e.altKey, meta: e.metaKey },
      { viewer: viewer.current !== null });
    if (!r.handled) return;
    e.preventDefault();
    e.stopPropagation(); // the page's keys never see the bar's (its esc would blur the input)
    if (r.st.hist !== st.hist) saveHistory(r.st.hist);
    // busy is the bar's own; a run started elsewhere (props.running) is not.
    setSt({ ...r.st, busy: r.action?.kind === "run" ? true : st.busy });
    act(r.action);
  }

  // Keys while the viewer has the focus (a click on the output): its own,
  // and esc or : back to the input. Its search box handles its own keys.
  function onOutputKey(e: React.KeyboardEvent<HTMLDivElement>) {
    if ((e.target as HTMLElement).tagName === "INPUT") return;
    const k = { key: e.key, ctrl: e.ctrlKey, shift: e.shiftKey, alt: e.altKey, meta: e.metaKey };
    if (e.key === "Escape" || e.key === ":") { e.preventDefault(); e.stopPropagation(); focusInput(); return; }
    const op = viewerKey(k, viewer.current?.hasQuery() ?? false);
    if (op) { e.preventDefault(); e.stopPropagation(); act({ kind: "viewer", op }); }
  }

  const last = props.last;
  // The output: drawn a screen at a time, following the end while a command
  // prints (a run printing hundreds of MiB costs what a screenful does).
  return (
    <section aria-label="Command bar" className="cmdbar">
      {(busy || (last && last.log.count > 0)) && (
        <div className="output" onKeyDown={onOutputKey}>
          {last && <div className="muted">:{last.args.join(" ")}</div>}
          {last && last.log.count > 0 && (
            <OutViewer source={last.log} live height={Math.round(window.innerHeight * 0.36)} mask={props.mask} ctl={viewer} onEscape={focusInput}
              note={last.log.dropped ? `${last.log.dropped.toLocaleString()} earlier lines dropped here (the run's recording keeps its output)` : undefined} />
          )}
          {busy && <span className="muted">running… <kbd>ctrl-c</kbd> cancels · <kbd>esc</kbd> hides the bar, the run goes on</span>}
        </div>
      )}
      {shown && (
        <div role="listbox" className="suggestions" ref={list}>
          {items.map((c, i) => {
            const dashOnly = c.help.startsWith("dashboard: ");
            return (
              <div key={c.text} role="option" aria-selected={i === st.sel} className={"item" + (i === st.sel ? " sel" : "")}
                onMouseDown={(e) => { e.preventDefault(); setSt((s) => barType(s, c.text)); focusInput(); }}>
                <span className="t">{c.text}</span>
                <span className="muted">{dashOnly && <span className="tag">dashboard</span>}{dashOnly ? c.help.slice(11) : c.help}</span>
              </div>
            );
          })}
        </div>
      )}
      <div className="input-row">
        <label htmlFor="cmd">:</label>
        <input id="cmd" ref={input} value={line} onChange={(e) => setSt((s) => barType(s, e.target.value))} onKeyDown={onKey}
          autoComplete="off" spellCheck={false} aria-autocomplete="list" aria-busy={busy} />
        <span className="muted" style={{ fontSize: 13 }}><kbd>tab</kbd> complete · <kbd>↑</kbd><kbd>↓</kbd> pick · <kbd>enter</kbd> run · <kbd>esc</kbd> {shown ? "hide list" : "close"}</span>
      </div>
      <div className="foot">Same grammar as the <span style={{ color: "var(--text)" }}>aoc</span> CLI (a unique prefix runs its command) · history <kbd>↑</kbd> on an empty line, <kbd>ctrl-p</kbd> <kbd>ctrl-n</kbd> · output <kbd>pgup</kbd> <kbd>pgdn</kbd> scroll, <kbd>home</kbd> <kbd>end</kbd> on an empty line, <kbd>ctrl-f</kbd> search</div>
    </section>
  );
}

/** A command's output for the bar: its line and what it printed, as lines. */
export interface CmdOut { args: string[]; log: LiveLog }

/** How much of a command's output the bar keeps (the oldest lines go past it). */
export const cmdOutMax = 64 << 20;

/** A finished result as bar output (dashboard commands, errors, results that were not streamed). */
export function resultOut(r: CommandResult, classify?: () => (line: string) => number): CmdOut {
  const log = new LiveLog(cmdOutMax, { classify });
  log.append(r.stdout, r.stderr);
  return { args: r.args, log };
}

/** Every command, for the ? overlay: the CLI's (also in the : bar) and the
 * dashboard's own. Picking one opens the bar with it typed. */
export function CommandRef(props: { api: Api; onPick: (line: string) => void }) {
  const [cli, setCli] = useState<Completion[] | null>(null);
  useEffect(() => {
    let live = true;
    props.api.complete("").then((c) => { if (live) setCli(c); }, () => { if (live) setCli([]); });
    return () => { live = false; };
  }, [props.api]);
  const row = (c: Completion, dash: boolean) => (
    <button key={c.text} className="link-btn cmd-row" onClick={() => props.onPick(c.text)}>
      <code>{c.text.trim()}</code><span className="muted">{dash ? c.help.replace(/^dashboard: /, "") : c.help}</span>
    </button>
  );
  return (
    <div className="cmd-ref">
      <div className="muted" style={{ margin: "16px 0 8px" }}>-- commands -- <span>(<kbd>:</kbd> opens the command bar; <kbd>tab</kbd> completes; a unique prefix runs its command (submit and deleting commands need their full name); start with <code>aoc</code> or <code>dashboard</code> to narrow to one kind)</span></div>
      <div className="cmd-group">{(cli ?? []).map((c) => row(c, false))}</div>
      <div className="muted" style={{ margin: "12px 0 8px" }}><span className="tag">dashboard</span>only here, never sent to the CLI</div>
      <div className="cmd-group">{dashCommands.map((c) => row(c, true))}</div>
      <div className="muted" style={{ margin: "12px 0 8px" }}><span className="tag">day view</span>the day, part and solution shown, run as the CLI command (<code>aoc profile DAY …</code> also works as typed)</div>
      <div className="cmd-group">{row(profileCommand, true)}</div>
    </div>
  );
}
