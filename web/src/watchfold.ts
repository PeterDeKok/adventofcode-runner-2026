// Watch runs on the day view, kept pure so they can be tested: which runs
// show in the main list, how older watch runs fold, and the watcher's status
// and toasts in words.
import type { Run, WatchBaseline, WatchResult, WatchStatus } from "./api";
import { clock, duration } from "./format";

/**
 * Splits the day's runs (newest first) into the main list, which keeps
 * every run someone asked for (r, t, aoc run) and the newest watch check
 * whole, and the older watch runs, which go into the collapsed watch section.
 *
 * A check is what one save ran: its samples, then the input. Showing a fixed
 * number of watch runs split checks (samples 2 and 3 shown, sample 1
 * folded), so the newest check is read back from its runs instead: watch
 * runs of the same code, part and solution, each on an input not yet seen.
 * The first run that breaks that (other code, a repeated input) belongs to
 * an older check.
 */
export function splitRuns(runs: Run[]): { main: Run[]; older: Run[] } {
  const main: Run[] = [], older: Run[] = [];
  let key: string | null = null;
  let open = true;
  const seen = new Set<string>();
  for (const r of runs) {
    if (r.trigger !== "watch") { main.push(r); continue; }
    const k = `${r.code ?? ""}|${r.part}|${r.solution ?? "main"}`;
    if (key === null) key = k;
    if (open && k === key && !seen.has(r.input)) {
      seen.add(r.input);
      main.push(r);
    } else {
      open = false;
      older.push(r);
    }
  }
  return { main, older };
}

/** Consecutive watch runs on one input with the same outcome. */
export interface Fold {
  runs: Run[]; // newest first
  label: string; part: number; solution: string;
  verdict: Run["verdict"]; answer?: string; reason?: string;
  versions: number; // distinct code hashes among them
  minWall?: number; maxWall?: number;
  last: string; // the newest run's time
}

/** Runs fold when the verdict, the answer and a failure's reason match. */
function outcome(r: Run): string {
  const failed = r.verdict === "failed" || r.verdict === "timed_out";
  return `${r.verdict}|${r.answer ?? ""}|${failed ? r.reason ?? "" : ""}`;
}

/**
 * Folds watch runs (newest first): per input, part and solution, a run joins
 * the fold of the next newer run on that input when its outcome is the same,
 * across code versions; a change of verdict, answer or failure starts a new
 * fold. Folds are ordered by their newest run. Display only: every run
 * stays in the log.
 */
export function foldWatch(older: Run[]): Fold[] {
  const out: Fold[] = [];
  const open = new Map<string, Fold>(); // per input: the fold the next older run may join
  for (const r of older) {
    const sol = r.solution ?? "main";
    const where = `${r.input}|${r.part}|${sol}`;
    let f = open.get(where);
    if (!f || outcome(f.runs[0]) !== outcome(r)) {
      f = { runs: [], label: r.label, part: r.part, solution: sol, verdict: r.verdict, answer: r.answer, reason: r.reason, versions: 0, last: r.at };
      open.set(where, f);
      out.push(f);
    }
    f.runs.push(r);
    const w = r.metrics.wall_ns;
    if (w !== undefined) {
      f.minWall = f.minWall === undefined ? w : Math.min(f.minWall, w);
      f.maxWall = f.maxWall === undefined ? w : Math.max(f.maxWall, w);
    }
  }
  for (const f of out) f.versions = new Set(f.runs.map((r) => r.code ?? "")).size;
  return out;
}

/** ✓ for a run that answered (correct or not yet known), ✗ otherwise. */
export function mark(verdict: string): string {
  return verdict === "correct" || verdict === "unverified" ? "✓" : "✗";
}

/** A fold as one line: "✓ 42 ×7 · 3 versions · 1.2–1.5 ms · last 14:02". */
export function foldText(f: Fold): string {
  const what = f.verdict === "failed" || f.verdict === "timed_out"
    ? `✗ ${f.verdict.replace("_", " ")}${f.reason ? `: ${f.reason}` : ""}`
    : `${mark(f.verdict)} ${f.answer ?? "–"}${f.verdict === "wrong" ? " (wrong)" : ""}`;
  const parts = [f.runs.length > 1 ? `${what} ×${f.runs.length}` : what];
  if (f.versions > 1) parts.push(`${f.versions} versions`);
  if (f.minWall !== undefined && f.maxWall !== undefined) {
    parts.push(wallRange(f.minWall, f.maxWall));
  }
  parts.push(`last ${clock(f.last)}`);
  return parts.join(" · ");
}

/** "1.2–1.5 ms" (one unit when both share it), or one time. */
export function wallRange(lo: number, hi: number): string {
  const a = duration(lo), b = duration(hi);
  if (a === b) return b;
  const [na, ua] = a.split(" "), [, ub] = b.split(" ");
  return ua !== undefined && ua === ub ? `${na}–${b}` : `${a}–${b}`;
}

/** The last result in words: "✓ samples · ✓ input 42 (1.3 ms)". */
export function resultText(r: WatchResult): string {
  if (r.error) return `✗ ${r.error}`;
  const parts: string[] = [];
  if (r.samples === 0) parts.push("no samples");
  else if (r.passed === r.samples) parts.push("✓ samples");
  else parts.push(`✗ samples ${r.passed}/${r.samples}${r.sample_note ? ` (${r.sample_note})` : ""}`);
  const i = r.input;
  if (r.blocked) parts.push("input not run");
  else if (i) {
    const time = i.wall_ns !== undefined ? ` (${duration(i.wall_ns)})` : "";
    if (i.verdict === "failed" || i.verdict === "timed_out") parts.push(`✗ input: ${i.reason ?? i.verdict}`);
    else parts.push(`${mark(i.verdict)} input ${i.answer ?? "–"}${i.verdict === "wrong" ? " (wrong)" : ""}${time}`);
  }
  return parts.join(" · ");
}

/**
 * The watcher's status line next to the runs header. Idle because the code
 * is what it was last checked against, it says so, so a watcher that ran
 * nothing does not look broken; that run's result is in the list below.
 */
export function statusText(st: WatchStatus): string {
  switch (st.state) {
    case "queued": return "waiting for the running command…";
    case "samples": return "running samples…";
    case "input": return "running your input…";
  }
  if (st.unchanged) return `watching · ${unchangedText(st.unchanged)}`;
  return st.last ? resultText(st.last) : "watch · waiting for a save";
}

/** Why a check ran nothing: "no change since run #12" or "template unchanged". */
export function unchangedText(b: WatchBaseline): string {
  return b.template ? "template unchanged" : `no change since run #${b.run}`;
}

/** Whether a result is good: samples pass and the input (if it ran) answered. */
function good(r: WatchResult): boolean {
  if (r.error || r.blocked || r.passed < r.samples) return false;
  return !r.input || r.input.verdict === "correct" || r.input.verdict === "unverified";
}

/**
 * The toast for a new result, only when it differs from the one before:
 * fail→pass, pass→fail, or a different answer. null: nothing to say.
 */
export function watchToast(prev: WatchResult | undefined, next: WatchResult): { ok: boolean; text: string } | null {
  if (!prev || prev.at === next.at) return null;
  const was = good(prev), is = good(next);
  const a = prev.input?.answer, b = next.input?.answer;
  if (was === is && (a === b || !is)) return null;
  if (is && !was) return { ok: true, text: `watch: passes now · ${resultText(next)}` };
  if (!is) return { ok: false, text: `watch: fails now · ${resultText(next)}` };
  return { ok: true, text: `watch: new answer ${b ?? "–"} (was ${a ?? "–"})` };
}

/**
 * What the answer box shows when the default answer changes: the new
 * default, unless the person typed something else (then their answer
 * stays, as typed).
 */
export function nextAnswer(current: string, prevDefault: string, newDefault: string): string {
  return current === "" || current === prevDefault ? newDefault : current;
}

/** Runs per page of the run list. */
export const RUNS_PAGE = 20;

/** The page limit that shows run i (0-based): whole pages, at least one. */
export function limitFor(i: number, limit: number): number {
  return Math.max(limit, Math.ceil((i + 1) / RUNS_PAGE) * RUNS_PAGE);
}
