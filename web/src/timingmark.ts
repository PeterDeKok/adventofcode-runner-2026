// How a time was measured, said plainly next to it: the timing harness's
// solve time (⏱), or process timing where the harness was asked for and
// not used (a fallback: ~ with the reason), or a mix of both in a total.
// Debug and draw runs are always process-timed: expected, so their mark
// is quiet. Pure, so the views only place the marks.
import type { BenchVersion, BoxStats, Run } from "./api";
import { duration, runtime, SOLVE_TITLE } from "./format";
import { OLDER_METHOD } from "./oldermethod";

/** A mark after a time: its text, the tooltip, and whether it is quiet (muted) rather than a warning. */
export interface TimingMark { mark: string; title: string; quiet: boolean }

/** The tooltip of a profile run's time. */
export const PROFILED_TITLE = "profiled, not a benchmark: the median solve call of aoc profile's loop, with profiling on; never a runtime or a best";

/**
 * A run's fallback mark: none unless it was timed as a process although
 * the harness was asked for. A profile run has its own quiet mark: its
 * time is the profiled loop's median call.
 */
export function runTimingMark(r: Pick<Run, "timing" | "timing_note" | "variant">): TimingMark | null {
  if (r.variant === "profile") return { mark: "prof", title: PROFILED_TITLE, quiet: true };
  if (r.timing !== "process") return null;
  if (r.variant === "debug" || r.variant === "draw") {
    return { mark: "p", title: `${r.variant} run: timed as a process (the timing harness times speed runs only)`, quiet: true };
  }
  return { mark: "~", title: r.timing_note || "timing harness: not used; timed as a process", quiet: false };
}

/**
 * The time a run list shows for a run: its solve time (⏱) or process
 * time; a profile run's is its loop's median call (its process time is
 * the whole loop).
 */
export function shownTime(r: Pick<Run, "metrics"> & Partial<Pick<Run, "variant" | "profile">>): { ns?: number; solve: boolean } {
  if (r.variant === "profile") return { ns: r.profile?.median_ns, solve: false };
  return runtime(r.metrics);
}

/** The label a run made while benchmark mode was on carries (Go: executor.BenchModeNote). */
export const BENCH_MODE_NOTE = "turbo off (bench mode)";

/** A run made while benchmark mode was on (turbo off): slower than usual, so marked. */
export function benchModeMark(r: Pick<Run, "bench">): TimingMark | null {
  if (!r.bench?.includes(BENCH_MODE_NOTE)) return null;
  return { mark: "t", title: `${BENCH_MODE_NOTE}: benchmark mode was on, so this run is slower than usual`, quiet: false };
}

/** A benchmark's fallback mark (benchmarks are always speed: never quiet). */
export function benchTimingMark(b: Pick<BenchVersion, "timing" | "timing_note">): TimingMark | null {
  if (b.timing !== "process") return null;
  return { mark: "~", title: b.timing_note || "timing harness: not used; timed as a process", quiet: false };
}

/** A total's or median's mark: ⏱ all solve times; ~ solve and process times added together. */
export function boxTimingMark(b: Pick<BoxStats, "timing"> | null | undefined): TimingMark | null {
  if (b?.timing === "harness") return { mark: "⏱", title: "solve times: " + SOLVE_TITLE, quiet: true };
  if (b?.timing === "mixed") {
    return { mark: "~", title: "mixed: some parts have a solve time (aoc's timing harness), others only a process time; they are not one measure", quiet: false };
  }
  return null;
}

/**
 * A best time as the day's part line and solutions line show it: the time,
 * ⏱ for a solve time, "bench" when it is a benchmark median of the code
 * now (≈ when it failed the benchmark gate), "dev" when there is none and
 * it is the code's fastest correct dev run; the tooltip says which and how
 * it was timed.
 */
export function bestText(b: { ns?: number; timing?: string; source?: string; canonical?: boolean; older_method?: boolean }): { text: string; title: string } {
  if (b.ns == null) return { text: duration(undefined), title: "no correct speed run or benchmark of the code now" };
  const solve = b.timing === "harness";
  const bench = b.source === "bench";
  const approx = bench && !b.canonical;
  const from = bench
    ? `benchmark median of the code now${approx ? " (gate failed: not comparable)" : ""}`
    : "no benchmark of the code now: its fastest correct dev run (not a benchmark)";
  const how = solve ? SOLVE_TITLE : "process time, start to exit (no solve time from aoc's timing harness)";
  const older = bench && b.older_method; // ° (oldermethod.ts)
  return { text: `${duration(b.ns)}${solve ? " ⏱" : ""}${bench ? " bench" : " dev"}${approx ? " ≈" : ""}${older ? " °" : ""}`, title: `${from} · ${how}${older ? ` · ${OLDER_METHOD}` : ""}` };
}
