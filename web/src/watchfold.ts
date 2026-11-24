// The run list and the watcher on the day view, kept pure so they can be
// tested: the pinned recent input runs, paging, and the watcher's status and
// toasts in words.
import type { Run, WatchBaseline, WatchResult, WatchStatus } from "./api";
import { duration } from "./format";

/** ✓ for a run that answered (correct or not yet known), ✗ otherwise. */
export function mark(verdict: string): string {
  return verdict === "correct" || verdict === "unverified" ? "✓" : "✗";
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

/**
 * The newest runs on your input (any trigger), pinned above the run list:
 * with watch runs and samples in one paged list, the result that matters
 * would otherwise scroll away.
 */
export function recentInputs(runs: Run[], n = RECENT_INPUTS): Run[] {
  return runs.filter((r) => r.input_kind === "input").slice(0, n);
}

/** How many recent input runs are pinned. */
export const RECENT_INPUTS = 3;

/** Runs per page of the run list. */
export const RUNS_PAGE = 20;

/** The page limit that shows run i (0-based): whole pages, at least one. */
export function limitFor(i: number, limit: number): number {
  return Math.max(limit, Math.ceil((i + 1) / RUNS_PAGE) * RUNS_PAGE);
}
