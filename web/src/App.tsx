import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
// 36: the top of the page and the year overview view.
import { Calendar, Header, Years } from "./top";
import { YearView } from "./yearview";
import { stepDay } from "./yearmodel";
import { expandPrefix, parseDash, profileLine, scope, type DashCtx } from "./dashcmd";
import { Api, type YearOverview, type BenchView, type CommandResult, type DayView, type Preview, type Problem, type Sample, type State, type TeamView, type UpdateInfo } from "./api";
import { cmdOutMax, CommandBar, resultOut, type CmdOut } from "./CommandBar";
import { LiveLog } from "./outview";
import { OutputPagesCtx, type OutputPages } from "./output";
import { pad2, unlockText, clock, elapsed } from "./format";
import { flushPending, handleKey, type KeyState } from "./keys";
import { RUNS_PAGE, nextAnswer, watchToast } from "./watchfold";
import { TOP, pick, resolveSel, type RunSel } from "./runsel";
import { runAgainLine } from "./determinism";
import { cachedText, requestText } from "./benchstatus";
import { loadMode, modeFlag, nextMode, saveMode, type ModeChoice } from "./runmode";
import { earlyBanner, showChecklist, SKIP_KEY, skipTarget } from "./unlockplan";
import { ackKey, answerRun, previewKey, submitLine, submitStep } from "./submitflow";
import { START_EVENTS, startOnInteraction, wantsStart } from "./solvetime";
import { STALE_MS, noticeKey, notifyProblem, onTheDay, strip as readyStrip, unlockNotice, visitedKey, visits, watchMove } from "./readystrip";
import {
  Benchmarks, StartCode, fetchProgress, DaySummary, Locked, ReadyCheck, ReadyStrip, Runs, Story,
} from "./views";
import { Team } from "./team";
import { CatchUpDialog, CommitDialog } from "./commit";
import { StaleDialog } from "./stale";
import { benchPartsName, canCommit } from "./commitflow";
import { Settings } from "./settings";
import { declinePrompt, deletePrompt, dropPrompt, sampleConfirmLine, sampleDeclineLine, sampleDeleteLine, sampleRestoreLine } from "./sampleedit";
import { InputDrawer, InputsCard } from "./inputs";
import { iTarget } from "./inputsmodel";
import { nextOpenDay, solveStrip, type StripAction } from "./solvestrip";
import { DayTabs, HelpBody, SolveStrip, SubmitBox } from "./dayview";
import { afterUnlock, confirmVisible, stepTab, tabLabels, type DayTab } from "./daytabs";
import { confirmTarget, sampleKey } from "./storysamples";
import { armed, armIn, confirmKey, restoreTarget } from "./confirmkeys";
import { loadPublic, newFaker, OFF_TO, outputKinds, publicApi, savePublic } from "./publicmode";
import { PublicCtx } from "./publicview";
import { ErrorBoundary } from "./crash";

type Tab = "mine" | "team" | "settings";
const tabs: Tab[] = ["mine", "team", "settings"];

interface Toast { ok: boolean; text: string; more: boolean }

/** A one-line summary of a command's result: its last output line. */
export function toastFor(res: CommandResult): Toast {
  const ok = res.code === 0;
  const lines = (ok ? res.stdout : res.stderr || res.stdout).split("\n").map((l) => l.trim()).filter(Boolean);
  const text = lines.length ? lines[lines.length - 1].replace(/^aoc [a-z ]+: /, "") : ok ? `${res.args.join(" ")}: done` : `${res.args.join(" ")} failed`;
  return { ok, text, more: lines.length > 1 || (!ok && !!res.stdout) };
}

// Paths: /, /day/N, /team, /settings, each optionally under /YYYY (another
// year than the default one).
function splitPath(): { year: number | null; rest: string } {
  const m = /^\/(\d{4})(\/.*)?$/.exec(location.pathname);
  return m ? { year: Number(m[1]), rest: m[2] ?? "/" } : { year: null, rest: location.pathname };
}

function tabFromPath(): Tab {
  const { rest } = splitPath();
  return rest === "/team" ? "team" : rest === "/settings" ? "settings" : "mine";
}

function dayFromPath(): number | null {
  const m = /^\/day\/(\d+)/.exec(splitPath().rest);
  return m ? Number(m[1]) : null;
}

/** Appends -year to a command line when another year than the default is shown. */
export function withYear(line: string, year: number | null, def: number | undefined): string {
  if (year === null || year === def || /(^|\s)-{1,2}year(\s|=|$)/.test(line)) return line;
  return `${line} -year ${year}`;
}

/**
 * The day to open first when the URL names none: the newest unlocked day of
 * the current event; for another year, the newest day already stored (so a
 * year switch lands on something to read, not on a fetch).
 */
export function defaultDay(st: State): number {
  const unlocked = st.days.filter((d) => !d.locked);
  if (st.year !== st.default_year) {
    const stored = unlocked.filter((d) => d.story_parts > 0);
    if (stored.length) return stored[stored.length - 1].day;
  }
  return unlocked.length ? unlocked[unlocked.length - 1].day : 1;
}

function notifyPermission(): NotificationPermission | "unsupported" {
  return typeof Notification === "undefined" ? "unsupported" : Notification.permission;
}

// Per-day markers shared by the tabs (the visit, the sent notification).
// Storage may be missing or throw (private windows): then this tab keeps
// its own, which only risks a second notification from another tab.
const marks = new Set<string>();
function marked(key: string): boolean {
  if (marks.has(key)) return true;
  try { return localStorage.getItem(key) === "1"; } catch { return false; }
}
function mark(key: string) {
  marks.add(key);
  try { localStorage.setItem(key, "1"); } catch { /* this tab remembers */ }
}

export function App(props: { token: string }) {
  const [year, setYear] = useState<number | null>(splitPath().year);
  // Public mode (13): kept per browser; while on, the Api fakes private data
  // on the way in and refuses whatever would send a fake back (publicmode.ts).
  // The fakes and timing factors are one set per page load.
  const [pub, setPubState] = useState(() => { try { return loadPublic(localStorage); } catch { return false; } });
  const [faker] = useState(() => newFaker());
  const fk = pub ? faker : null;
  const setPub = useCallback((on: boolean) => {
    setPubState(on);
    try { savePublic(localStorage, on); } catch { /* this tab remembers */ }
  }, []);
  const api = useMemo(() => {
    const a = new Api(props.token, year ?? undefined);
    return pub ? publicApi(a, faker) : a;
  }, [faker, props.token, pub, year]);
  const [state, setState] = useState<State | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [day, setDay] = useState<number | null>(dayFromPath());
  // Whether the person chose this day (click, h/l, g, a /day/N link); only
  // a chosen day is fetched on demand, never one the dashboard landed on.
  const [picked, setPicked] = useState(dayFromPath() !== null);
  const pickDay = useCallback((d: number) => { setPicked(true); setDay(d); }, []);
  const [tab, setTab] = useState<Tab>(tabFromPath());
  const [team, setTeam] = useState<TeamView | null>(null);
  const [teamErr, setTeamErr] = useState<string | null>(null);
  const [benchView, setBenchView] = useState<BenchView | null>(null);
  const [view, setView] = useState<DayView | null>(null);
  const [part, setPart] = useState<number | null>(null);
  const [solution, setSolution] = useState("main");
  const [sel, setSel] = useState<RunSel>(TOP); // the run list's cursor, kept by run id (runsel.ts)
  const [runLimit, setRunLimit] = useState(RUNS_PAGE); // the run list shows a page at a time
  const [details, setDetails] = useState(false);
  // The input drawer: the entry it shows (null: closed).
  const [drawer, setDrawer] = useState<string | null>(null);
  const [cmd, setCmd] = useState<string | null>(null);
  // Whether the bar is open now, for a command that ends after esc hid it (its toast).
  const cmdOpen = useRef(false);
  cmdOpen.current = cmd !== null;
  const [last, setLast] = useState<CmdOut | null>(null);
  const [toast, setToast] = useState<Toast | null>(null);
  // A confirmation the running command waits on; answer resolves it.
  const [confirm, setConfirm] = useState<{ prompt: string; answer: (yes: boolean) => void } | null>(null);
  // The confirm takes the focus when it appears and gives it back when
  // answered (confirmkeys.ts): keys typed in the command bar never answer it.
  const confirmBox = useRef<HTMLDivElement>(null);
  // When the shown confirm appeared: its keys and its buttons' look both
  // read armed() off this (confirmkeys.ts); the timer re-renders at arm time.
  const confirmOpened = useRef<{ for: object; at: number } | null>(null);
  const [, setConfirmArmTick] = useState(0);
  const confirmArmed = confirm !== null && confirmOpened.current?.for === confirm && armed(performance.now() - confirmOpened.current.at);
  useEffect(() => {
    if (!confirm) return;
    const saved = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const opened = { for: confirm, at: performance.now() };
    confirmOpened.current = opened;
    confirmBox.current?.focus({ preventScroll: true });
    let timer = 0;
    const tick = () => {
      const left = armIn(performance.now() - opened.at);
      if (left > 0) timer = window.setTimeout(tick, left);
      else setConfirmArmTick((n) => n + 1);
    };
    tick(); // the first render showed it not armed
    return () => {
      window.clearTimeout(timer);
      const usable = saved !== null && saved !== document.body && saved.isConnected;
      restoreTarget(saved, usable, document.getElementById("cmd"))?.focus({ preventScroll: true });
    };
  }, [confirm]); // each prompt (submit's warnings ask again) arms anew
  const [help, setHelp] = useState(false);
  // The commit dialog (C) for the shown day, part and solution.
  const [committing, setCommitting] = useState(false);
  // The catch-up dialog (the year strip's button): aoc commit -all.
  const [catchingUp, setCatchingUp] = useState(false);
  // The stale re-bench's dialog (header "N not current", command bar stale): open, with the older tick and [a] preset.
  const [staleOpen, setStaleOpen] = useState<{ older?: boolean; all?: boolean } | null>(null);
  const [answer, setAnswer] = useState("");
  // The submit box (the strip's ✎): the answer, editable, with the submit card's details.
  const [submitOpen, setSubmitOpen] = useState(false);
  // The day view's tab (daytabs.ts); the one ? came from, to go back to.
  const [dayTab, setDayTabState] = useState<DayTab>("story");
  const keysFrom = useRef<DayTab>("story");
  // The story's samples in story order (c confirms the first unconfirmed),
  // and the story's [edit] / [use as sample] requests for the inputs tab.
  const [storyOrder, setStoryOrder] = useState<string[]>([]);
  const [editReq, setEditReq] = useState<{ id: string; part: number; n: number } | null>(null);
  const [prefill, setPrefill] = useState<{ input: string; answer: string; part: number; n: number } | null>(null);
  // Part 2's story arrived while out of sight (topic 7): the strip links to it.
  const [p2Pending, setP2Pending] = useState(false);
  // Whether you scrolled (wheel, touch, a scroll key) since the last submit.
  const scrolledSinceSubmit = useRef(true);
  useEffect(() => {
    const on = () => { scrolledSinceSubmit.current = true; };
    const key = (e: KeyboardEvent) => { if (["PageUp", "PageDown", "Home", "End", " ", "ArrowUp", "ArrowDown"].includes(e.key)) on(); };
    window.addEventListener("wheel", on, { passive: true });
    window.addEventListener("touchmove", on, { passive: true });
    window.addEventListener("keydown", key);
    return () => { window.removeEventListener("wheel", on); window.removeEventListener("touchmove", on); window.removeEventListener("keydown", key); };
  }, []);
  // Each tab's page scroll, so coming back finds it where it was.
  const tabScroll = useRef<Partial<Record<DayTab, number>>>({});
  const setDayTab = useCallback((t: DayTab) => {
    setDayTabState((cur) => {
      if (cur === t) return cur;
      tabScroll.current[cur] = window.scrollY;
      if (t === "keys") keysFrom.current = cur;
      return t;
    });
  }, []);
  useLayoutEffect(() => {
    const y = tabScroll.current[dayTab];
    if (y !== undefined) window.scrollTo(0, y);
  }, [dayTab]);
  const [busy, setBusy] = useState(false);
  const [skew, setSkew] = useState(0); // server clock minus browser clock (fake time in test mode)
  const [tick, setTick] = useState(Date.now());
  const [notify, setNotify] = useState(notifyPermission);
  const [upd, setUpd] = useState<UpdateInfo | null>(null);
  const [updBusy, setUpdBusy] = useState(false);
  const [updMsg, setUpdMsg] = useState<string | null>(null);
  const keyState = useRef<KeyState>({ pending: null });
  const keyTimer = useRef<number | undefined>(undefined);
  const [jump, setJump] = useState<string | null>(null); // a g jump waiting for digits (shown in the footer)
  const [overview, setOverview] = useState<YearOverview | null>(null);
  // The run mode r, t and the watcher use: the runs header's switch, kept
  // per browser (runmode.ts).
  const [runMode, setRunMode] = useState<ModeChoice>(() => { try { return loadMode(localStorage); } catch { return "auto"; } });
  const [ovOpen, setOvOpen] = useState(() => { try { return localStorage.getItem("aoc.overview") === "1"; } catch { return false; } });
  const toggleOverview = useCallback(() => setOvOpen((o) => {
    try { localStorage.setItem("aoc.overview", o ? "0" : "1"); } catch { /* per-viewer convenience */ }
    return !o;
  }), []);
  // 36: the year overview is a view; enter, esc and a click on a day leave it.
  const closeOverview = useCallback(() => {
    try { localStorage.setItem("aoc.overview", "0"); } catch { /* per-viewer convenience */ }
    setOvOpen(false);
  }, []);
  const seenStory = useRef<Map<number, number>>(new Map());
  // When the state last loaded, and whether the latest try failed: the
  // strip's "daemon not reachable".
  const [stateOK, setStateOK] = useState({ at: Date.now(), failed: false });

  const now = tick + skew;

  // Like loadDay: only the newest request's answer may land.
  const stateSeq = useRef(0);
  const loadState = useCallback(async () => {
    const seq = ++stateSeq.current;
    api.yearOverview().then((o) => { if (seq === stateSeq.current) setOverview(o); }, () => { /* not essential */ });
    try {
      const st = await api.state();
      if (seq !== stateSeq.current) return st;
      setSkew(Date.parse(st.now) - Date.now());
      // Desktop notification when a day's story arrives.
      for (const d of st.days) {
        const before = seenStory.current.get(d.day);
        if (before === 0 && d.story_parts > 0 && notifyPermission() === "granted") {
          new Notification(`Day ${d.day} is ready`, { body: "Story and input fetched." });
        }
        seenStory.current.set(d.day, d.story_parts);
      }
      setState(st);
      setError(null);
      setStateOK({ at: Date.now(), failed: false });
      return st;
    } catch (e) {
      setError(String(e instanceof Error ? e.message : e));
      setStateOK((s) => ({ ...s, failed: true }));
      return null;
    }
  }, [api]);

  const loadUpdate = useCallback(async () => {
    try { setUpd(await api.update()); } catch { /* not essential */ }
  }, [api]);

  const updateAction = useCallback(async (what: "check" | "apply" | "restart") => {
    setUpdBusy(true);
    setUpdMsg(null);
    try {
      if (what === "check") setUpd(await api.updateCheck());
      if (what === "apply") {
        const major = upd?.major ?? false;
        if (major && !window.confirm(`${upd?.latest} is a new major version; file formats may change. Install it?`)) return;
        setUpd(await api.updateApply(major));
        setUpdMsg("installed; restart to use it");
      }
      if (what === "restart") {
        const want = upd?.restart;
        await api.restart();
        setUpdMsg("restarting…");
        // The same address and token come back; wait for the new version.
        for (let i = 0; i < 40; i++) {
          await new Promise((r) => setTimeout(r, 500));
          try {
            const u = await api.update();
            if (!want || u.current === want) { setUpd(u); setUpdMsg(`now running ${u.current}`); void loadState(); return; }
          } catch { /* still restarting */ }
        }
        setUpdMsg("the daemon did not come back; start it again: aoc daemon start");
      }
    } catch (e) {
      setUpdMsg(String(e instanceof Error ? e.message : e));
    } finally {
      setUpdBusy(false);
    }
  }, [api, loadState, upd]);

  const loadTeam = useCallback(async (sync?: boolean) => {
    try {
      setTeam(sync ? await api.teamSync() : await api.team());
      setTeamErr(null);
    } catch (e) {
      setTeamErr(String(e instanceof Error ? e.message : e));
    }
  }, [api]);

  const loadBench = useCallback(async () => {
    try { setBenchView(await api.bench()); } catch { /* not essential */ }
  }, [api]);

  // Events, toggles and timers all reload the day, often a few at once; the
  // answers can arrive out of order, so only the newest request may set the
  // view (else a reload from mid-run can land last and freeze "running").
  const daySeq = useRef(0);
  const loadDay = useCallback(async (d: number) => {
    const seq = ++daySeq.current;
    try {
      const v = await api.day(d);
      if (seq === daySeq.current) setView(v);
    } catch (e) {
      if (seq === daySeq.current) setError(String(e instanceof Error ? e.message : e));
    }
  }, [api]);

  useEffect(() => {
    void loadState().then((st) => { if (st && day === null) { setPicked(false); setDay(defaultDay(st)); } });
    void loadUpdate();
  }, [loadState]);

  // Another year: its own days (the newest solved-or-unlocked one first).
  const pickYear = useCallback((y: number) => {
    if (y === (year ?? state?.default_year)) return;
    setYear(y === state?.default_year ? null : y);
    setDay(null);
    setView(null);
    setTeam(null);
    setLast(null);
    seenStory.current = new Map();
  }, [state?.default_year, year]);

  // A puzzle link in a story: that year and day, as if picked.
  const goTo = useCallback((y: number, d: number) => {
    if (y !== (year ?? state?.default_year)) {
      setYear(y === state?.default_year ? null : y);
      setView(null);
      setTeam(null);
      setLast(null);
      seenStory.current = new Map();
    }
    setTab("mine");
    pickDay(d);
    window.scrollTo(0, 0);
  }, [pickDay, state?.default_year, year]);

  useEffect(() => {
    if (day === null) return;
    void loadDay(day);
    setSel(TOP);
    setRunLimit(RUNS_PAGE);
    setDetails(false);
    setDrawer(null);
    setPart(null);
    setCommitting(false);
    setSubmitOpen(false);
    setP2Pending(false);
  }, [day, loadDay]);

  useEffect(() => {
    const rest = tab === "team" ? "/team" : tab === "settings" ? "/settings" : day !== null ? `/day/${day}` : "/";
    const want = year !== null ? `/${year}${rest === "/" ? "" : rest}` : rest;
    if (location.pathname !== want) history.replaceState(null, "", want);
    if (tab === "team") { void loadTeam(); void loadBench(); }
  }, [tab, day, year, loadTeam, loadBench]);

  // Around an unlock, follow auto-fetch closely: the day is reloaded every
  // second from just before unlock until its story and input are in.
  const followUnlock = !!view && !!view.auto_fetch && Date.parse(view.unlock) - now < 3000;
  useEffect(() => {
    if (!followUnlock || view === null) return;
    const t = setInterval(() => { void loadDay(view.day); }, 1000);
    return () => clearInterval(t);
  }, [followUnlock, loadDay, view?.day]); // eslint-disable-line react-hooks/exhaustive-deps

  const inWindow = !!state?.upcoming;
  // Live updates from the server, plus a slow safety refresh.
  useEffect(() => {
    const close = api.events((d, kind) => {
      if (kind === "team") { if (tab === "team") void loadTeam(); return; }
      if (kind === "watch") { // the day's watcher: its runs and status; around an unlock, the strip's watch line
        if (day !== null && d === day) void loadDay(day);
        if (inWindow) void loadState();
        return;
      }
      if (kind === "bench") {
        if (tab === "team") { void loadBench(); void loadTeam(); }
        if (tab === "mine" && day !== null) void loadDay(day);
        return;
      }
      void loadState();
      if (d === 0) void loadUpdate();
      if (day !== null && (d === 0 || d === day)) void loadDay(day);
    });
    const t = setInterval(() => { void loadState(); void loadUpdate(); }, 60_000);
    return () => { close(); clearInterval(t); };
  }, [api, day, inWindow, loadBench, loadDay, loadState, loadTeam, loadUpdate, tab]);
  // Around an unlock, the check changes with the time too (the VM is due
  // warm, the window closes): reload the state every 10 s meanwhile.
  useEffect(() => {
    if (!inWindow) return;
    const t = setInterval(() => { void loadState(); }, 10_000);
    return () => clearInterval(t);
  }, [inWindow, loadState]);

  // Countdown ticks; reload when the shown day or the next one unlocks.
  useEffect(() => {
    const t = setInterval(() => setTick(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const nextUnlockAt = state?.next_unlock ? Date.parse(state.next_unlock.at) : null;
  const unlockedNow = nextUnlockAt !== null && now >= nextUnlockAt;
  useEffect(() => {
    if (unlockedNow) {
      void loadState();
      if (day !== null) void loadDay(day);
    }
  }, [unlockedNow, day, loadDay, loadState]);

  // Successes fade after a few seconds; errors stay until esc or the next action.
  useEffect(() => {
    if (!toast?.ok) return;
    const t = setTimeout(() => setToast((cur) => (cur === toast ? null : cur)), 5000);
    return () => clearTimeout(t);
  }, [toast]);

  // Default part: the first unsolved one.
  const curPart = part ?? (view?.parts[0]?.accepted ? 2 : 1);
  // The selected solution, if the day still has it (days differ).
  const curSol = view?.solutions?.includes(solution) ? solution : "main";
  const solFlag = (curSol === "main" ? "" : ` -s ${curSol}`) + modeFlag(runMode);
  const partView = view?.parts.find((p) => p.part === curPart);

  // On demand: a day that is open for a moment, unlocked and not stored is
  // fetched (once; a failed fetch waits for [retry]). Paging through days
  // with h/l sends nothing.
  const fetchDay = useCallback(async (d: number) => {
    try { await api.fetchDay(d); } catch (e) { setError(String(e instanceof Error ? e.message : e)); }
    await loadDay(d);
    void loadState();
  }, [api, loadDay, loadState]);
  // Code before unlock: skip the day's creation (that day only; n still works).
  const skipCode = useCallback(async (d: number, y?: number) => {
    const target = y !== undefined && y !== state?.year ? new Api(props.token, y) : api;
    try {
      await target.skipCode(d);
      setToast({ ok: true, more: false, text: `day ${d}: its code will not be created by itself; n starts it` });
    } catch (e) { setToast({ ok: false, more: false, text: String(e instanceof Error ? e.message : e) }); }
    void loadState();
    if (day !== null) void loadDay(day);
  }, [api, day, loadDay, loadState, props.token, state?.year]);
  const cookieOK = state?.ready.cookie === "stored" || state?.ready.cookie === "test";
  useEffect(() => {
    if (!view || view.locked || view.fetch || view.auto_fetch || !cookieOK || tab !== "mine" || !picked) return; // auto-fetch has it
    if (view.articles.length > 0 && view.input) return;
    const t = setTimeout(() => { void fetchDay(view.day); }, 700);
    return () => clearTimeout(t);
  }, [cookieOK, fetchDay, picked, tab, view]);
  // Solve times: a key press, click or scroll while an unlocked day is on
  // screen starts it, once per page load; looking does not. The decision
  // waits a moment, so a key or click that left the day (h/l, the
  // calendar) is seen as leaving. The server keeps the first start of all
  // (a run, a command or an edit may have been first).
  const startSent = useRef(new Set<string>());
  const startKey = useRef<string | null>(null);
  startKey.current = wantsStart(view, { shown: tab === "mine" && view?.day === day, sent: startSent.current });
  useEffect(() => {
    const on = (e: Event) => {
      const before = startKey.current;
      if (!before) return;
      const ua = (navigator as Navigator & { userActivation?: { isActive: boolean } }).userActivation;
      const ev = { type: e.type, key: (e as KeyboardEvent).key, userActive: ua ? ua.isActive : undefined };
      setTimeout(() => {
        const key = startOnInteraction(ev, before, startKey.current, startSent.current);
        if (!key) return;
        startSent.current.add(key);
        void api.start(Number(key.split("/")[1])).catch(() => undefined);
      }, 150);
    };
    const opts = { capture: true, passive: true };
    for (const t of START_EVENTS) document.addEventListener(t, on, opts);
    return () => { for (const t of START_EVENTS) document.removeEventListener(t, on, opts); };
  }, [api]);

  // The answer box follows the default answer (the latest from the current
  // code) but never replaces what the person typed.
  const lastDefault = useRef("");
  useEffect(() => {
    const def = partView?.default_answer ?? "";
    // The previous default is read now: the updater may run later, after
    // the ref already holds the new one, and would then keep the old answer.
    const prev = lastDefault.current;
    setAnswer((cur) => nextAnswer(cur, prev, def));
    lastDefault.current = def;
  }, [partView?.default_answer]);
  useEffect(() => { const def = partView?.default_answer ?? ""; setAnswer(def); lastDefault.current = def; }, [day, curPart]); // eslint-disable-line react-hooks/exhaustive-deps

  // A toast when the benchmark b queued measured nothing: this code was
  // measured already (the Benchmarks line says so too).
  const benchQueued = useRef<string | null>(null); // the job b queued
  useEffect(() => {
    const st = view?.bench_status;
    if (!st || st.job !== benchQueued.current || st.state !== "cached") return;
    benchQueued.current = null;
    setToast({ ok: true, text: `${cachedText(st, Date.now())} · B measures again`, more: false });
  }, [view?.bench_status]);

  // The day you are on unlocks: its countdown's tab becomes the story (the
  // one time a tab changes without a key; daytabs.ts afterUnlock).
  const lastLock = useRef<{ day: number; locked: boolean } | null>(null);
  useEffect(() => {
    if (!view) return;
    const cur = { day: view.day, locked: view.locked };
    if (afterUnlock(dayTab, lastLock.current, cur) !== dayTab) setDayTab("story");
    lastLock.current = cur;
  }, [view?.day, view?.locked]); // eslint-disable-line react-hooks/exhaustive-deps

  // Part 2's story arrives (part 1 accepted): on the story tab, not
  // scrolled since the submit, it scrolls into view; otherwise nothing
  // moves and the strip offers "part 2 story ↓".
  const lastParts = useRef<{ day: number; n: number } | null>(null);
  useEffect(() => {
    if (!view) return;
    const prev = lastParts.current, n = view.articles.length;
    if (prev && prev.day === view.day && prev.n === 1 && n >= 2) {
      if (tab === "mine" && dayTab === "story" && !scrolledSinceSubmit.current) {
        requestAnimationFrame(() => document.getElementById("part-2")?.scrollIntoView({ behavior: "smooth", block: "start" }));
      } else setP2Pending(true);
    }
    lastParts.current = { day: view.day, n };
  }, [view?.day, view?.articles.length]); // eslint-disable-line react-hooks/exhaustive-deps
  // Once part 2's heading is on screen in the story tab, the link has done its work.
  useEffect(() => {
    if (!p2Pending || dayTab !== "story" || tab !== "mine") return;
    const el = document.getElementById("part-2");
    if (!el) return;
    const io = new IntersectionObserver((es) => { if (es.some((e) => e.isIntersecting)) setP2Pending(false); });
    io.observe(el);
    return () => io.disconnect();
  }, [p2Pending, dayTab, tab]);

  // A toast when a watch run's result changes (fail→pass, another answer).
  const lastWatch = useRef<{ day: number; last?: NonNullable<DayView["watch"]>["last"] } | null>(null);
  useEffect(() => {
    if (!view) return;
    const last = view.watch?.last;
    const prev = lastWatch.current;
    if (prev && prev.day === view.day && last) {
      const t = watchToast(prev.last, last);
      if (t) setToast({ ok: t.ok, text: t.text, more: false });
    }
    lastWatch.current = { day: view.day, last };
  }, [view]);
  // The selection and open details in the current run list, by run id: runs
  // arriving above move neither. State follows what this resolves to (the
  // run id once picked or opened, a closed run that is gone, a grown page).
  const runSel = resolveSel(view?.runs ?? [], sel, details, runLimit);
  const detailsOpen = useRef(false);
  detailsOpen.current = runSel.open;
  useEffect(() => {
    if (!view) return;
    if (runSel.id !== sel.id || runSel.index !== sel.index) setSel({ id: runSel.id, index: runSel.index });
    if (runSel.open !== details) setDetails(runSel.open);
    if (runSel.limit !== runLimit) setRunLimit(runSel.limit);
  }, [view, sel, details, runLimit, runSel.id, runSel.index, runSel.open, runSel.limit]);

  const running = state?.running ?? null;
  const cancel = useCallback(async () => {
    try {
      await api.cancel();
    } catch (e) {
      setError(String(e instanceof Error ? e.message : e));
    }
    void loadState();
  }, [api, loadState]);

  // Dashboard-only commands (goto, view, ...): handled here, never sent.
  // day: the day view's, for its own commands (profile [part]).
  const dashDay = tab === "mine" && view ? view.day : undefined;
  // The CLI's command names, for the bar's prefixes over both kinds (dashcmd.ts expandPrefix).
  const [cliNames, setCliNames] = useState<string[] | undefined>(undefined);
  useEffect(() => {
    let live = true;
    api.complete("").then((c) => { if (live) setCliNames(c.map((x) => x.text.trim())); }, () => undefined);
    return () => { live = false; };
  }, [api]);
  const dashCtx = useMemo<DashCtx | undefined>(() => state ? { years: state.years, year: state.year, solutions: view?.solutions ?? ["main"], day: dashDay, cli: cliNames } : undefined, [state, view?.solutions, dashDay, cliNames]);
  const runDash = useCallback((input: string): CommandResult | null => {
    if (!dashCtx) return null;
    const a = parseDash(input, dashCtx);
    if (!a) return null;
    const res = (ok: boolean, text: string): CommandResult =>
      ({ code: ok ? 0 : 1, stdout: ok ? text + "\n" : "", stderr: ok ? "" : text + "\n", args: [input], took_ns: 0, changed: false });
    if ("error" in a) return res(false, a.error);
    switch (a.kind) {
      case "goto": {
        const y = a.year ?? dashCtx.year;
        if (y !== dashCtx.year) {
          if (a.day) goTo(y, a.day); else pickYear(y);
        } else if (a.day) {
          setTab("mine");
          pickDay(a.day);
        }
        if (a.part) setPart(a.part);
        setCmd(null);
        return res(true, `${y}${a.day ? ` day ${a.day}` : ""}${a.part ? ` part ${a.part}` : ""}`);
      }
      case "view": setTab(a.tab); setCmd(null); return res(true, `view ${a.tab}`);
      case "solution": setSolution(a.name); return res(true, `solution ${a.name}`);
      case "overview": toggleOverview(); setCmd(null); return res(true, "overview");
      case "stale": setStaleOpen({ older: a.older, all: a.all }); setCmd(null); return res(true, a.all ? "bench not current: confirm or cancel" : "stale re-bench: confirm or cancel");
      case "keys": setHelp(true); setCmd(null); return res(true, "keys");
      case "unlock": void api.daemonUnlock().then(loadState, loadState); return res(true, "unlocking: approve the request in your SSH agent");
      case "public": {
        const on = a.on ?? !pub;
        setPub(on);
        setCmd(null);
        return res(true, on ? "public mode on: private data shows as fakes" : "public mode off");
      }
    }
  }, [api, dashCtx, goTo, loadState, pickDay, pickYear, pub, setPub, toggleOverview]);

  // The confirm dialog: for a running command's question, and for the
  // dashboard's own destructive buttons ([drop]).
  const ask = useCallback((prompt: string) => new Promise<boolean>((resolve) => {
    setConfirm({ prompt, answer: (yes) => { setConfirm(null); resolve(yes); } });
  }), []);

  const runCommand = useCallback(async (raw: string): Promise<CommandResult | null> => {
    // "aoc …" runs only as a CLI command, "dashboard …" only as a dashboard one.
    const sc = scope(raw);
    // A unique prefix of a dashboard command is that command (the CLI resolves its own).
    const ex = dashCtx ? expandPrefix(sc.rest, dashCtx, sc.only) : sc.rest;
    if (typeof ex !== "string") {
      const r: CommandResult = { code: 2, stdout: "", stderr: ex.error + "\n", args: [raw], took_ns: 0, changed: false };
      setLast(resultOut(r, outputKinds));
      return r;
    }
    const input = ex;
    // profile [part] in the day view: the CLI's profile for the day, part and solution shown (dashcmd.ts).
    const prof = sc.only === "aoc" || !dashCtx ? null : profileLine(input, dashCtx, curPart, curSol);
    const dash = sc.only === "aoc" || prof ? null : runDash(input);
    if (sc.only === "dashboard" && !dash && !prof) {
      const r: CommandResult = { code: 1, stdout: "", stderr: `not a dashboard command: ${input.trim().split(/\s+/)[0] || "(none)"} (see ?)\n`, args: [raw], took_ns: 0, changed: false };
      setLast(resultOut(r, outputKinds));
      return r;
    }
    if (dash) {
      setLast(resultOut(dash, outputKinds));
      if (!cmdOpen.current || dash.code !== 0) setToast(toastFor(dash));
      return dash;
    }
    setBusy(true);
    const line = withYear(prof ?? input, year, state?.default_year);
    // The output goes into a log as it arrives (the bar draws it a frame at
    // a time); the result keeps only the end of each stream, for the toast.
    const log = new LiveLog(cmdOutMax, { classify: outputKinds });
    setLast({ args: [line], log });
    try {
      const done = await api.command(line, { onChunk: (o, e) => log.append(o, e), onConfirm: ask });
      log.append(done.stdout, done.stderr);
      const res: CommandResult = { ...done, stdout: log.tail(false), stderr: log.tail(true) };
      // Keys and buttons never open the command panel (it takes the focus,
      // so the next hotkeys would be typed into it): a toast says how it
      // went, and : shows the full output.
      if (!cmdOpen.current) setToast(toastFor(res));
      await loadState();
      if (day !== null) await loadDay(day);
      // Back to the newest run, unless a run is open: new runs never move
      // what you are looking at.
      if (!detailsOpen.current) setSel(TOP);
      return res;
    } catch (e) {
      log.append("", (log.count > 0 ? "\n" : "") + String(e instanceof Error ? e.message : e));
      if (!cmdOpen.current) setCmd("");
      return null;
    } finally {
      setBusy(false);
    }
  }, [api, ask, curPart, curSol, dashCtx, day, loadDay, loadState, runDash, state?.default_year, year]);

  const loadOutput = useCallback((id: string) => api.runOutput(view?.day ?? day ?? 1, id), [api, view?.day, day]);
  // The run details read recordings in pages (output.tsx).
  const outPages = useMemo((): OutputPages => {
    const d = view?.day ?? day ?? 1;
    return {
      index: (id, v) => api.runOutputIndex(d, id, v),
      page: (id, v, k, ver) => api.runOutputPage(d, id, v, k, ver).then((p) => p.text),
      search: (id, v, q, from, prev, ver) => api.runOutputSearch(d, id, v, q, from, prev, ver),
    };
  }, [api, view?.day, day]);

  // b: benchmark your own code for this day and part (0: both, the commit
  // dialog's b when neither part has a benchmark; the benchmark worker
  // runs it; the day view follows it through bench events). B (force)
  // measures it even if this exact code was measured already.
  const benchMine = useCallback(async (d: number, p: number, force = false) => {
    try {
      const j = await api.benchMine(d, p, curSol, force);
      benchQueued.current = j.id;
      setToast({ ok: true, text: requestText(j, `day ${d} ${benchPartsName(p)}${curSol !== "main" ? ` (${curSol})` : ""}${force ? " (measured again)" : ""}`), more: false });
      await loadDay(d);
    } catch (e) {
      setToast({ ok: false, text: String(e instanceof Error ? e.message : e), more: false });
    }
  }, [api, curSol, loadDay]);

  // The commit dialog's [re-bench N stale parts first]: the stale re-bench
  // straight away (its offer was the question), days with uncommitted own
  // code left out (commit: true).
  const benchStale = useCallback(async (commitTime: boolean) => {
    try {
      const j = await api.benchStale(false, commitTime);
      setToast({ ok: true, text: requestText(j, "stale re-bench"), more: false });
      return j;
    } catch (e) {
      setToast({ ok: false, text: String(e instanceof Error ? e.message : e), more: false });
      return null;
    }
  }, [api]);

  // The preview of the answer in the submit box, for its warnings: the day
  // view has the default answer's; any other (typed) is asked for shortly
  // after the typing stops. An acknowledgement covers one answer and its
  // warnings, and is dropped as soon as the answer changes.
  const answerFrom = answerRun(partView, answer);
  // [run again]: the answer's code once more, only when the person asks.
  const runAgain = view && !view.locked ? runAgainLine(view.day, partView, answer, view.runs) : null;
  const pvKey = previewKey(curPart, answer, answerFrom);
  const [typedPreview, setTypedPreview] = useState<{ key: string; pv: Preview } | null>(null);
  const [acked, setAcked] = useState<string | null>(null);
  const answerPreview: Preview | null = partView?.preview && answer === partView.default_answer
    ? partView.preview
    : typedPreview?.key === pvKey ? typedPreview.pv : null;
  useEffect(() => { setAcked(null); }, [pvKey]);
  useEffect(() => {
    if (!view || view.locked || answerPreview || !answer.trim() || partView?.accepted) return;
    const d = view.day;
    const t = setTimeout(() => {
      api.preview(d, curPart, answer.trim(), answerFrom).then((pv) => setTypedPreview({ key: pvKey, pv }), () => { /* the command still checks */ });
    }, 150);
    return () => clearTimeout(t);
  }, [answer, answerFrom, answerPreview, api, curPart, partView?.accepted, pvKey, view]);

  // Whether the answer being submitted comes from code that changed since
  // (the confirmation says so).
  const staleSubmit = useRef(false);
  // s, enter and the button: with warnings, the first press acknowledges
  // them ("⚠ submit anyway"); after that, and without warnings, it is
  // today's submit with its confirmation.
  const submit = useCallback(async () => {
    if (!view || !answer.trim()) return;
    if (pub) { setToast({ ok: false, more: false, text: `${OFF_TO("submit")}: the answer shown is a fake` }); return; }
    let pv = answerPreview;
    if (!pv) {
      try {
        pv = await api.preview(view.day, curPart, answer.trim(), answerFrom);
        setTypedPreview({ key: pvKey, pv });
      } catch { /* no preview: the command asks about any warning itself */ }
    }
    if (pv && submitStep(pvKey, pv, acked) === "ack") {
      // Shown just now (wait) or acknowledged by this press.
      if (answerPreview) setAcked(ackKey(pvKey, pv));
      return;
    }
    staleSubmit.current = !!partView?.stale && answer === partView.default_answer;
    setSubmitOpen(false);
    scrolledSinceSubmit.current = false;
    void runCommand(submitLine(view.day, curPart, answer, answerFrom, pv));
  }, [acked, answer, answerFrom, answerPreview, api, curPart, partView, pub, pvKey, runCommand, view]);

  // w: the day's watcher on (this part and solution) or off.
  const toggleWatch = useCallback(async (samplesOnly?: boolean) => {
    if (!view) return;
    const w = view.watch;
    const on = samplesOnly !== undefined || !w;
    try {
      await api.watch(view.day, on, on && samplesOnly !== undefined && w ? w.part : curPart, on && samplesOnly !== undefined && w ? (w.solution || "main") : curSol, samplesOnly ?? false, runMode);
      setToast({ ok: true, text: !on ? `watch off: day ${view.day}` : samplesOnly !== undefined ? `watch: samples only ${samplesOnly ? "on" : "off"}` : `watching day ${view.day} part ${curPart}${curSol !== "main" ? ` (${curSol})` : ""}: every save runs the samples, then your input`, more: false });
    } catch (e) {
      setToast({ ok: false, text: String(e instanceof Error ? e.message : e), more: false });
    }
    await loadDay(view.day);
  }, [api, curPart, curSol, loadDay, runMode, view]);

  // The mode switch: the next mode for r, t and, when it runs, the watcher
  // (which then checks the code again in the new mode).
  const cycleMode = useCallback(async () => {
    const m = nextMode(runMode);
    setRunMode(m);
    try { saveMode(localStorage, m); } catch { /* this tab remembers */ }
    const w = view?.watch;
    if (!view || !w) return;
    try {
      await api.watch(view.day, true, w.part, w.solution || "main", !!w.samples_only, m);
    } catch (e) {
      setToast({ ok: false, text: String(e instanceof Error ? e.message : e), more: false });
    }
    await loadDay(view.day);
  }, [api, loadDay, runMode, view]);

  // The strip around an unlock (readystrip.ts). Going to the day after its
  // unlock is the visit it waits for; the notification before it is sent
  // once per day, whatever the number of tabs.
  const up = state?.upcoming;
  const shownYear = state?.year ?? 0;
  const visitedNow = visits(up, now, tab, shownYear, day);
  useEffect(() => { if (visitedNow && up) mark(visitedKey(up.year, up.day)); }, [visitedNow, up?.year, up?.day]); // eslint-disable-line react-hooks/exhaustive-deps
  const notice = unlockNotice(up, now, notify, !!up && marked(noticeKey(up.year, up.day)));
  useEffect(() => {
    if (!notice || !up || marked(noticeKey(up.year, up.day))) return;
    mark(noticeKey(up.year, up.day));
    try { new Notification(notice.title, { body: notice.body, tag: noticeKey(up.year, up.day) }); } catch { /* permission withdrawn meanwhile */ }
  }, [notice?.title, up?.year, up?.day]); // eslint-disable-line react-hooks/exhaustive-deps
  const onUpDay = !!up && onTheDay(up, tab, shownYear, day);
  const strip = readyStrip({
    up, now, tab, year: shownYear, day,
    panel: onUpDay && !!view && view.day === day && showChecklist(view, now),
    visited: visitedNow || (!!up && marked(visitedKey(up.year, up.day))),
    permission: notify,
    daemonGone: stateOK.failed || tick - stateOK.at > STALE_MS,
  });
  const goUpcoming = useCallback(() => { if (up) goTo(up.year, up.day); }, [goTo, up]);
  // g n: the day with a part open (the newest, else the first); on another
  // year, that year's (solvestrip.ts nextOpenDay).
  const nextDay = state ? nextOpenDay(state.days) : null;
  const goNext = useCallback(() => {
    if (nextDay === null) { setToast({ ok: true, more: false, text: "every unlocked day is solved" }); return; }
    setTab("mine");
    pickDay(nextDay);
  }, [nextDay, pickDay]);
  // A problem's fix: the same actions as elsewhere (unlock, n, the watch API).
  const fixProblem = useCallback(async (p: Problem) => {
    if (!up) return;
    switch (p.action) {
      case "unlock": void api.daemonUnlock().then(loadState, loadState); setToast({ ok: true, more: false, text: "unlocking: approve the request in your SSH agent" }); return;
      case "warm": void runCommand(`vm warm -year ${up.year} ${up.day}`); return;
      case "new": void runCommand(`new -year ${up.year} ${up.day}`); return;
      case "ask": void Notification.requestPermission().then(() => setNotify(notifyPermission())); return;
      case "watch": {
        const mv = watchMove(p, up);
        if (!mv) return;
        try {
          await new Api(props.token, mv.off.year).watch(mv.off.day, false, 1, "main", false);
          const there = new Api(props.token, mv.on.year);
          let sol = mv.on.solution;
          try { await there.watch(mv.on.day, true, mv.on.part, sol, false, runMode); }
          catch (e) { if (sol === "main") throw e; sol = "main"; await there.watch(mv.on.day, true, mv.on.part, sol, false, runMode); }
          setToast({ ok: true, more: false, text: `watching day ${mv.on.day} part 1${sol !== "main" ? ` (${sol})` : ""} instead of day ${mv.off.day}` });
        } catch (e) {
          setToast({ ok: false, more: false, text: String(e instanceof Error ? e.message : e) });
        }
        void loadState();
        if (day !== null) void loadDay(day);
        return;
      }
    }
  }, [api, day, loadDay, loadState, props.token, runCommand, runMode, up]);

  const days = state?.days.length ?? 0;
  const locked = view?.locked ?? true;

  // Normal-mode keys.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const target = e.target as HTMLElement;
      const typing = target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.tagName === "SELECT";
      // Cancel the running command: ctrl-c (unless copying a selection) or x.
      if ((busy || running) && !confirm) {
        const copying = (window.getSelection()?.toString() ?? "") !== "" || (typing && (target as HTMLInputElement).selectionStart !== (target as HTMLInputElement).selectionEnd);
        if ((e.ctrlKey && e.key === "c" && !copying) || (!typing && !e.ctrlKey && !e.metaKey && !e.altKey && e.key === "x")) {
          e.preventDefault();
          void cancel();
          return;
        }
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (confirm) {
        const o = confirmOpened.current;
        const r = confirmKey(e.key, { typing, sinceOpen: o?.for === confirm ? performance.now() - o.at : 0 });
        if (r) e.preventDefault();
        if (r === "yes") confirm.answer(true);
        if (r === "no") confirm.answer(false);
        return;
      }
      if (committing || catchingUp || staleOpen) return; // the dialog has its own keys
      if (typing) {
        if (e.key === "Escape") (target as HTMLInputElement).blur();
        return;
      }
      if (help && e.key !== "?") { if (e.key === "Escape") setHelp(false); return; }
      // The command bar's input handles its own keys; these are for when it
      // lost focus (alt-tab back, a click on the page): esc closes it, : goes back to it.
      if (cmd !== null) {
        if (e.key === "Escape") { e.preventDefault(); setCmd(null); }
        if (e.key === ":") { e.preventDefault(); document.getElementById("cmd")?.focus({ preventScroll: true }); }
        return;
      }
      const { st, action, wait } = handleKey(keyState.current, e.key, days);
      keyState.current = st;
      setJump(st.pending);
      clearTimeout(keyTimer.current);
      if (wait) {
        e.preventDefault();
        keyTimer.current = window.setTimeout(() => {
          const a = flushPending(keyState.current, days);
          keyState.current = { pending: null };
          setJump(null);
          if (a?.kind === "goto") pickDay(a.day);
        }, 1500);
        return;
      }
      if (!action) return;
      if (action.kind === "gonext") { e.preventDefault(); goNext(); return; }
      if (action.kind === "tab") { if (tab === "mine" && !ovOpen) { e.preventDefault(); setDayTab(stepTab(dayTab, action.delta)); } return; }
      if (action.kind === "skipcode") {
        const t = skipTarget(state?.early_code, tab);
        if (t) { e.preventDefault(); void skipCode(t.day, t.year); }
        return;
      }
      if (tab === "team" && !["view", "run", "help", "command", "escape", "year", "upcoming"].includes(action.kind)) return;
      if (tab === "settings" && !["view", "help", "command", "upcoming"].includes(action.kind)) return;
      if (tab === "team" && action.kind === "year") { /* allowed: the team view is per year */ } // the view has its own keys
      e.preventDefault();
      if (tab === "team" && action.kind === "run") { void loadTeam(true); return; }
      const d = day ?? 1;
      // 36: in the year overview j / k move the highlight (blocks and rows), enter opens the day, esc goes back.
      if (tab === "mine" && ovOpen) {
        if (action.kind === "select") { pickDay(stepDay(d, action.delta, days)); return; }
        if (action.kind === "details" || action.kind === "escape") { closeOverview(); return; }
      }
      switch (action.kind) {
        case "day": pickDay(Math.min(days, Math.max(1, d + action.delta))); break;
        case "goto": pickDay(action.day); break;
        case "part": setPart(curPart === 1 ? 2 : 1); break;
        case "run": if (!locked) void runCommand(`run ${d} -p ${curPart}${solFlag}`); break;
        case "samples": if (!locked) void runCommand(`run ${d} -p ${curPart} -samples${solFlag}`); break;
        case "bench": if (!locked) void benchMine(d, curPart, action.force); break;
        case "watch": if (!locked && view?.code) void toggleWatch(); break;
        // n on a locked day: only the one that unlocks next, while the strip says it has no code.
        case "new": if (view && !view.code && (!locked || (onUpDay && up?.problems.some((p) => p.code === "code")))) void runCommand(`new ${d}`); break;
        case "upcoming": if (strip?.line) goUpcoming(); break;
        case "overview": toggleOverview(); break;
        case "year": {
          // [ older, ] newer; the list is oldest first, as on screen.
          const ys = state?.years.map((y) => y.year) ?? [];
          const i = ys.indexOf(state?.year ?? 0) + action.delta;
          if (i >= 0 && i < ys.length) pickYear(ys[i]);
          break;
        }
        case "solution": {
          const all = view?.solutions ?? ["main"];
          setSolution(all[(all.indexOf(curSol) + 1) % all.length]);
          break;
        }
        case "submit": if (!locked) void submit(); break;
        case "commit": if (canCommit(view)) setCommitting(true); break;
        case "confirm": {
          if (!confirmVisible(dayTab)) break; // only where the samples are in sight
          if (pub) { setToast({ ok: false, more: false, text: `${OFF_TO("confirm a sample")}: the samples shown are fakes` }); break; }
          const s = confirmTarget(storyOrder, view?.samples ?? []);
          if (s) void runCommand(sampleConfirmLine(d, s));
          else setToast({ ok: false, more: false, text: "no unconfirmed sample left" });
          break;
        }
        case "select": {
          // From another tab: the runs tab first (the keys act there).
          if (dayTab !== "runs") { setDayTab("runs"); break; }
          // j past the last shown run brings in the next page, so the keys never hit a wall.
          // The page limit follows from the new selection (runSel).
          setSel(pick(view?.runs ?? [], runSel.index + action.delta));
          break;
        }
        case "newest": if (ovOpen) break; setDayTab("runs"); setSel(pick(view?.runs ?? [], 0)); break;
        case "details": if (dayTab !== "runs") { setDayTab("runs"); break; } setSel(pick(view?.runs ?? [], runSel.index)); setDetails((x) => !x); break;
        case "help": if (tab === "mine" && !ovOpen) setDayTab(dayTab === "keys" ? keysFrom.current : "keys"); else setHelp((x) => !x); break;
        case "command": setCmd(""); break;
        case "escape":
          if (submitOpen) { setSubmitOpen(false); break; }
          if (drawer !== null && tab === "mine" && dayTab === "inputs") { setDrawer(null); break; }
          if (tab === "mine" && dayTab === "keys") { setDayTab(keysFrom.current); break; }
          setHelp(false); if (dayTab === "runs") setDetails(false); setToast(null); break;
        case "inputs": {
          const t = iTarget(view?.inputs ?? []);
          setDayTab("inputs");
          if (t) setDrawer(t.id);
          else setToast({ ok: false, more: false, text: `no input stored for day ${d} yet` });
          break;
        }
        case "view": setTab((t) => tabs[(tabs.indexOf(t) + 1) % tabs.length]); break;
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [benchMine, closeOverview, ovOpen, toggleOverview, toggleWatch, runSel.index, busy, cancel, cmd, committing, catchingUp, staleOpen, confirm, curPart, curSol, day, days, drawer, dayTab, storyOrder, goNext, goUpcoming, help, loadTeam, locked, onUpDay, pickDay, pickYear, pub, running, runCommand, setDayTab, skipCode, solFlag, state, strip?.line, submit, submitOpen, tab, up, view]);

  if (!props.token) {
    return <div className="wrap"><p className="bad">No session token. Open the dashboard from the link <code>aoc daemon status</code> prints.</p></div>;
  }
  if (!state || day === null) {
    return <div className="wrap"><p className={error ? "bad" : "muted"}>{error ?? "loading…"}</p></div>;
  }

  const next = state.next_unlock;
  const checklistShown = !!view && showChecklist(view, now);
  // The daemon's watcher fetches only the default (current) event.
  const autoHere = state.auto_fetch && state.year === state.default_year;
  const stripRaw = view && view.day === day ? solveStrip({
    view, part: curPart, answer, preview: answerPreview, pvKey, acked, now, busy: busy || !!running, p2Pending,
    fetching: checklistShown && !view.locked ? fetchProgress(view, now) : null,
    nextDay: nextDay === view.day ? null : nextDay,
    upcoming: strip?.line && up && !onUpDay ? { day: up.day, at: Date.parse(up.at) } : null,
    problems: strip && strip.problems.length > 0 ? { count: strip.problems.length, amber: strip.amber } : undefined,
    early: state.early_code ? earlyBanner(state.early_code, state.year, now) : undefined,
  }) : null;
  // Public mode: the strip's answer is a fake, so its submit is off, and says why.
  const stripModel = stripRaw && pub && stripRaw.button.kind === "submit" && !stripRaw.button.disabled
    ? { ...stripRaw, button: { ...stripRaw.button, label: "[Submit]", short: undefined, ack: false, disabled: true, why: `${OFF_TO("submit")}: the answer shown is a fake` } }
    : stripRaw;
  const cSample = view ? confirmTarget(storyOrder, view.samples) : null;
  // [decline] (row, drawer, story badge): not a sample, asked first.
  const declineSample = async (s: Sample) => {
    if (pub || !view) return;
    if (await ask(declinePrompt(s, view.samples))) void runCommand(sampleDeclineLine(view.day, s));
  };
  const stripAction = (a: StripAction) => {
    switch (a) {
      case "edit": setSubmitOpen(true); break;
      case "gonext": goNext(); break;
      case "upcoming": goUpcoming(); break;
      case "skip": if (state.early_code) void skipCode(state.early_code.day, state.early_code.year); break;
      case "p2story":
        setDayTab("story");
        setP2Pending(false);
        setTimeout(() => document.getElementById("part-2")?.scrollIntoView({ behavior: "smooth", block: "start" }), 0);
        break;
    }
  };
  // Public mode: free text from commands and errors scrubbed as shown, so
  // answers learnt since (the reload after a run) are caught too.
  const shownText = (s: string) => (fk ? fk.scrub(s) : s);
  return (
    <PublicCtx.Provider value={fk}><OutputPagesCtx.Provider value={outPages}>
    <div className="app">
      <div className="wrap">
        <Header state={state} tab={tab} onTab={setTab} onCommand={() => setCmd("")} overview={overview} overviewOpen={ovOpen} onOverview={toggleOverview}
          onStale={() => setStaleOpen({})} />
        {strip && tab !== "mine" && <ReadyStrip strip={strip} busy={busy || !!running} onGo={goUpcoming} onFix={(p) => void fixProblem(p)} />}
        {tab !== "settings" && <Years years={state.years} current={state.year} def={state.default_year} onPick={pickYear} />}
        {error && <div className="bad">{shownText(error)}</div>}
        {state.early_code && tab === "team" && (
          <div className="banner warn early-banner" role="status">
            {earlyBanner(state.early_code, state.year, now)} · <button className="link-btn" onClick={() => void skipCode(state.early_code!.day, state.early_code!.year)}>[skip]</button> <kbd>{SKIP_KEY}</kbd>
          </div>
        )}
        {tab === "team" && (
          <ErrorBoundary section="team view" resetKey={`${state.year}`}>
          <Team view={team} now={now} error={teamErr} onSync={() => void loadTeam(true)} bench={benchView}
            onQueue={async (members, days, force) => {
              try {
                const j = await api.benchJob(members, days, force);
                setToast({ ok: true, text: requestText(j, `${days.length ? `days ${days.join(",")}` : "all days"} (team)`), more: false });
                await loadBench();
                return null;
              }
              catch (e) { return String(e instanceof Error ? e.message : e); }
            }}
            onCancel={(id) => { void api.benchCancel(id).then(loadBench, loadBench); }} />
          </ErrorBoundary>
        )}
        {tab === "settings" && <ErrorBoundary section="settings"><Settings api={api} onSaved={() => { void loadState(); }} onPublic={setPub} /></ErrorBoundary>}
        {/* 36: calendar, then the year overview view or the day view */}
        {tab === "mine" && <Calendar days={state.days} current={day} now={now} onPick={(d) => { pickDay(d); closeOverview(); }} />}
        {tab === "mine" && ovOpen && (overview && overview.year === state.year
          ? <ErrorBoundary section="year overview" resetKey={`${state.year}`}><YearView v={overview} days={state.days} currentYear={state.default_year} next={state.next_unlock} now={now} day={day}
              onOpen={(d) => { pickDay(d); closeOverview(); }} onCatchUp={() => setCatchingUp(true)} /></ErrorBoundary>
          : <p className="muted">loading the year overview…</p>)}
        {tab === "mine" && !ovOpen && view && stripModel && (
          <ErrorBoundary section="solve strip" resetKey={`${state.year}/${day}`}>
          <SolveStrip m={stripModel} onPart={(p) => setPart(p)} onAction={stripAction} busy={busy || !!running} ready={strip} onFix={(p) => void fixProblem(p)}
            onButton={() => {
              const k = stripModel.button.kind;
              if (k === "commit") { if (canCommit(view)) setCommitting(true); } else if (k === "next") goNext(); else void submit();
            }} />
          </ErrorBoundary>
        )}
        {tab === "mine" && !ovOpen && view && view.day === day && (
          <ErrorBoundary section="day view" resetKey={`${state.year}/${day}`}>
            <DayTabs tab={dayTab} labels={tabLabels(view, curPart)} onTab={setDayTab} />
            <section className="daytab-body" hidden={dayTab !== "story"} aria-label="story">
              {checklistShown ? (
                <>
                  <Locked view={view} now={now} ready={state.ready} autoFetch={state.auto_fetch} notify={notify} onSkip={() => void skipCode(view.day)} />
                  <ReadyCheck ready={state.ready} autoFetch={state.auto_fetch} notify={notify}
                    problems={onUpDay && up ? [...up.problems, ...[notifyProblem(up, notify)].filter((x) => x !== null)] : undefined} onWarm={() => { if (up) void runCommand(`vm warm -year ${up.year} ${up.day}`); }}
                    onUnlock={() => { void api.daemonUnlock().then(loadState, loadState); }}
                    onNotify={() => { void Notification.requestPermission().then(() => setNotify(notifyPermission())); }} />
                </>
              ) : (
                <>
                  {view.auto_fetch?.state === "input" && view.articles.length > 0 && (
                    <p className="warn" role="status">{fetchProgress(view, now)}</p>
                  )}
                  <Story view={view} auto={autoHere} onFetch={() => void fetchDay(view.day)} onGo={goTo} samples={{
                    samples: view.samples, runs: view.runs, codeHash: view.code_hash,
                    cKey: cSample ? sampleKey(cSample) : null,
                    onConfirm: (s) => { if (!pub) void runCommand(sampleConfirmLine(view.day, s)); },
                    onDecline: (s) => void declineSample(s),
                    onEdit: (s) => { if (!pub) { setDayTab("inputs"); setDrawer(s.id); setEditReq({ id: s.id, part: s.part, n: Date.now() }); } },
                    onUse: (input, answer) => { if (!pub) { setDayTab("inputs"); setPrefill({ input, answer, part: curPart, n: Date.now() }); } },
                    onOrder: setStoryOrder,
                  }} />
                  {!view.code && <StartCode view={view} onStart={() => void runCommand(`new ${view.day}`)} />}
                </>
              )}
            </section>
            <section className="daytab-body inputs-tab" hidden={dayTab !== "inputs"} aria-label="inputs">
              <InputsCard entries={view.inputs} samples={view.samples} part={curPart} open={drawer} onOpen={setDrawer}
                onAdd={async (p, input, answer, params) => {
                  try { await api.addSample(view.day, p, input, answer, params); await loadDay(view.day); return null; }
                  catch (e) { return String(e instanceof Error ? e.message : e); }
                }}
                onConfirm={(s) => { if (!pub) void runCommand(sampleConfirmLine(view.day, s)); }} cTarget={cSample} prefill={prefill}
                onDecline={(s) => void declineSample(s)} declined={view.declined}
                onRestore={(d) => { if (!pub) void runCommand(sampleRestoreLine(view.day, d)); }} />
              {drawer !== null ? (
                <InputDrawer inline edit={editReq && editReq.id === drawer ? editReq : null} api={api} day={view.day} id={drawer} entries={view.inputs} samples={view.samples}
                  onPick={setDrawer} onClose={() => setDrawer(null)} onNamed={() => void loadDay(view.day)}
                  onConfirm={(s) => { if (!pub) void runCommand(sampleConfirmLine(view.day, s)); }}
                  onDecline={(s) => void declineSample(s)}
                  onEditSample={async (id, plan) => {
                    if (pub) return OFF_TO("edit a sample");
                    try {
                      const r = await api.editSample(view.day, id, plan.input, plan.p1, plan.p2, plan.params);
                      await loadDay(view.day);
                      if (r.replaced) setDrawer(r.id); // the new text is the new sample
                      return null;
                    } catch (e) { return String(e instanceof Error ? e.message : e); }
                  }}
                  onDrop={async (s) => { if (!pub && await ask(dropPrompt(s, view.samples))) void runCommand(sampleDeleteLine(view.day, s.short, s.part)); }}
                  onDelete={async (e) => {
                    if (!pub && await ask(deletePrompt(e.index))) { setDrawer(null); void runCommand(sampleDeleteLine(view.day, e.short)); }
                  }} />
              ) : (
                <p className="empty">a row shows its text and facts here; <kbd>i</kbd> opens your input</p>
              )}
            </section>
            <section className="daytab-body" hidden={dayTab !== "runs"} aria-label="runs">
              <Runs runs={view.runs} solutions={view.solutions.length > 1} selected={runSel.row} open={runSel.open}
                onSelect={(id) => { setSel(pick(view.runs, view.runs.findIndex((r) => r.id === id))); setDetails(id === runSel.row ? !runSel.open : true); }}
                limit={runSel.limit} onMore={() => setRunLimit((l) => l + RUNS_PAGE)}
                loadOutput={loadOutput} api={api} day={view.day}
                watch={view.watch} part={curPart} solution={curSol}
                onWatch={view.code ? () => void toggleWatch() : undefined}
                onSamplesOnly={() => void toggleWatch(!view.watch?.samples_only)}
                mode={runMode} onMode={() => void cycleMode()} onClose={() => setDetails(false)} />
            </section>
            <section className="daytab-body stats-tab" hidden={dayTab !== "stats"} aria-label="stats">
              <DaySummary view={view} />
              <Benchmarks view={view} part={curPart} solution={curSol} onBench={(force) => void benchMine(view.day, curPart, force)} />
            </section>
            <section className="daytab-body" hidden={dayTab !== "keys"} aria-label="keys">
              <HelpBody api={api} onPick={(l) => setCmd(l)} info={upd} busy={updBusy} message={updMsg}
                onCheck={() => void updateAction("check")} onUpdate={() => void updateAction("apply")} onRestart={() => void updateAction("restart")} />
            </section>
          </ErrorBoundary>
        )}
        {cmd !== null && (
          <CommandBar api={api} initial={cmd} last={fk && last ? { ...last, args: last.args.map((a) => fk.scrub(a)) } : last} mask={fk ? (l) => (l.kind === undefined ? fk.text(l.text) : fk.outputLine(l.text, l.kind)) : undefined} day={tab === "mine" ? day ?? undefined : undefined} dash={dashCtx} onClose={() => setCmd(null)} onRun={(l) => runCommand(l)} running={busy} confirming={confirm !== null} />
        )}
      </div>
      {toast && (
        <div className={`toast ${toast.ok ? "ok" : "bad"}`} role="status" aria-live="polite">
          <span>{toast.ok ? "✓" : "✗"} {shownText(toast.text)}</span>
          {toast.more && <span className="muted"> · <kbd>:</kbd> full output</span>}
          <button className="link-btn" aria-label="dismiss" onClick={() => setToast(null)}>[x]</button>
        </div>
      )}
      <footer className="status">
        {cmd !== null ? <span className="mode-command">COMMAND</span> : <span className="mode-normal">NORMAL</span>}
        {jump !== null && <span className="warn" role="status">go to day {jump}_ <span className="muted">(enter: go · esc: cancel)</span></span>}
        {state.year !== state.default_year && <span className="warn">{state.year}</span>}
        <span>{tab === "settings" ? "settings" : tab === "team" ? `team · ${team?.name || "stats repo"}` : `day ${pad2(day)} · ${locked ? "locked" : `part ${curPart}`}${curSol !== "main" ? ` · solution ${curSol}` : ""}`}</span>
        <span>{next ? `day ${pad2(next.day)} unlocks ${unlockText(next.at).split(" · ")[2]} · ` : ""}{state.ready.cookie === "rejected"
          ? <span className="bad">auto-fetch paused: cookie rejected · aoc cookie set</span>
          : state.ready.cookie === "locked"
          ? <span className="bad">cookie locked: nothing is fetched · <button className="link-btn" onClick={() => { void api.daemonUnlock().then(loadState, loadState); }}>[unlock]</button></span>
          : next ? `auto-fetch ${state.auto_fetch ? "on" : "off"}` : "every day unlocked"}</span>
        {running ? (
          <span className="warn running" role="status">
            <span>running</span><code title={running.args.join(" ")}>{running.args.join(" ")}</code>
            <span>· {elapsed(tick - Date.parse(running.started))} ·</span>
            <button className="link-btn" onClick={() => void cancel()}>[x] cancel</button>
          </span>
        ) : busy && <span className="warn">working…</span>}
        {upd?.restart ? (
          <span className="warn">aoc {upd.restart} installed · <button className="link-btn" onClick={() => void updateAction("restart")} disabled={updBusy || !upd.can_restart}>[restart]</button></span>
        ) : upd?.available ? (
          <span className="warn" title={upd.waiting ?? ""}>aoc {upd.latest} available · <button className="link-btn" onClick={() => setHelp(true)}>[?] about</button></span>
        ) : null}
        <span className="right">{pub && <><span className="badge-public" role="status" title="public mode: the story, samples, answers, input, timings, names and paths show as fakes (Settings, or public off in the command bar)">public</span> · </>}gateway {state.gateway}{state.mode === "test" ? " · TEST MODE" : ""} · {clock(new Date(now).toISOString())}</span>
      </footer>

      {confirm && (
        <div className="backdrop" role="dialog" aria-modal="true" aria-labelledby="confirm-title">
          <div className="modal" ref={confirmBox} tabIndex={-1} style={{ outline: "none" }}>
            <div id="confirm-title" className="muted">-- confirm --</div>
            <p style={{ color: "var(--bright)" }}>{shownText(confirm.prompt)}</p>
            {staleSubmit.current && <p className="warn" style={{ fontSize: 13 }}>This answer is from run #{partView?.from_run}: the code changed since, and the current code has not produced it.</p>}
            {confirm.prompt.startsWith("Submit") && <p className="muted" style={{ fontSize: 13 }}>This sends the answer to adventofcode.com{state.mode === "test" ? " (fake server in test mode)" : ""}.</p>}
            {/* Dimmed and not clickable until armed, like its keys; the focus stays on the box. */}
            <div className={confirmArmed ? "actions" : "actions arming"}>
              <button className="ghost-btn" disabled={!confirmArmed} onClick={() => confirm.answer(false)}>[n] cancel</button>
              <button className="primary" disabled={!confirmArmed} onClick={() => confirm.answer(true)}>[y] {confirm.prompt.startsWith("Submit") ? "submit" : "yes"}</button>
            </div>
          </div>
        </div>
      )}
      {submitOpen && tab === "mine" && view && view.day === day && partView && !partView.accepted && (
        <SubmitBox part={partView} answer={answer} onAnswer={setAnswer} onSubmit={() => void submit()} onClose={() => setSubmitOpen(false)}
          busy={busy} now={now} preview={answerPreview} pvKey={pvKey} acked={acked}
          onRunAgain={runAgain && !running ? () => void runCommand(runAgain) : undefined} />
      )}
      {committing && tab === "mine" && view && view.day === day && (
        <CommitDialog api={api} view={view} part={curPart} solution={curSol} onClose={() => setCommitting(false)}
          onCommand={runCommand} onBench={(d, p) => void benchMine(d, p)} onStaleBench={() => benchStale(true)} />
      )}
      {staleOpen && (
        <StaleDialog api={api} older={staleOpen.older} all={staleOpen.all} onClose={() => setStaleOpen(null)}
          onQueued={(j, what) => setToast({ ok: true, text: requestText(j, what), more: false })} />
      )}
      {catchingUp && state && (
        <CatchUpDialog api={api} year={state.year} onClose={() => setCatchingUp(false)} onCommand={runCommand} />
      )}
      {help && (
        <div className="backdrop" role="dialog" aria-modal="true" aria-label="Keys" onClick={() => setHelp(false)}>
          <div className="modal">
            <div className="muted" style={{ marginBottom: 12 }}>-- keys --</div>
            <HelpBody api={api} onPick={(l) => { setHelp(false); setCmd(l); }} info={upd} busy={updBusy} message={updMsg}
              onCheck={() => void updateAction("check")} onUpdate={() => void updateAction("apply")} onRestart={() => void updateAction("restart")} />
          </div>
        </div>
      )}
    </div>
    </OutputPagesCtx.Provider></PublicCtx.Provider>
  );
}
