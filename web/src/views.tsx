import { useEffect, useState, type ReactNode } from "react";
import type { Api, BenchVersion, Chunk, CommitStatus, DayTile, DayView, Part, Preview, Problem, Ready, Run, Sample, State, UpdateInfo, YearRef, FetchState, GatewayInfo, WatchStatus } from "./api";
import { RUNS_PAGE, recentInputs, statusText } from "./watchfold";
import { benchUnreliable, differsLabel, differsSummary } from "./determinism";
import { RunOutput } from "./output";
import { DrawPanel, RunFiles, useDrawings } from "./files";
import { bytes, clock, countdown, cpu, duration, pad2, printedLine, unlockText } from "./format";
import { checklist, codeRow, fetchedRow, SKIP_KEY } from "./unlockplan";
import { starLine } from "./solvetime";
import { benchLine } from "./benchstatus";
import { commitRow } from "./commitflow";
import { submitButton } from "./submitflow";
import { editAction, editHint } from "./sampleedit";
import { fix, type Strip } from "./readystrip";
import { asMode, modeTitle, runVariant, variantTag, type ModeChoice } from "./runmode";

type Tab = "mine" | "team" | "settings";
const tabLabel: Record<Tab, string> = { mine: "Mine", team: "Team", settings: "Settings" };

/** A fetch state as a tile label. */
export function fetchLabel(f: FetchState): string {
  return f.state === "queued" ? "queued" : f.state === "fetching" ? "fetching…" : "fetch failed";
}

/** The gateway's rate limiting, refreshed while shown. */
export function GatewayCard(props: { api: { gateway: () => Promise<GatewayInfo> } }) {
  const [g, setG] = useState<GatewayInfo | null>(null);
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    let live = true;
    const load = () => { props.api.gateway().then((x) => { if (live) { setG(x); setNow(Date.now()); } }, () => {}); };
    load();
    const t = setInterval(load, 2000);
    return () => { live = false; clearInterval(t); };
  }, [props.api]);
  if (!g) return null;
  const st = g.status;
  const ago = (iso?: string) => {
    if (!iso) return "never";
    const s = Math.round((now - Date.parse(iso)) / 1000);
    return s < 90 ? `${s}s ago` : s < 5400 ? `${Math.round(s / 60)}m ago` : new Date(iso).toLocaleString();
  };
  const span = (ns: number) => { const sec = Math.round(ns / 1e9); return sec < 120 ? `${sec}s` : `${Math.round(sec / 60)}m`; };
  const next = st?.next_allowed ? Math.max(0, Math.ceil((Date.parse(st.next_allowed) - now) / 1000)) : 0;
  return (
    <section className="card plain">
      <div className="title"><span>-- gateway --</span><span>{st?.test_mode ? "test mode" : "adventofcode.com"}</span></div>
      {g.error ? <p className="bad">{g.error}</p> : st && (
        <div className="kv">
          <div><span>spacing</span><span>one request per {span(st.min_interval_ns)}, across aoc processes</span></div>
          <div><span>leaderboards</span><span>at most every {span(st.leaderboard_interval_ns)}</span></div>
          <div><span>last request</span><span>{ago(st.last_request)}</span></div>
          <div><span>next allowed</span><span className={next > 0 ? "warn" : undefined}>{next > 0 ? `in ${next}s` : "now"}</span></div>
          <div><span>in flight</span><span>{st.current ? <code>{st.current}</code> : st.pending > 0 ? `${st.pending} waiting` : "nothing"}</span></div>
          <div><span>fetch queue</span><span>{g.fetch_queue ? `${g.fetch_queue} day(s)` : "empty"}</span></div>
          <div><span>session cookie</span><span className={g.cookie === "stored" || g.cookie === "test" ? undefined : "warn"}>{g.cookie}{g.auth_rejected_at ? ` (rejected ${ago(g.auth_rejected_at)})` : ""}</span></div>
        </div>
      )}
      <p className="hint">Responses are cached for good: a day is fetched once.</p>
    </section>
  );
}

/**
 * Every event year: yours (with stars) bright, the others as placeholders.
 * [ and ] step through them.
 */
export function Years(props: { years: YearRef[]; current: number; def: number; onPick: (y: number) => void }) {
  return (
    <nav className="years" aria-label="Event years">
      {props.years.map((y) => (
        <a key={y.year} href={y.year === props.def ? "/" : `/${y.year}`}
          className={`year${y.year === props.current ? " current" : ""}${y.data ? " mine" : ""}`}
          aria-current={y.year === props.current ? "page" : undefined}
          title={y.data ? `${y.stars} of ${y.days * 2} stars` : "nothing stored for this year yet"}
          onClick={(e) => { e.preventDefault(); props.onPick(y.year); }}>
          {y.year}{y.data && <span className="gold"> {y.stars}*</span>}
        </a>
      ))}
      <span className="muted keys"><kbd>[</kbd> <kbd>]</kbd></span>
    </nav>
  );
}

export function Header(props: { state: State; tab: Tab; onTab: (t: Tab) => void; onCommand: () => void }) {
  const { state } = props;
  const execs = Object.entries(state.ready.executors).filter(([, ok]) => ok).map(([n]) => n);
  return (
    <header className="header">
      <div className="brand">
        <span className="logo">aoc<span className="slash">/</span>runner</span>
        <span className="muted">{state.year}</span>
        {state.mode === "test" && <span className="badge-test" title="talking to a fake AoC server">TEST</span>}
      </div>
      <nav className="nav" aria-label="Views">
        {(["mine", "team", "settings"] as const).map((t) => (
          <a key={t} href={t === "mine" ? "/" : `/${t}`} className={props.tab === t ? "current" : undefined}
            aria-current={props.tab === t ? "page" : undefined} title="v switches"
            onClick={(e) => { e.preventDefault(); props.onTab(t); }}>[{tabLabel[t]}]</a>
        ))}
      </nav>
      <div className="header-right">
        <span className="stars" aria-label={`${state.stars} stars`}>{state.stars}*</span>
        <span className="muted" title={state.ready.runs}>{state.ready.runs === "native"
          ? `native · ${execs.join(" · ") || "no executor"}`
          : state.ready.runs.startsWith("dev VM unavailable") ? "dev VM unavailable" : state.ready.runs.startsWith("dev VM: warm") ? "dev VM · warm" : "dev VM"}</span>
        <button className="ghost-btn" onClick={props.onCommand}>command <kbd>:</kbd></button>
      </div>
    </header>
  );
}

function Stars({ n }: { n: number }) {
  return (
    <span>
      <span className="gold">{"*".repeat(n)}</span>
      <span className="dimstar">{"*".repeat(2 - n)}</span>
    </span>
  );
}

export function Calendar(props: { days: DayTile[]; current: number; now: number; onPick: (d: number) => void; auto: boolean }) {
  const nextLocked = props.days.find((d) => d.locked)?.day;
  return (
    <section aria-label="Calendar" className="calendar">
      {props.days.map((t) => {
        const unlock = Date.parse(t.unlock);
        let cls = "tile";
        let right: React.ReactNode = "";
        let sub: React.ReactNode = "";
        if (t.locked) {
          cls += t.day === nextLocked ? " next" : " future";
          right = t.day === nextLocked ? "locked" : "";
          sub = t.day === nextLocked ? countdown(unlock - props.now) : `Dec ${t.day}`;
        } else {
          right = t.stars > 0 || t.story_parts > 0 ? <Stars n={t.stars} /> : "";
          if (t.stars === 2) sub = t.best_wall_ns ? duration(t.best_wall_ns) : "solved";
          else if (t.stars === 1) sub = "part 2 open";
          else if (t.fetch) sub = fetchLabel(t.fetch);
          else if (t.story_parts > 0) sub = t.input ? "part 1 open" : "input not fetched";
          else sub = "not fetched";
        }
        if (t.day === props.current) cls += " current";
        return (
          <button key={t.day} className={cls} onClick={() => props.onPick(t.day)} aria-current={t.day === props.current ? "page" : undefined}>
            <div className="row"><span>{pad2(t.day)}</span><span>{right}</span></div>
            <div className="sub">{sub}</div>
          </button>
        );
      })}
    </section>
  );
}

/** What auto-fetch is doing for a day, in words (null: nothing). */
export function fetchProgress(view: DayView, now: number): string | null {
  const f = view.auto_fetch;
  if (!f) return null;
  const left = Math.ceil((Date.parse(f.at) - now) / 1000);
  if (f.state === "waiting" && Date.parse(view.unlock) <= now) return `unlocked · fetching the story in ${Math.max(0, left)} s`;
  if (f.state === "waiting") return null;
  if (f.state === "story") return "fetching the story…";
  return "story in · fetching your input (requests to adventofcode.com are spaced 5 s)…";
}

export function Locked(props: { view: DayView; now: number; ready: Ready; autoFetch: boolean; notify: string; onSkip: () => void }) {
  const { view } = props;
  const progress = fetchProgress(view, props.now);
  const lines = checklist(view, props.now, props.autoFetch, props.notify);
  return (
    <>
      <section className="locked">
        <div className="muted">--- Day {view.day} ---</div>
        {progress
          ? <div className="big-count fetching" role="status">{progress}</div>
          : <div className="big-count" role="timer" aria-live="off">{countdown(Date.parse(view.unlock) - props.now)}</div>}
        <div>unlocks {unlockText(view.unlock)}</div>
        <div className="muted" style={{ marginTop: 6, fontSize: 14 }}>The story stays hidden until AoC releases it.</div>
      </section>
      <section>
        <div className="sec-head"><span>-- at unlock --</span></div>
        <div className="checklist" role="list">
          {lines.map((l) => (
            <div className="check" role="listitem" key={l.key}>
              <span className={markClass[l.mark]}>[{l.mark}]</span>
              <span>{l.what}</span>
              <span className="muted">{l.when}</span>
              <span className={l.mark === "failed" ? "bad" : "muted"} title={l.title}>
                {l.how}
                {l.skip && <> · <button className="link-btn" onClick={props.onSkip}>[skip]</button>{l.skipKey && <> <kbd>{SKIP_KEY}</kbd></>}</>}
              </span>
            </div>
          ))}
        </div>
      </section>
    </>
  );
}

const markClass: Record<string, string> = { done: "ok", wait: "muted", failed: "bad", skipped: "warn", off: "muted" };

export function Story(props: { view: DayView; auto: boolean; onFetch: () => void; onGo: (year: number, day: number) => void }) {
  const { view } = props;
  if (view.articles.length === 0 && view.fetch) {
    const f = view.fetch;
    return f.state === "failed"
      ? <p className="empty"><span className="bad">Fetching day {view.day} failed: {f.error}</span> <button className="link-btn" onClick={props.onFetch}>[retry]</button></p>
      : <p className="empty">{f.state === "queued" ? "Queued" : "Fetching"}: the story and your input for day {view.day} of {view.year} (one request each, spaced by the gateway; see the gateway card under <kbd>?</kbd>).</p>;
  }
  if (view.articles.length === 0 && view.auto_fetch) {
    const f = view.auto_fetch;
    return (
      <p className="empty warn" role="status">
        {f.state === "waiting" ? `Unlocked: auto-fetch asks for the story at ${clock(f.at)}:${String(new Date(f.at).getSeconds()).padStart(2, "0")} (a moment after unlock, so adventofcode.com has it out).` : "Fetching the story…"}
      </p>
    );
  }
  if (view.articles.length === 0) {
    return props.auto
      ? <p className="empty">The story for day {view.day} has not been fetched yet. It is fetched automatically while the daemon runs, or with <kbd>:</kbd> <code>fetch {view.day}</code>.</p>
      : <p className="empty">The story for day {view.day} of {view.year} is not stored here yet. <button className="link-btn" onClick={props.onFetch}>[fetch it]</button> (story and your input, one request each)</p>;
  }
  // The HTML is the cached AoC page, sanitized server-side to a tag allowlist.
  return (
    <div className="story" onClick={(e) => {
      // Links to other puzzles (data-aoc-day, set by the server) open here;
      // ctrl/cmd/middle click still opens a new tab.
      const a = (e.target as HTMLElement).closest("a[data-aoc-day]");
      if (!a || e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
      const [y, d] = (a.getAttribute("data-aoc-day") ?? "").split("/").map(Number);
      if (y && d) { e.preventDefault(); props.onGo(y, d); }
    }}>
      {view.articles.map((html, i) => (
        <article key={i} dangerouslySetInnerHTML={{ __html: html }} />
      ))}
    </div>
  );
}

function verdictClass(v?: string): string {
  switch (v) {
    case "correct": return "ok";
    case "wrong": case "failed": case "timed_out": return "bad";
    case "unverified": return "warn";
  }
  return "muted";
}

export function Samples(props: {
  samples: Sample[]; part: number; onConfirm: (s: Sample) => void;
  onAdd: (part: number, input: string, answer: string) => Promise<string | null>;
  // [edit]: confirm with this answer (null: saved, else why not); [drop]: remove the part's answer.
  onEdit?: (s: Sample, answer: string) => Promise<string | null>;
  onDrop?: (s: Sample) => void;
}) {
  const list = props.samples;
  // The suggestion c confirms: the selected part's first one (as in App).
  const cTarget = props.samples.find((x) => x.part === props.part && x.provenance === "suggested");
  const [adding, setAdding] = useState(false);
  const [input, setInput] = useState("");
  const [answer, setAnswer] = useState("");
  const [addPart, setAddPart] = useState(props.part);
  const [err, setErr] = useState<string | null>(null);
  // The row whose expected answer is being edited (id + part), its box.
  const [editing, setEditing] = useState<{ key: string; value: string; err: string | null; saving: boolean } | null>(null);
  const save = async (s: Sample) => {
    if (!editing || editing.saving || !props.onEdit) return;
    const act = editAction(s, editing.value);
    if (!act) { setEditing(null); return; }
    setEditing({ ...editing, saving: true, err: null });
    const e = await props.onEdit(s, act === "save" ? editing.value.trim() : "");
    setEditing((cur) => cur && cur.key === editing.key ? (e ? { ...cur, saving: false, err: e } : null) : cur);
  };
  const add = async () => {
    const e = await props.onAdd(addPart, input, answer);
    setErr(e);
    if (!e) { setAdding(false); setInput(""); setAnswer(""); }
  };
  const line = (s: Sample) => {
    const last = s.last;
    let tag = <span className="muted">[ -- ]</span>;
    let detail: string;
    if (s.provenance === "suggested") {
      tag = <span className="warn">[ ?? ]</span>;
      detail = `suggested ${s.expected} · unconfirmed, doesn't gate`;
      if (last) detail += ` · got ${last.answer ?? "–"}`;
    } else if (!last) {
      detail = `expected ${s.expected} · not run yet`;
    } else {
      tag = last.verdict === "correct" ? <span className="ok">[pass]</span> : <span className="bad">[fail]</span>;
      detail = `expected ${s.expected} · got ${last.answer ?? last.reason ?? "–"} · ${duration(last.metrics.wall_ns)}`;
    }
    const key = `${s.id}/${s.part}`;
    const ed = editing?.key === key ? editing : null;
    if (ed) {
      // Typing here never reaches the normal-mode keys (App ignores keys
      // aimed at an input); enter and esc are handled by the box itself.
      return (
        <div className="sample-edit" key={key} title={s.input}>
          <div className="line">
            {tag}
            <span>sample {s.index}</span>
            <span className="muted">expected</span>
            <input aria-label={`expected answer of sample ${s.index} part ${s.part}`} value={ed.value} autoFocus disabled={ed.saving}
              autoComplete="off" spellCheck={false}
              onChange={(e) => setEditing({ ...ed, value: e.target.value, err: null })}
              onKeyDown={(e) => {
                if (e.key === "Enter") { e.preventDefault(); void save(s); }
                if (e.key === "Escape") { e.preventDefault(); setEditing(null); }
              }} />
            <button className="link-btn" disabled={ed.saving} onClick={() => void save(s)}>[save]</button>
            <button className="link-btn" disabled={ed.saving} onClick={() => setEditing(null)}>[cancel]</button>
          </div>
          <div className="hint">{ed.saving ? "saving…" : editHint(s)}{ed.err && <span className="bad"> · {ed.err}</span>}</div>
        </div>
      );
    }
    return (
      <div className="line" key={key} title={s.input}>
        {tag}
        <span>sample {s.index}</span>
        <span className="muted">{detail}</span>
        {s.provenance === "suggested" && (
          <>
            <button className="link-btn" onClick={() => props.onConfirm(s)}>[confirm]</button>
            {s === cTarget && <kbd>c</kbd>}
          </>
        )}
        {props.onEdit && <button className="link-btn" title="correct the expected answer" onClick={() => setEditing({ key, value: s.expected, err: null, saving: false })}>[edit]</button>}
        {props.onDrop && <button className="link-btn" title="remove this part's answer: the sample is no longer run for it" onClick={() => props.onDrop?.(s)}>[drop]</button>}
      </div>
    );
  };
  return (
    <section>
      <div className="sec-head">
        <span>-- samples --</span>
        <span className="keys">
          <button className="link-btn" onClick={() => { setAdding((x) => !x); setAddPart(props.part); setErr(null); }}>{adding ? "[close]" : "[+ add your own]"}</button>
          {" · "}<kbd>t</kbd> run samples
        </span>
      </div>
      {adding && (
        <form className="add-sample" onSubmit={(e) => { e.preventDefault(); void add(); }}>
          <label className="field-label" htmlFor="sample-input">sample input</label>
          <textarea id="sample-input" value={input} onChange={(e) => setInput(e.target.value)} rows={6} spellCheck={false} />
          <div className="field">
            <select aria-label="part" value={addPart} onChange={(e) => setAddPart(Number(e.target.value))}>
              <option value={1}>part 1</option><option value={2}>part 2</option>
            </select>
            <input aria-label="expected answer" placeholder="expected answer" value={answer} onChange={(e) => setAnswer(e.target.value)} autoComplete="off" spellCheck={false} />
            <button className="primary" disabled={!input.trim() || !answer.trim()}>[add]</button>
          </div>
          <div className="hint">added samples are confirmed: they gate your runs{err && <span className="bad"> · {err}</span>}</div>
        </form>
      )}
      {list.length === 0 ? <div className="empty">no samples yet</div> : [1, 2].map((part) => {
        const mine = list.filter((x) => x.part === part);
        if (mine.length === 0) return null;
        const sel = part === props.part;
        return (
          <div key={part} className={`sample-part${sel ? " selected" : ""}`}>
            <div className="sample-part-head">
              -- part {part} --
              {sel ? <span className="sel-mark"> ‹ selected</span> : <span className="muted"> <kbd>p</kbd> to select</span>}
            </div>
            <div className="list">{mine.map(line)}</div>
          </div>
        );
      })}
    </section>
  );
}

/** The runs table's columns for one run (the main list and the watch section). */
function RunRow(props: { r: Run; sel: boolean; solutions?: boolean; onClick: () => void }) {
  const { r } = props;
  return (
    <tr className={props.sel ? "selected" : undefined} onClick={props.onClick}>
      <td>#{r.seq}{r.trigger === "watch" && <span className="wmark" title="watch run: re-run on save">w</span>}{r.printed?.cut_at_ns !== undefined && <span className="vmark cut" title={r.output_note}>cut</span>}{variantTag(r) && <span className={`vmark ${variantTag(r)}`} title={`run in ${variantTag(r)} mode: its time includes debug output${r.variant === "draw" ? " and drawing" : ""}`}>{variantTag(r)}</span>}</td>
      <td>{clock(r.at)}</td>
      {props.solutions && <td>{r.solution ?? "main"}</td>}
      <td>{r.label}</td>
      <td>{r.part}</td>
      <td className={verdictClass(r.verdict)}>{r.verdict.replace("_", " ")}</td>
      <td className="answer">{r.answer ?? "–"}{r.refused && <span className="refused" title={r.refused === "known wrong" ? "submitted before, and wrong" : "outside what AoC's too high / too low hints allow"}>{r.refused}</span>}
        {r.differs && <span className="differs-mark" title={`${differsLabel(r)}\nruns (or benchmark runs) of this same code on this input printed these answers: it does not always give the same one`}>≠</span>}</td>
      <td className="num">{duration(r.metrics.wall_ns)}</td>
      <td className="num">{cpu(r.metrics.user_ns, r.metrics.sys_ns)}</td>
      <td className="num">{bytes(r.metrics.peak_rss)}</td>
      <td className="num muted">{r.metrics.instructions ?? "–"}</td>
    </tr>
  );
}

/** The run mode switch: what r, t and the watcher run in. */
function ModeSwitch(props: { mode?: ModeChoice; onMode?: () => void }) {
  if (!props.mode || !props.onMode) return null;
  return <><button className="link-btn" onClick={props.onMode} title={modeTitle(props.mode)}>[mode: {props.mode}]</button>{" · "}</>;
}

/**
 * A run's output and drawings: the output's tabs, with a draw tab first
 * when the run wrote frames files (one player per file), open by default.
 */
function RunViews(props: { r: Run; api?: Api; day?: number; loadOutput?: (id: string) => Promise<Chunk[]> }) {
  const { r } = props;
  const found = useDrawings(props.api, props.day, r.id, r.files ?? 0);
  const draw = found ? <DrawPanel drawings={found} /> : undefined;
  if (r.output && props.loadOutput) return <RunOutput id={r.id} load={props.loadOutput} draw={draw} />;
  if (!draw) return null;
  return <div className="run-output"><div className="tabs"><span className="link-btn on">[draw]</span></div>{draw}</div>;
}

/** The day's watcher (re-run on save): its toggle and status, by the runs header. */
function WatchHead(props: { watch?: WatchStatus; part: number; solution: string; mode?: ModeChoice; onToggle?: () => void; onSamplesOnly?: () => void }) {
  const w = props.watch;
  if (!props.onToggle) return null;
  if (!w) {
    return <><button className="link-btn" onClick={props.onToggle} title="re-run on every save: samples, then your input">[watch: off]</button> <kbd>w</kbd></>;
  }
  // Another mode: aoc run -watch -mode set it since.
  const wm = asMode(w.mode);
  const other = w.part !== props.part || (w.solution || "main") !== props.solution;
  const extra = [other && `part ${w.part}${w.solution ? ` · ${w.solution}` : ""}`, props.mode && wm !== props.mode && wm].filter(Boolean).join(" · ");
  return (
    <>
      <button className="link-btn" onClick={props.onToggle} title="stop re-running on save">[watch: on{extra ? ` (${extra})` : ""}]</button> <kbd>w</kbd>
      {" · "}<button className="link-btn" onClick={props.onSamplesOnly} title="for slow solutions: run only the samples on save">[samples only: {w.samples_only ? "on" : "off"}]</button>
    </>
  );
}

export function Runs(props: {
  runs: Run[]; selected: number; open: boolean; onSelect: (i: number) => void; solutions?: boolean;
  loadOutput?: (id: string) => Promise<Chunk[]>;
  api?: Api; day?: number;
  watch?: WatchStatus; part?: number; solution?: string; onWatch?: () => void; onSamplesOnly?: () => void;
  mode?: ModeChoice; onMode?: () => void; // the run mode switch
  limit?: number; onMore?: () => void; // a page at a time: the newest `limit` runs
}) {
  const cols = props.solutions ? 11 : 10;
  // Every run, newest first, a page at a time; the newest input runs are
  // pinned above so their result never scrolls away among samples and
  // watch runs.
  const main = props.runs;
  const limit = props.limit ?? RUNS_PAGE;
  const shown = main.slice(0, limit);
  const more = main.length - shown.length;
  const pinned = recentInputs(main);
  const disagree = differsSummary(main);
  const details = (r: Run) => (
    <tr key={r.id + "-d"} className="details">
      <td colSpan={cols}>
        {[
          r.reason && `reason: ${r.reason}`,
          r.expected && `expected: ${r.expected} (${r.expected_provenance})`,
          `executor: ${r.executor ?? "–"} · ${r.mode} · ${r.form ?? ""}${r.trigger === "watch" ? " · watch run (re-run on save)" : ""}`,
          `mode: ${runVariant(r)}${r.variant ? "" : " (recorded before modes)"}`,
          r.output_note,
          r.printed && !r.output_note && `printed: ${printedLine(r.printed)}`,
          r.files_note && `files: ${r.files_note}`,
          r.commit && `commit: ${r.commit.slice(0, 12)}${r.dirty ? " (dirty)" : ""}`,
          r.code && `code: ${r.code}`,
          r.refused && `submitting ${r.answer} would be refused: ${r.refused}`,
          r.differs && differsLabel(r),
          `self: ${duration(r.metrics.self_ns)} (indicative) · build: ${duration(r.metrics.build_ns)} (indicative)`,
          `input: ${r.input.slice(0, 16)}…`,
        ].filter(Boolean).join("\n")}
        <RunViews r={r} api={props.api} day={props.day} loadOutput={props.loadOutput} />
        {(r.files ?? 0) > 0 && props.api && props.day && <RunFiles api={props.api} day={props.day} id={r.id} cut={r.files_cut} note={r.files_note} />}
      </td>
    </tr>
  );
  const head = (
    <thead>
      <tr>
        <th>run</th><th>at</th>{props.solutions && <th>solution</th>}<th>input</th><th>part</th><th>verdict</th><th>answer</th>
        <th className="num">wall</th><th className="num">cpu</th><th className="num">peak mem</th><th className="num">instr</th>
      </tr>
    </thead>
  );
  return (
    <section>
      <div className="sec-head runs-head">
        <span>-- runs --{props.watch && <span className={`watch-status ${props.watch.state === "idle" ? "" : "warn"}`} role="status"> {statusText(props.watch)}</span>}</span>
        <span className="keys">
          <ModeSwitch mode={props.mode} onMode={props.onMode} />
          <WatchHead watch={props.watch} part={props.part ?? 1} solution={props.solution ?? "main"} mode={props.mode} onToggle={props.onWatch} onSamplesOnly={props.onSamplesOnly} />
        </span>
      </div>
      {disagree.map((d) => (
        <div key={d.differs} className="differs-line">⚠ same code, different answers on {d.label === "personal" ? "your input" : d.label}: {d.differs}</div>
      ))}
      {pinned.length > 0 && main.length > pinned.length && (
        <div className="table-wrap pinned">
          <div className="muted pinned-head">latest on your input</div>
          <table className="runs">
            <tbody>
              {pinned.map((r) => (
                <RunRow key={"p-" + r.id} r={r} sel={false} solutions={props.solutions} onClick={() => props.onSelect(main.indexOf(r))} />
              ))}
            </tbody>
          </table>
        </div>
      )}
      {main.length === 0 ? <div className="empty">no runs yet: <kbd>r</kbd> runs the samples, then your input{props.onWatch && <>; <kbd>w</kbd> re-runs them on every save</>}</div> : (
        <div className="table-wrap">
          <table className="runs">
            {head}
            <tbody>
              {shown.map((r, i) => {
                const sel = i === props.selected;
                return [
                  <RunRow key={r.id} r={r} sel={sel} solutions={props.solutions} onClick={() => props.onSelect(i)} />,
                  sel && props.open && details(r),
                ];
              })}
            </tbody>
          </table>
          {more > 0 && (
            <button className="link-btn runs-more" onClick={props.onMore}>[older: {Math.min(more, RUNS_PAGE)} more of {more} ▸]</button>
          )}
        </div>
      )}
      <div className="note"><kbd>j</kbd> <kbd>k</kbd> select · <kbd>enter</kbd> details · instr: measured in VM runs only · self and build times are indicative · w: a watch run (re-run on save) · debug, draw: the run's mode (its time includes that work) · cut: its output went past the recording cap</div>
    </section>
  );
}

export function DaySummary(props: { view: DayView }) {
  const { view } = props;
  const conf = view.samples.filter((s) => s.provenance === "confirmed");
  const pass = conf.filter((s) => s.last?.verdict === "correct").length;
  const toConfirm = view.samples.length - conf.length;
  const wrong = view.parts.filter((p) => p.wrong_count > 0).map((p) => `${p.wrong_count} (part ${p.part})`);
  const code = codeRow(view);
  const fetchedAt = fetchedRow(view);
  return (
    <section className="card">
      <div className="title">-- day {pad2(view.day)} --</div>
      <div className="kv">
        {view.parts.map((p) => <PartLine key={p.part} p={p} />)}
        {view.solutions.length > 1 && (
          <div><span>solutions</span><span>{view.solutions.map((s) => {
            const best = view.parts.map((p) => p.best_by_solution?.[s]).filter((x): x is number => x !== undefined);
            return `${s}${s === view.bench ? " (bench)" : ""}${best.length ? " " + best.map((b) => duration(b)).join(" / ") : ""}`;
          }).join(" · ")}</span></div>
        )}
        <div><span>samples</span><span>{view.samples.length === 0 ? "none" : `${pass} pass · ${toConfirm} to confirm`}</span></div>
        <div><span>wrong answers</span><span>{wrong.length ? wrong.join(", ") : "0"}</span></div>
        {code && <div><span>code</span><span title={code.title}>{code.text}</span></div>}
        {view.commit && <CommitLine s={view.commit} />}
        <div><span>fetched</span><span><span className="nowrap">story {fetchedAt.story}</span> · <span className="nowrap">input <span className={view.input ? undefined : "warn"} title={view.input ? undefined : "not fetched"}>{fetchedAt.input}</span></span></span></div>
      </div>
    </section>
  );
}

/** The day's commits from git: each part's solution commit, and whether the code changed since (C commits). */
function CommitLine({ s }: { s: CommitStatus }) {
  const row = commitRow(s);
  return <div><span>commit</span><span className={row.changed ? "warn" : undefined}
    title={row.changed ? "git status lists files of this day's code (its directories, shared code, module files): C commits them" : undefined}>{row.text}</span></div>;
}

function PartLine({ p }: { p: Part }) {
  if (p.accepted) {
    const st = p.star && starLine(p.star);
    return (
      <div><span className="nowrap">part {p.part} <span className="gold">*</span></span><span>{p.accepted} · {duration(p.best_wall_ns)}
        {st && <span className="solve-time" title={st.title}>{st.official} · <span className="muted">{st.yours}</span></span>}
      </span></div>
    );
  }
  if (p.latest) {
    return <div><span>part {p.part}</span><span className={verdictClass(p.latest.verdict)}>{p.latest.verdict.replace("_", " ")} · {duration(p.latest.metrics.wall_ns)}</span></div>;
  }
  return <div><span>part {p.part}</span><span className="muted">not run</span></div>;
}

export function SubmitCard(props: {
  part: Part; answer: string; onAnswer: (a: string) => void; onSubmit: () => void; busy: boolean; now: number;
  /** The answer's preview (null until it is in), what it is keyed by, and the acknowledgement given. */
  preview: Preview | null; pvKey: string; acked: string | null;
  /** Runs the answer's code again (determinism.ts runAgainLine); absent: not offered. */
  onRunAgain?: () => void;
}) {
  const { part } = props;
  const pv = part.preview;
  const cooldown = pv && pv.cooldown_until && Date.parse(pv.cooldown_until) > props.now
    ? `cooldown ${countdown(Date.parse(pv.cooldown_until) - props.now)}` : "cooldown: none";
  if (part.accepted) {
    return (
      <section className="card">
        <div className="title"><span>-- part {part.part} --</span></div>
        <div><span className="gold">*</span> solved: {part.accepted}</div>
      </section>
    );
  }
  const wrong = pv?.wrong ?? [];
  // The typed answer's warnings and hints; a refused one has none.
  const cur = props.preview;
  const warnings = cur && !cur.refusal ? cur.warnings ?? [] : [];
  const hints = cur && !cur.refusal ? cur.hints ?? [] : [];
  const btn = submitButton(props.pvKey, props.preview, props.acked);
  return (
    <section className="card">
      <div className="title"><span>-- submit part {part.part} --</span><kbd>s</kbd></div>
      <label htmlFor="answer" className="field-label">answer{part.from_run && props.answer === part.default_answer
        ? <span className={part.stale ? "warn" : undefined}> (from {part.from_watch ? "watch run" : "run"} #{part.from_run} · {part.stale ? "code changed since" : "current code"})</span>
        : props.answer.trim() !== "" && part.default_answer !== undefined && props.answer !== part.default_answer ? " (as typed)" : ""}</label>
      <form className="field" onSubmit={(e) => { e.preventDefault(); props.onSubmit(); }}>
        <input id="answer" value={props.answer} onChange={(e) => props.onAnswer(e.target.value)} autoComplete="off" spellCheck={false} />
        <button className={btn.ack ? "primary warn-btn" : "primary"} disabled={props.busy || props.answer.trim() === ""}>{btn.label}</button>
      </form>
      {warnings.length > 0 && (
        <ul className="submit-warnings" role="status" aria-label="warnings">
          {warnings.map((w) => <li key={w.code} className="warn">⚠ {w.text}</li>)}
        </ul>
      )}
      {hints.map((h) => <div key={h.code} className="hint">hint: {h.text}</div>)}
      <div className="hint">
        {props.onRunAgain && <><button type="button" className="link-btn" disabled={props.busy} onClick={props.onRunAgain} title="run this code once more (samples, then your input): if it prints another answer, the run list and this box say so">[run again]</button> · </>}
        {btn.note} · {cooldown}
      </div>
      {wrong.length > 0 && <div className="hint">wrong before: {wrong.map((w) => w.answer + (w.hint ? ` (${w.hint === "someone_else" ? "right for someone else" : w.hint.replace("_", " ")})` : "")).join(", ")}</div>}
      {pv?.bounds && <div className="hint">AoC said: answer {pv.bounds}</div>}
    </section>
  );
}

/**
 * The strip at the top of every view around an unlock (readystrip.ts): the
 * countdown with a way to the day (a click or G; it never moves by itself),
 * and amber, what would get in the way, each line with its fix.
 */
export function ReadyStrip(props: { strip: Strip; onGo: () => void; onFix: (p: Problem) => void; busy: boolean }) {
  const s = props.strip;
  return (
    <div className={`ready-strip${s.amber ? " amber" : ""}`} role="status" aria-label={`day ${s.day} unlock`}>
      {s.line && (
        <div className="strip-line">
          <span>{s.line}</span> · <button className="link-btn" onClick={props.onGo}>[go to day {s.day}]</button> <kbd>G</kbd>
        </div>
      )}
      {s.problems.map((p) => {
        const f = fix(p, s.day);
        return (
          <div className="strip-problem" key={p.code}>
            <span className={p.info ? "muted" : "warn"}>{p.info ? "note: " : "⚠ "}{p.text}</span>
            {f.button && <> · <button className="link-btn" disabled={props.busy && p.action !== "ask" && p.action !== "unlock"} onClick={() => props.onFix(p)}>{f.button}</button></>}
            {f.cmd && <span className="muted"> · {f.prefix ? `${f.prefix} ` : ""}<code>{f.cmd}</code></span>}
          </div>
        );
      })}
    </div>
  );
}

/**
 * The locked day's ready check. Around the unlock, the check's problems
 * (the strip's source) give its cookie, runs and notification lines their
 * fix, so the strip leaves those lines to it.
 */
export function ReadyCheck(props: {
  ready: Ready; autoFetch: boolean; notify: NotificationPermission | "unsupported"; onNotify: () => void; onUnlock: () => void;
  problems?: Problem[]; onWarm?: () => void;
}) {
  const r = props.ready;
  const vm = props.problems?.find((p) => p.code === "vm");
  const ok = (b: boolean, yes: string, no: string) => <span className={b ? "ok" : "warn"}>{b ? yes : no}</span>;
  return (
    <section className="card">
      <div className="title">-- ready check --</div>
      <div className="kv">
        <div><span>session cookie</span>{r.cookie === "test" ? <span className="warn">fake (test mode)</span>
          : r.cookie === "rejected" ? <span className="bad">rejected (expired?): aoc cookie set</span>
          : r.cookie === "off" ? <span className="muted">off by choice (no requests)</span>
          : r.cookie === "locked" ? <span className="bad" title={r.cookie_why}>locked: <button className="link-btn" onClick={props.onUnlock}>[unlock]</button> (approve in your SSH agent)</span>
          : ok(r.cookie === "stored", r.store === "agent" ? "stored (encrypted, SSH agent)" : "stored (file)", r.cookie === "missing" ? "missing: aoc cookie set" : "unreadable")}</div>
        <div><span>contact</span>{ok(r.contact || r.cookie === "test", "set", "missing in profile")}</div>
        <div><span>{r.contract === "missing" ? "contract" : r.contract}</span>{ok(r.contract !== "missing", "found", "not found")}</div>
        <div><span>runs</span>{vm?.action === "warm"
          ? <span className="warn">{vm.text}: <button className="link-btn" onClick={props.onWarm}>[warm VM]</button></span>
          : ok(!r.runs.includes("unavailable"), r.runs.replace("dev VM unavailable: ", "unavailable: "), r.runs.replace("dev VM unavailable: ", "unavailable: "))}</div>
        {r.runs === "native" && Object.entries(r.executors).map(([n, has]) => (
          <div key={n}><span>executor {n}</span>{ok(has, "ready", "not installed")}</div>
        ))}
        <div><span>auto-fetch</span>{r.cookie === "rejected" ? <span className="bad">paused</span> : ok(props.autoFetch, "on", "off")}</div>
        <div><span>notifications</span>{props.notify === "granted" ? <span className="ok">on</span>
          : props.notify === "unsupported" ? <span className="muted">unsupported</span>
          : props.notify === "denied" ? <span className={props.problems?.some((p) => p.code === "notify") ? "warn" : "muted"}>blocked: allow notifications for this site</span>
          : <button className="link-btn" onClick={props.onNotify}>[enable]</button>}</div>
      </div>
    </section>
  );
}

export function Keys(props: { locked: boolean }) {
  const rows: [string[], string][] = props.locked
    ? [[["h", "l"], "previous / next day"], [["g", "6"], "go to day"], [[":"], "command bar"], [["esc"], "close"]]
    : [[["h", "l"], "previous / next day"], [["g", "6"], "go to day"], [["p"], "switch part"], [["r"], "run (samples gate first)"],
      [["t"], "run samples only"], [["w"], "watch: re-run on save"], [["s"], "submit"], [["S"], "next solution"], [["i"], "input drawer"], [["b", "B"], "benchmark / measure again"], [["C"], "commit this part"], [[":"], "command bar"]];
  return (
    <section className="card plain">
      <div className="title"><span>-- keys --</span><span><kbd>?</kbd> all</span></div>
      <div className="keygrid">
        {rows.map(([ks, what]) => [
          <span key={what + "k"}>{ks.map((k, i) => <span key={k}>{i > 0 && " "}<kbd>{k}</kbd></span>)}</span>,
          <span key={what}>{what}</span>,
        ])}
      </div>
    </section>
  );
}

export const allKeys: [string, string][] = [
  ["h / l, ← / →", "previous / next day"], ["g + number", "go to day"], ["p", "switch part"],
  ["r", "run: samples gate first, then your input"], ["t", "run samples only"],
  ["w", "watch: re-run on every save (samples, then your input) for this part and solution; again: off"], ["s", "submit (always asks)"], ["S", "next solution of the day (r and t run it)"],
  ["b", "benchmark this part and solution (fresh VMs, 10 measured runs; results kept, and shared with the team when the commit is pushed)"],
  ["B", "benchmark again even if this exact code was measured already (b reuses that result)"],
  ["o", "year overview: stars, total and median runtime, box plots per part"],
  ["n", "start the day's code when it has none (aoc new; a new year starts its own repo)"],
  ["i", "the input drawer on your input: shape, characters, first lines, parsing traps; [copy], label and owner; samples' edit and drop (esc closes)"],
  ["c", "confirm the suggested sample for this part"], ["j / k", "select run"], ["enter", "run details"],
  ["C", "commit this part in your repo (aoc commit): the plan, its type, files and trailers; asks first, never pushes"],
  ["x / ctrl-c", "cancel the running command"],
  ["G", "go to the day that unlocks next (from 10 minutes before, until you have been there; the strip at the top)"],
  ["X", "skip the announced code creation (\"creating d02/ in 30 s\"; that day only, n still starts it)"],
  ["v", "next view: Mine, Team, Settings"], ["[ / ]", "older / newer event year"], ["r (Team)", "sync the stats repo"],
  [":", "command bar (the aoc CLI grammar)"], ["?", "this help"], ["esc", "close"],
];

/** The "about" part of the help overlay: version and self-update. */
export function About(props: {
  info: UpdateInfo | null; busy: boolean; message: string | null;
  onCheck: () => void; onUpdate: () => void; onRestart: () => void;
}) {
  const u = props.info;
  if (!u) return null;
  let status: ReactNode;
  if (u.restart) {
    status = <span className="warn">{u.restart} installed — restart to use it</span>;
  } else if (u.available) {
    status = <span className="warn">{u.latest} available{u.major ? " (new major version)" : ""}{u.waiting ? ` · waiting: ${u.waiting}` : ""}</span>;
  } else if (u.latest) {
    status = <span className="ok">up to date</span>;
  } else {
    status = <span className="muted">not checked yet</span>;
  }
  return (
    <div className="about" onClick={(e) => e.stopPropagation()}>
      <div className="muted" style={{ margin: "16px 0 8px" }}>-- about --</div>
      <div className="kv">
        <div><span>version</span><span>{u.version}</span></div>
        <div><span>updates</span><span>{u.release ? `${u.mode} · checked ${u.checked_at && !u.checked_at.startsWith("0001") ? new Date(u.checked_at).toLocaleString() : "never"}` : "built from source: git pull && make install"}</span></div>
        {u.release && <div><span>status</span>{status}</div>}
        {u.release && u.windows && u.windows.length > 0 && <div><span>quiet</span><span className="muted">{u.windows.join(" · ")}</span></div>}
        {u.error && <div><span>last error</span><span className="bad">{u.error}</span></div>}
      </div>
      {u.release && (
        <div className="actions" style={{ marginTop: 12 }}>
          <button className="ghost-btn" disabled={props.busy} onClick={props.onCheck}>[check now]</button>
          {u.available && !u.restart && <button className="primary" disabled={props.busy} onClick={props.onUpdate}>[update to {u.latest}]</button>}
          {u.restart && u.can_restart && <button className="primary" disabled={props.busy} onClick={props.onRestart}>[restart]</button>}
        </div>
      )}
      {props.message && <p className="muted" style={{ fontSize: 13 }}>{props.message}</p>}
    </div>
  );
}

function benchMarks(v: BenchVersion): string {
  return (v.canonical ? "" : " ≈") + (v.team ? " ⇡" : "") + (v.personal ? "" : " *");
}

/** Your own benchmarks for the day: newest code version first, per solution and part. */
/** Whether a history row is the result a cached benchmark reused (same part, measured then). */
function reusedRow(st: DayView["bench_status"], b: { part: number; at: string }): boolean {
  return st?.state === "cached" && !!st.reused && (!st.part || st.part === b.part) && Date.parse(st.reused) === Date.parse(b.at);
}

export function Benchmarks(props: { view: DayView; part: number; solution: string; onBench: (force?: boolean) => void }) {
  const { view } = props;
  const benchmarks = view.benchmarks ?? []; // a daemon from before benchmarks sends none
  const many = new Set(benchmarks.map((b) => b.solution)).size > 1 || view.solutions.length > 1;
  const line = benchLine(view.bench_status, view.bench_job, Date.now(), props.part);
  const busy = !!view.bench_job;
  const bench = <button className="link-btn" onClick={() => props.onBench()}>[{line?.retry ? "retry" : `bench part ${props.part}${props.solution !== "main" ? ` · ${props.solution}` : ""}`}]</button>;
  return (
    <section>
      {/* Title and keys on one line each; the status gets its own line, so a
          long one never squeezes the title. */}
      <div className="sec-head runs-head">
        <span>-- benchmarks --</span>
        {!busy && (
          <span className="keys">
            {bench} <kbd>b</kbd>
            {line?.again && <> · <button className="link-btn" onClick={() => props.onBench(true)}>[measure again]</button> <kbd>B</kbd></>}
          </span>
        )}
      </div>
      {line && <div className={`bench-line ${line.tone}`} role="status">{line.text}</div>}
      {benchmarks.length === 0 ? (
        <div className="empty">no benchmarks yet: <kbd>b</kbd> measures part {props.part} the way the team board does (a fresh VM per run, 2 warmups, 10 measured runs)</div>
      ) : (
        <div className="table-wrap">
          <table className="runs">
            <thead>
              <tr>{many && <th>solution</th>}<th>part</th><th>code</th><th className="num">median</th><th className="num">range</th><th>verdict</th><th>when</th></tr>
            </thead>
            <tbody>
              {benchmarks.map((b, i) => {
                const odd = benchUnreliable(b);
                return (
                <tr key={i} title={[b.reason, odd].filter(Boolean).join(" · ")}>
                  {many && <td>{b.solution}</td>}
                  <td>{b.part}</td>
                  <td><code>{b.code}</code></td>
                  <td className={`num${odd ? " unreliable" : ""}`}>{b.runs ? duration(b.median_ns) : "–"}{odd && b.runs ? " !" : ""}</td>
                  <td className={`num muted${odd ? " unreliable" : ""}`}>{b.runs ? `${duration(b.lo_ns)}–${duration(b.hi_ns)}` : "–"}{odd && b.runs ? " !" : ""}</td>
                  <td className={b.verdict === "correct" ? "ok" : b.verdict === "unverified" ? "warn" : "bad"}>{b.verdict.replace("_", " ")}{benchMarks(b)}{odd && <span className="differs" title={odd}>⚠ nondeterministic</span>}</td>
                  <td className="muted">{new Date(b.at).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}{reusedRow(view.bench_status, b) && <span className="warn" title="the benchmark you just started measured nothing: this is the result of the same code"> ↺ reused</span>}</td>
                </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <div className="note">median and range (without the fastest and slowest) of 10 measured runs on your input · ≈ benchmark gate failed (not comparable) · ⇡ also in the team's stats · * not your input{benchmarks.some((b) => b.nondeterministic) ? " · ! unreliable: its runs printed different answers, so they timed different work" : ""} · <code>aoc bench stats {view.day}</code></div>
    </section>
  );
}

/** A day with no code yet: say where it would go and offer to start it. */
export function StartCode(props: { view: DayView; onStart: () => void }) {
  const { view } = props;
  const year = view.year;
  return (
    <section>
      <div className="sec-head">
        <span>-- your code --</span>
        <span className="keys"><button className="link-btn" onClick={props.onStart}>[start]</button> <kbd>n</kbd></span>
      </div>
      <div className="empty">
        no code for day {view.day} yet in <code>{view.repo}</code>. [start] creates it from the templates
        {" "}(the first day of a year also creates that year's repo; one repo per year), or in a terminal:
        {" "}<code>aoc new -year {year} {view.day}</code>. Then <kbd>r</kbd> runs it.
      </div>
    </section>
  );
}
