import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type Ref } from "react";
import type { Api, BenchVersion, BestTime, Chunk, CommitStatus, DayView, Part, Preview, Problem, Ready, Run, UpdateInfo, GatewayInfo, WatchStatus } from "./api";
import { RUNS_PAGE, statusText } from "./watchfold";
import { benchUnreliable, differsLabel, differsSummary } from "./determinism";
import { RunOutput, type ExtraTab } from "./output";
import { ProfileTab } from "./profileview";
import { copyText } from "./clipboard";
import { FileTab, useRunFiles } from "./files";
import { FIRST_TAB, fileLabels, fileTab, newerHint, tabFile, type Tab as RunTab } from "./runtab";
import { bytes, clock, countdown, cpu, duration, pad2, printedLine, SOLVE_TITLE, unlockText } from "./format";
import { benchModeMark, benchTimingMark, bestText, runTimingMark, shownTime, type TimingMark } from "./timingmark";
import { checklist, codeRow, fetchedRow, SKIP_KEY } from "./unlockplan";
import { starLine } from "./solvetime";
import { benchLine, queueLines } from "./benchstatus";
import { commitRow } from "./commitflow";
import { benchRowStale } from "./solvestrip";
import { StoryText, type StorySamples } from "./storyview";
import { submitButton } from "./submitflow";
import { fix, type Strip } from "./readystrip";
import { asMode, modeTitle, runVariant, variantTag, variantTitle, type ModeChoice } from "./runmode";
import { PROFILE_TAB, profileFacts } from "./profilemodel";
import { OFF_TO } from "./publicmode";
import { usePublic } from "./publicview";
import { verdictClass, verdictText } from "./verdict";
import { OLDER_METHOD } from "./oldermethod";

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

export function Story(props: { view: DayView; auto: boolean; onFetch: () => void; onGo: (year: number, day: number) => void; samples: StorySamples }) {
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
  return <StoryText articles={view.articles} onGo={props.onGo} ss={props.samples} />;
}

/**
 * Whether the window is wide enough for every run column: below about
 * 1100 px cpu, peak mem and instr leave the list (they stay in the
 * details), the one hiding the owner approved.
 */
function useWide(): boolean {
  const q = "(min-width: 1100px)";
  const [wide, setWide] = useState(() => typeof matchMedia === "undefined" || matchMedia(q).matches);
  useEffect(() => {
    if (typeof matchMedia === "undefined") return;
    const m = matchMedia(q);
    const on = () => setWide(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return wide;
}

/** The run tables' columns, fixed widths so the tables above and under an open run line up. */
function RunCols(props: { solutions?: boolean; wide: boolean }) {
  return (
    <colgroup>
      <col style={{ width: "13ch" }} /><col style={{ width: "9ch" }} />{props.solutions && <col style={{ width: "12ch" }} />}
      <col style={{ width: "14ch" }} /><col style={{ width: "7ch" }} /><col style={{ width: "14ch" }} /><col />
      <col style={{ width: "12ch" }} />
      {props.wide && <><col style={{ width: "12ch" }} /><col style={{ width: "12ch" }} /><col style={{ width: "11ch" }} /></>}
    </colgroup>
  );
}

/** The runs table's columns for one run. */
function RunRow(props: { r: Run; sel: boolean; solutions?: boolean; wide: boolean; onClick: () => void; rowRef?: Ref<HTMLTableRowElement> }) {
  const { r } = props;
  return (
    <tr ref={props.rowRef} data-run={props.rowRef ? r.id : undefined} className={props.sel ? "selected" : undefined} onClick={props.onClick}>
      <td>#{r.seq}{r.trigger === "watch" && <span className="wmark" title="watch run: re-run on save">w</span>}{r.printed?.cut_at_ns !== undefined && <span className="vmark cut" title={r.output_note}>cut</span>}{variantTag(r) && <span className={`vmark ${variantTag(r)}`} title={variantTitle(r)}>{variantTag(r)}</span>}</td>
      <td>{clock(r.at)}</td>
      {props.solutions && <td>{r.solution ?? "main"}</td>}
      <td title={r.label}>{r.label}</td>
      <td>{r.part}</td>
      <td className={verdictClass(r.verdict)} title={r.verdict === "cancelled" ? "stopped before it finished: it never counts (best time, determinism, README, commit, benchmarks)" : undefined}>{verdictText(r)}</td>
      <td className="answer" title={r.answer}>{r.answer ?? "–"}{r.refused && <span className="refused" title={r.refused === "known wrong" ? "submitted before, and wrong" : "outside what AoC's too high / too low hints allow"}>{r.refused}</span>}
        {r.differs && <span className="differs-mark" title={`${differsLabel(r)}\nruns (or benchmark runs) of this same code on this input printed these answers: it does not always give the same one`}>≠</span>}</td>
      <RuntimeCell r={r} />
      {props.wide && <>
        <td className="num">{cpu(r.metrics.user_ns, r.metrics.sys_ns)}</td>
        <td className="num">{bytes(r.metrics.peak_rss)}</td>
        <td className="num muted">{r.metrics.instructions ?? "–"}</td>
      </>}
    </tr>
  );
}

/**
 * A run's time: its solve time (marked ⏱) when aoc's timing harness
 * measured one, else its process time; a profile run's loop median (prof).
 */
function RuntimeCell({ r }: { r: Run }) {
  const t = shownTime(r);
  const fb = runTimingMark(r);
  const title = t.solve ? `${SOLVE_TITLE} · process: ${duration(r.metrics.wall_ns)}`
    : r.variant === "profile" ? `${fb?.title} · process (the whole profile run): ${duration(r.metrics.wall_ns)}` : fb?.title;
  return <td className="num" title={title}>{duration(t.ns)}{t.solve && <span className="muted"> ⏱</span>}<Mark m={fb} /><Mark m={benchModeMark(r)} /></td>;
}

/** A timing mark after a time (timingmark.ts): quiet ones muted, fallbacks as a warning. */
function Mark({ m }: { m: TimingMark | null }) {
  if (!m) return null;
  return <span className={m.quiet ? "muted" : "warn"} title={m.title}> {m.mark}</span>;
}

/** The run mode switch: what r, t and the watcher run in. */
function ModeSwitch(props: { mode?: ModeChoice; onMode?: () => void }) {
  if (!props.mode || !props.onMode) return null;
  return <><button className="link-btn" onClick={props.onMode} title={modeTitle(props.mode)}>[mode: {props.mode}]</button>{" · "}</>;
}

/**
 * An open run's details, under its row: the facts, then its tabs (output,
 * stdout, stderr, one per file it wrote, logs, replay). The tab is the run
 * list's, so j / k keep it on the next run that has it.
 */
function RunDetails(props: {
  r: Run; api?: Api; day?: number; loadOutput?: (id: string) => Promise<Chunk[]>;
  tab: RunTab; onTab: (t: RunTab) => void; onClose: () => void;
}) {
  const { r } = props;
  const { list, err } = useRunFiles(props.api, props.day, r.id, r.files ?? 0);
  const [copied, setCopied] = useState<string | null>(null);
  // What an export of the replay or a drawing says it shows.
  const exportCtx = useMemo(() => ({ year: r.year, day: r.day, part: r.part }), [r.year, r.day, r.part]);
  // A profile run opens on its profile tab, before the output's (runtab.ts).
  const lead: ExtraTab[] = r.variant === "profile" ? [{ tab: PROFILE_TAB, label: "profile", title: "the profile: facts, patterns, diff and flame graphs (profile.json)", lead: true }] : [];
  const extra = [...lead, ...(list ? fileLabels(list.files.map((f) => f.name)).map((f) => ({
    tab: fileTab(f.name), label: f.label, title: `${f.name} · ${list.files.find((x) => x.name === f.name)?.size ?? 0} bytes`,
  })) : [])];
  const copy = (text: string) => {
    void copyText(text).then((ok) => { if (ok) { setCopied(text); setTimeout(() => setCopied(null), 1500); } });
  };
  const facts = [
    r.reason && `reason: ${r.reason}`,
    r.expected && `expected: ${r.expected} (${r.expected_provenance})`,
    `executor: ${r.executor ?? "–"} · ${r.mode} · ${r.form ?? ""}${r.trigger === "watch" ? " · watch run (re-run on save)" : ""}`,
    `mode: ${runVariant(r)}${r.variant ? "" : " (recorded before modes)"}${r.variant === "profile" ? " (aoc profile: profiled, not a benchmark; never a runtime or a best)" : ""}`,
    r.profile && profileFacts(r.profile),
    `cpu: ${cpu(r.metrics.user_ns, r.metrics.sys_ns)} · peak mem: ${bytes(r.metrics.peak_rss)} · instr: ${r.metrics.instructions ?? "–"}`,
    r.output_note,
    r.printed && !r.output_note && `printed: ${printedLine(r.printed)}`,
    (r.files ?? 0) > 0 && `files: ${r.files}${list ? ` (${fileLabels(list.files.map((f) => f.name)).map((f) => f.label).join(", ")})` : ""}${r.files_note ? ` · ${r.files_note}` : r.files_cut ? " · some were dropped: over 1000 files or 64 MiB, or links" : ""}`,
    r.commit && `commit: ${r.commit.slice(0, 12)}${r.dirty ? " (dirty)" : ""}`,
    r.code && `code: ${r.code}`,
    r.refused && `submitting ${r.answer} would be refused: ${r.refused}`,
    r.differs && differsLabel(r),
    r.metrics.solve_ns != null && `solve: ${duration(r.metrics.solve_ns)} (the solve call alone, aoc's timing harness) · process: ${duration(r.metrics.wall_ns)}`,
    r.timing_note,
    benchModeMark(r)?.title,
    `self: ${duration(r.metrics.self_ns)} (indicative) · build: ${duration(r.metrics.build_ns)} (indicative)`,
    `input: ${r.input.slice(0, 16)}…`,
  ].filter(Boolean).join("\n");
  return (
    <div className="body">
      <div className="facts">{facts}</div>
      {err && <div className="bad">files: {err}</div>}
      {props.loadOutput && (
        <RunOutput id={r.id} load={props.loadOutput} hasOutput={!!r.output} tab={props.tab} onTab={props.onTab} extra={extra} ctx={exportCtx}
          renderExtra={(t) => {
            if (t === PROFILE_TAB) {
              if (!props.api || !props.day) return null;
              return (r.files ?? 0) > 0 ? <ProfileTab api={props.api} day={props.day} r={r} list={list} />
                : <div className="muted">this profile run kept no files: it stopped before its report (its reason and output say why)</div>;
            }
            const name = tabFile(t);
            return name && list && props.api && props.day ? <FileTab api={props.api} day={props.day} id={r.id} name={name} list={list} ctx={exportCtx} /> : null;
          }}
          acts={(t) => {
            const name = tabFile(t);
            return (
              <>
                {name && list?.dir && <><button className="link-btn" onClick={() => copy(`${list.dir}/${name}`)} title={`${list.dir}/${name}`}>[{copied === `${list.dir}/${name}` ? "copied" : "copy path"}]</button>{" · "}</>}
                {name && list?.base && <><a className="link-btn" href={list.base + name} target="_blank" rel="noopener noreferrer">[open ↗]</a> <span className="muted">{name}</span>{" · "}</>}
                <button className="link-btn" onClick={props.onClose}>[esc] close</button>
              </>
            );
          }} />
      )}
    </div>
  );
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

/**
 * Keeps the open run's row (id) where it is on screen when runs arrive
 * above it. Browser scroll anchoring mostly does this already, but not
 * everywhere (not at the top of the page, for one); where it held, the row
 * did not move and this does nothing. Only a row that was on screen.
 */
function useKeepOnScreen(id: string | null) {
  const ref = useRef<HTMLTableRowElement>(null);
  const before = useRef<{ id: string; top: number } | null>(null);
  // Rendering comes before the DOM changes: where the row is now.
  const el = ref.current;
  before.current = id !== null && el?.dataset.run === id ? { id, top: el.getBoundingClientRect().top } : null;
  useLayoutEffect(() => {
    const b = before.current, now = ref.current;
    if (!b || now?.dataset.run !== b.id || b.top < 0 || b.top > window.innerHeight) return;
    const moved = Math.round(now.getBoundingClientRect().top - b.top);
    if (moved !== 0) window.scrollBy(0, moved);
  });
  return ref;
}

/** Publishes an element's height as a CSS variable (what sticks above a drawing: drawHeight). */
function useHeightVar(name: string) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const set = () => document.documentElement.style.setProperty(name, `${el.offsetHeight}px`);
    set();
    const ro = new ResizeObserver(set);
    ro.observe(el);
    return () => { ro.disconnect(); document.documentElement.style.removeProperty(name); };
  }, [name]);
  return ref;
}

/** The open run: its row pinned under the strip while its details are in view, then the details. */
function OpenRun(props: { children: ReactNode; row: ReactNode; cols: ReactNode; hint: string | null }) {
  const pin = useHeightVar("--pin-h");
  return (
    <div className="openrun">
      <div className="pin" ref={pin}>
        <table className="runs rt">{props.cols}<tbody>{props.row}</tbody></table>
        {props.hint && <div className="newline">{props.hint} · <kbd>K</kbd> jumps to it, <kbd>k</kbd> steps up</div>}
      </div>
      {props.children}
    </div>
  );
}

export function Runs(props: {
  runs: Run[]; selected: string | null; open: boolean; onSelect: (id: string) => void; solutions?: boolean;
  loadOutput?: (id: string) => Promise<Chunk[]>;
  api?: Api; day?: number;
  watch?: WatchStatus; part?: number; solution?: string; onWatch?: () => void; onSamplesOnly?: () => void;
  mode?: ModeChoice; onMode?: () => void; // the run mode switch
  limit?: number; onMore?: () => void; // a page at a time: the newest `limit` runs
  onClose?: () => void; // closes the open run's details
}) {
  // selected: the selected run's id, and open whether its details are (runsel.ts).
  const openRow = useKeepOnScreen(props.open ? props.selected : null);
  const wide = useWide();
  // The details tab, kept across runs (j / k) and while other tabs are shown.
  const [tab, setTab] = useState<RunTab>(FIRST_TAB);
  // Every run, newest first, a page at a time.
  const main = props.runs;
  const limit = props.limit ?? RUNS_PAGE;
  const shown = main.slice(0, limit);
  const more = main.length - shown.length;
  const disagree = differsSummary(main);
  const cols = <RunCols solutions={props.solutions} wide={wide} />;
  const head = (
    <thead>
      <tr>
        <th>run</th><th>at</th>{props.solutions && <th>solution</th>}<th>input</th><th>part</th><th>verdict</th><th>answer</th>
        <th className="num">wall</th>{wide && <><th className="num">cpu</th><th className="num">peak mem</th><th className="num">instr</th></>}
      </tr>
    </thead>
  );
  const row = (r: Run, ref?: Ref<HTMLTableRowElement>) => (
    <RunRow key={r.id} r={r} sel={r.id === props.selected} solutions={props.solutions} wide={wide} onClick={() => props.onSelect(r.id)} rowRef={ref} />
  );
  const at = props.open ? shown.findIndex((r) => r.id === props.selected) : -1;
  const above = at < 0 ? shown : shown.slice(0, at);
  const below = at < 0 ? [] : shown.slice(at + 1);
  const open = at < 0 ? null : shown[at];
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
      {main.length === 0 ? <div className="empty">no runs yet: <kbd>r</kbd> runs the samples, then your input{props.onWatch && <>; <kbd>w</kbd> re-runs them on every save</>}</div> : (
        <div className="runs-list">
          <table className="runs rt">{cols}{head}<tbody>{above.map((r) => row(r))}</tbody></table>
          {open && (
            <OpenRun cols={cols} row={row(open, openRow)} hint={newerHint(main, open.id)}>
              <RunDetails r={open} api={props.api} day={props.day} loadOutput={props.loadOutput} tab={tab} onTab={setTab} onClose={() => props.onClose?.()} />
            </OpenRun>
          )}
          {below.length > 0 && <table className="runs rt">{cols}<tbody>{below.map((r) => row(r))}</tbody></table>}
          {more > 0 && (
            <button className="link-btn runs-more" onClick={props.onMore}>[older: {Math.min(more, RUNS_PAGE)} more of {more} ▸]</button>
          )}
        </div>
      )}
      <div className="note"><kbd>j</kbd> <kbd>k</kbd> select · <kbd>enter</kbd> details under the row · <kbd>K</kbd> the newest run · <kbd>esc</kbd> closes · instr: measured in VM runs only{wide ? "" : " (cpu, peak mem and instr are in the details at this width)"} · self and build times are indicative · w: a watch run (re-run on save) · debug, draw: the run's mode (its time includes that work) · profile: aoc profile (prof: the profiled loop's median call, not a benchmark, never a best; its details open on the profile tab) · cut: its output went past the recording cap</div>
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
  // Two columns, the parts left and the day's facts right; one column, parts
  // first, below about 1100 px (day.css). Labels in a fixed column, values
  // right after them.
  return (
    <section className="day-facts" aria-label={`day ${view.day} facts`}>
      <div className="sec-head"><span>-- day {pad2(view.day)} --</span></div>
      <div className="facts-cols">
        <div className="facts">
          {view.parts.map((p) => <PartLine key={p.part} p={p} />)}
          {view.solutions.length > 1 && (
            <div><span>solutions</span><span>{view.solutions.map((s) => {
              const best = view.parts.map((p) => p.best_by_solution?.[s]).filter((x): x is BestTime => x !== undefined);
              return `${s}${s === view.bench ? " (bench)" : ""}${best.length ? " " + best.map((b) => bestText(b).text).join(" / ") : ""}`;
            }).join(" · ")}</span></div>
          )}
        </div>
        <div className="facts">
          <div><span>samples</span><span>{view.samples.length === 0 ? "none" : `${pass} pass · ${toConfirm} to confirm`}</span></div>
          <div><span>wrong answers</span><span>{wrong.length ? wrong.join(", ") : "0"}</span></div>
          {code && <div><span>code</span><span title={code.title}>{code.text}</span></div>}
          {view.main_notes?.map((n) => (
            <div key={n}><span>main</span><span className="warn" title="aoc times speed runs and benchmarks with a main of its own (timing harness); see the day template's main">{n}</span></div>
          ))}
          {view.commit && <CommitLine s={view.commit} />}
          <div><span>fetched</span><span><span className="nowrap">story {fetchedAt.story}</span> · <span className="nowrap">input <span className={view.input ? undefined : "warn"} title={view.input ? undefined : "not fetched"}>{fetchedAt.input}</span></span></span></div>
        </div>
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
    const best = bestText({ ns: p.best_ns, timing: p.best_timing, source: p.best_source, canonical: p.best_canonical, older_method: p.best_older_method });
    return (
      <div><span className="nowrap">part {p.part} <span className="gold">★</span></span><span>{p.accepted} · <span title={best.title}>{best.text}</span>
        {st && <span className="solve-time" title={st.title}>{st.official} · <span className="muted">{st.yours}</span></span>}
      </span></div>
    );
  }
  if (p.latest) {
    const t = shownTime(p.latest);
    return <div><span>part {p.part}</span><span className={verdictClass(p.latest.verdict)}>{p.latest.verdict.replace("_", " ")} · {duration(t.ns)}{t.solve && " ⏱"}<Mark m={runTimingMark(p.latest)} /></span></div>;
  }
  return <div><span>part {p.part}</span><span className="muted">not run</span></div>;
}

export function SubmitCard(props: {
  part: Part; answer: string; onAnswer: (a: string) => void; onSubmit: () => void; busy: boolean; now: number;
  /** The answer's preview (null until it is in), what it is keyed by, and the acknowledgement given. */
  preview: Preview | null; pvKey: string; acked: string | null;
  /** Runs the answer's code again (determinism.ts runAgainLine); absent: not offered. */
  onRunAgain?: () => void;
  /** Focus the answer box when shown (the strip's submit box). */
  autoFocus?: boolean;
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
  const pub = !!usePublic();
  return (
    <section className="card">
      <div className="title"><span>-- submit part {part.part} --</span><kbd>s</kbd></div>
      <label htmlFor="answer" className="field-label">answer{part.from_run && props.answer === part.default_answer
        ? <span className={part.stale ? "warn" : undefined}> (from {part.from_watch ? "watch run" : "run"} #{part.from_run} · {part.stale ? "code changed since" : "current code"})</span>
        : props.answer.trim() !== "" && part.default_answer !== undefined && props.answer !== part.default_answer ? " (as typed)" : ""}</label>
      <form className="field" onSubmit={(e) => { e.preventDefault(); props.onSubmit(); }}>
        <input id="answer" value={props.answer} onChange={(e) => props.onAnswer(e.target.value)} autoComplete="off" spellCheck={false} autoFocus={props.autoFocus} />
        <button className={btn.ack && !pub ? "primary warn-btn" : "primary"} disabled={props.busy || props.answer.trim() === "" || pub} title={pub ? OFF_TO("submit") : undefined}>{pub ? "submit" : btn.label}</button>
      </form>
      {pub && <div className="warn">{OFF_TO("submit")}: the answer shown is a fake</div>}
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

export const allKeys: [string, string][] = [
  ["h / l, ← / →", "previous / next day"], ["g + number", "go to day"], ["g n", "the next day with a part open (the newest, else the first); the strip offers it once a day is done"],
  ["p", "switch part"],
  ["f / F", "next / previous tab of the day view: story, inputs, runs, stats, keys"],
  ["r", "run: samples gate first, then your input"], ["t", "run samples only"],
  ["w", "watch: re-run on every save (samples, then your input) for this part and solution; again: off"], ["s", "submit (always asks); the strip's ✎ opens the submit box to edit the answer"], ["S", "next solution of the day (r and t run it)"],
  ["b", "benchmark this part and solution, from any tab (fresh VMs, 10 measured runs; results kept, and shared with the team when the commit is pushed)"],
  ["B", "benchmark again even if this exact code was measured already (b reuses that result)"],
  ["o", "year overview: the year strip, per-day table and box plots (j/k move through the days, enter opens one, esc back)"],
  ["n", "start the day's code when it has none (aoc new; a new year starts its own repo)"],
  ["i", "the inputs tab on your input: shape, characters, first lines, parsing traps; [copy], label and owner; samples' edit and drop (esc closes the entry)"],
  ["c", "confirm the first unconfirmed sample in story order; only while the story or the inputs tab is shown"],
  ["j / k", "select run (the runs tab; from another tab, goes there); with details open, the details follow, on the same tab"],
  ["K", "the newest run (k steps up one)"], ["enter", "run details under the row (the runs tab)"],
  ["C", "commit this part in your repo (aoc commit): the plan, its type, files and trailers; asks first, never pushes"],
  ["x / ctrl-c", "cancel the running command (in the command bar's input: ctrl-c only)"],
  ["G", "go to the day that unlocks next (from 10 minutes before, until you have been there; the solve strip, or the strip at the top)"],
  ["X", "skip the announced code creation (\"creating d02/ in 30 s\"; that day only, n still starts it)"],
  ["v", "next view: Mine, Team, Settings"], ["[ / ]", "older / newer event year"], ["r (Team)", "sync the stats repo"],
  [":", "command bar (the aoc CLI grammar; a unique prefix runs its command, but submit and deleting commands need their full name); with the bar open but not focused, back to its input"], ["?", "the keys tab (the day view), this help elsewhere"], ["esc", "close"],
  [": tab", "complete from the suggestions for what is typed"], [": ↑ / ↓", "move through the suggestions (none is picked until you move); on an empty line ↑ is history"],
  [": enter", "run the picked suggestion when it is a whole command, else what is typed; blocked while a command runs"],
  [": ctrl-p / ctrl-n", "older / newer history at any time; ↓ past the newest comes back to the half-typed line"],
  [": esc", "hide the suggestions, then close the bar; while a command runs, hide the bar (the run goes on and its toast shows); ctrl-c cancels it"],
  [": pgup / pgdn, ctrl-f", "scroll the output, search it (enter / shift-enter: next / previous match; esc: back to the input)"],
  [": home / end", "on an empty line: the output's start / end (on a typed line: the caret)"],
  [": typing", "in the bar every letter, plain or with shift, is text: hotkeys there need ctrl/alt or are keys like enter, esc, tab, arrows"],
  [": g / G, /, n / N", "with the output itself focused (click it): start / end, search, next / previous match; esc or : back to the input"],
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
  return (v.canonical ? "" : " ≈") + (v.team ? " ⇡" : "") + (v.personal ? "" : " *") + (v.older_method ? " °" : "");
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
  const queue = queueLines(view.bench_status);
  const bench = <button className="link-btn" onClick={() => props.onBench()}>[{line?.retry ? "retry" : `bench part ${props.part}${props.solution !== "main" ? ` · ${props.solution}` : ""}`}]</button>;
  // Before acceptance the table is dimmed, and says why (b still works).
  const accepted = !!view.parts.find((p) => p.part === props.part)?.accepted;
  return (
    <section>
      {/* Title and keys on one line each; the status gets its own line, so a
          long one never squeezes the title. */}
      <div className="sec-head runs-head">
        <span>-- benchmarks --</span>
        {/* Always offered: a request while one runs queues behind it. */}
        <span className="keys">
          {bench} <kbd>b</kbd>
          {line?.again && <> · <button className="link-btn" onClick={() => props.onBench(true)}>[measure again]</button> <kbd>B</kbd></>}
        </span>
      </div>
      {line && <div className={`bench-line ${line.tone}`} role="status">{line.text}</div>}
      {queue.length > 0 && <div className="bench-why muted" title="benchmark jobs waiting, in line">queue: {queue.join(" · ")}</div>}
      {!accepted && <div className="bench-why muted">part {props.part} is not accepted yet: benchmarks compare accepted solutions, so this is dimmed until then (<kbd>b</kbd> measures it anyway, from any tab)</div>}
      {benchmarks.length === 0 ? (
        <div className="empty">no benchmarks yet: <kbd>b</kbd> measures part {props.part} the way the team board does (10 measured runs, each in a fresh VM after 2 warmup calls there)</div>
      ) : (
        <div className={`table-wrap${accepted ? "" : " dimmed"}`}>
          <table className="runs">
            <thead>
              <tr>{many && <th>solution</th>}<th>part</th><th>code</th><th className="num">median</th><th className="num">range</th><th>verdict</th><th>when</th></tr>
            </thead>
            <tbody>
              {benchmarks.map((b, i) => {
                const odd = benchUnreliable(b);
                return (
                <tr key={i} title={[b.reason, odd, b.older_method && OLDER_METHOD].filter(Boolean).join(" · ")}>
                  {many && <td>{b.solution}</td>}
                  <td>{b.part}</td>
                  <td><code>{b.code}</code>{benchRowStale(b, view.commit, view.code_hash) && <span className="stale-mark" title="benchmarked on other code than the day's code now"> ◷</span>}</td>
                  <td className={`num${odd ? " unreliable" : ""}`} title={b.timing === "harness" ? `${SOLVE_TITLE} · process median: ${duration(b.wall_median_ns)}` : undefined}>{b.runs ? duration(b.median_ns) : "–"}{b.timing === "harness" && b.runs ? " ⏱" : ""}{b.runs ? <Mark m={benchTimingMark(b)} /> : null}{odd && b.runs ? " !" : ""}</td>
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
      <div className="note">median and range (without the fastest and slowest) of 10 measured runs on your input{benchmarks.some((b) => b.timing === "harness") ? " · ⏱ the solve call alone (aoc's timing harness), not the process" : ""}{benchmarks.some((b) => b.timing === "process") ? " · ~ the timing harness was asked for, but this is the process's time (hover: why)" : ""} · ≈ benchmark gate failed (not comparable) · ⇡ also in the team's stats · * not your input · ◷ benchmarked on other code than the day's now{benchmarks.some((b) => b.older_method) ? " · ° older method (warmups in other VMs): not comparable, b measures it again" : ""}{benchmarks.some((b) => b.nondeterministic) ? " · ! unreliable: its runs printed different answers, so they timed different work" : ""} · <code>aoc bench stats {view.day}</code></div>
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
