import { useEffect, useRef, useState } from "react";
import type { Api, CommandResult, Completion } from "./api";
import { LiveLog, type ViewLine } from "./outview";
import { OutViewer } from "./outviewer";
import { completeDash, dashCommands, profileCommand, scope, scopePrefixes, type DashCtx } from "./dashcmd";
import { keepSel, sameItems, scrollToShow } from "./cmdlist";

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
}) {
  const [line, setLine] = useState(props.initial);
  const [items, setItems] = useState<Completion[]>([]);
  const [sel, setSel] = useState(0);
  const [hist] = useState(loadHistory);
  const [hpos, setHpos] = useState(-1);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const before = document.activeElement;
    input.current?.focus({ preventScroll: true });
    return () => {
      if (before instanceof HTMLElement && before !== document.body && before.isConnected) before.focus({ preventScroll: true });
    };
  }, []);
  // The dashboard re-renders every second and reloads its state now and then,
  // which refreshes this list. Only a new line, or moving the selection,
  // scrolls the list: a refresh leaves where the user scrolled it alone.
  const list = useRef<HTMLDivElement>(null);
  const shownFor = useRef<string | null>(null);
  const [shown, setShown] = useState(0); // bumped when a new line's list is shown
  useEffect(() => {
    const l = list.current;
    const it = l?.querySelector<HTMLElement>('[aria-selected="true"]');
    if (l && it) l.scrollTop = scrollToShow(it.offsetTop, it.offsetHeight, l.scrollTop, l.clientHeight);
  }, [sel, shown]);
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
        const same = shownFor.current === line;
        shownFor.current = line;
        setItems((prev) => sameItems(prev, next) ? prev : next);
        setSel((s) => keepSel(same, s, next.length));
        if (!same) setShown((n) => n + 1);
      };
      if (sc.only === "dashboard") { show([]); return; }
      props.api.complete(sc.rest, props.day)
        .then((c) => { if (live) show(c); })
        .catch(() => { if (live) show([]); });
    }, 60);
    return () => { live = false; clearTimeout(t); };
  }, [line, props.api, props.day, props.dash]);

  async function run() {
    const l = line.trim();
    if (!l || busy) return;
    if (hist[hist.length - 1] !== l) { hist.push(l); saveHistory(hist); }
    setHpos(-1);
    setBusy(true);
    try {
      const res = await props.onRun(l);
      if (res && res.code === 0) setLine("");
    } finally {
      setBusy(false);
      input.current?.focus({ preventScroll: true });
    }
  }

  function onKey(e: React.KeyboardEvent<HTMLInputElement>) {
    switch (e.key) {
      case "Escape": e.preventDefault(); props.onClose(); return;
      case "Enter": e.preventDefault(); void run(); return;
      case "Tab":
        e.preventDefault();
        if (items.length) setLine(items[sel].text);
        return;
      case "ArrowDown":
        e.preventDefault();
        if (items.length) setSel(Math.min(sel + 1, items.length - 1));
        return;
      case "ArrowUp": {
        e.preventDefault();
        // Up walks the suggestions back to the first; from there, history.
        if (items.length && sel > 0) { setSel(sel - 1); return; }
        if (!hist.length) return;
        const p = hpos === -1 ? hist.length - 1 : Math.max(0, hpos - 1);
        setHpos(p);
        setLine(hist[p]);
        return;
      }
    }
  }

  const last = props.last;
  // The output: drawn a screen at a time, following the end while a command
  // prints (a run printing hundreds of MiB costs what a screenful does).
  return (
    <section aria-label="Command bar" className="cmdbar">
      {(busy || (last && last.log.count > 0)) && (
        <div className="output">
          {last && <div className="muted">:{last.args.join(" ")}</div>}
          {last && last.log.count > 0 && (
            <OutViewer source={last.log} live height={Math.round(window.innerHeight * 0.36)} mask={props.mask}
              note={last.log.dropped ? `${last.log.dropped.toLocaleString()} earlier lines dropped here (the run's recording keeps its output)` : undefined} />
          )}
          {busy && <span className="muted">running… <kbd>x</kbd> or <kbd>ctrl-c</kbd> cancels</span>}
        </div>
      )}
      {items.length > 0 && (
        <div role="listbox" className="suggestions" ref={list}>
          {items.map((c, i) => {
            const dashOnly = c.help.startsWith("dashboard: ");
            return (
              <div key={c.text} role="option" aria-selected={i === sel} className={"item" + (i === sel ? " sel" : "")}
                onMouseDown={(e) => { e.preventDefault(); setLine(c.text); input.current?.focus({ preventScroll: true }); }}>
                <span className="t">{c.text}</span>
                <span className="muted">{dashOnly && <span className="tag">dashboard</span>}{dashOnly ? c.help.slice(11) : c.help}</span>
              </div>
            );
          })}
        </div>
      )}
      <div className="input-row">
        <label htmlFor="cmd">:</label>
        <input id="cmd" ref={input} value={line} onChange={(e) => setLine(e.target.value)} onKeyDown={onKey}
          autoComplete="off" spellCheck={false} aria-autocomplete="list" disabled={busy} />
        <span className="muted" style={{ fontSize: 13 }}><kbd>tab</kbd> complete · <kbd>enter</kbd> run · <kbd>esc</kbd> close</span>
      </div>
      <div className="foot">Same grammar as the <span style={{ color: "var(--text)" }}>aoc</span> CLI · results land in the runs list and submit card · history <kbd>↑</kbd></div>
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
      <div className="muted" style={{ margin: "16px 0 8px" }}>-- commands -- <span>(<kbd>:</kbd> opens the command bar; <kbd>tab</kbd> completes; start with <code>aoc</code> or <code>dashboard</code> to narrow to one kind)</span></div>
      <div className="cmd-group">{(cli ?? []).map((c) => row(c, false))}</div>
      <div className="muted" style={{ margin: "12px 0 8px" }}><span className="tag">dashboard</span>only here, never sent to the CLI</div>
      <div className="cmd-group">{dashCommands.map((c) => row(c, true))}</div>
      <div className="muted" style={{ margin: "12px 0 8px" }}><span className="tag">day view</span>the day, part and solution shown, run as the CLI command (<code>aoc profile DAY …</code> also works as typed)</div>
      <div className="cmd-group">{row(profileCommand, true)}</div>
    </div>
  );
}
