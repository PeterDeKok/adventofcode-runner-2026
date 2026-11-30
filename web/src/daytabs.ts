// The day view's tabs under the solve strip: story · inputs · runs · stats
// · ? keys. Each keeps its state while another is shown, and its label
// carries the state worth a glance (handoff item 11, topics 3-5). Tabs only
// change on a key or a click, except the one decided case: the day you are
// on unlocks (the countdown's tab becomes the story).
import type { DayView } from "./api";
import { sampleRatio } from "./solvestrip";

export type DayTab = "story" | "inputs" | "runs" | "stats" | "keys";
export const DAY_TABS: DayTab[] = ["story", "inputs", "runs", "stats", "keys"];

/** A tab's label: its name, and a count or "·" for none (tabular digits, fixed width). */
export interface TabLabel { name: string; count: string; title: string }

/**
 * The labels: inputs says the selected part's samples as passed/total
 * (each sample's latest run), runs how many runs, stats how many
 * benchmarks; "·" where there are none.
 */
export function tabLabels(v: Pick<DayView, "samples" | "runs" | "benchmarks" | "code_hash"> | null, part: number): Record<DayTab, TabLabel> {
  const r = v ? sampleRatio(v.samples ?? [], part, v.code_hash) : null;
  const runs = v?.runs.length ?? 0;
  const bench = v?.benchmarks?.length ?? 0;
  return {
    story: { name: "story", count: "", title: "the puzzle; before unlock, the countdown and checklist" },
    inputs: {
      name: "inputs", count: r && r.total > 0 ? `${r.pass}/${r.total}` : "·",
      title: r && r.total > 0 ? `part ${part}: ${r.pass} of ${r.total} samples passed on their latest run` : "your input and the samples (none yet for this part)",
    },
    runs: { name: "runs", count: runs > 0 ? String(runs) : "·", title: `${runs} run${runs === 1 ? "" : "s"} of this day` },
    stats: { name: "stats", count: bench > 0 ? String(bench) : "·", title: "the day's facts and your benchmarks" + (bench ? ` (${bench})` : "") },
    keys: { name: "keys", count: "", title: "every key, the command reference, the gateway and about" },
  };
}

/** The tab f (delta 1) or F (delta -1) goes to: the next or previous, around. */
export function stepTab(t: DayTab, delta: number): DayTab {
  const n = DAY_TABS.length;
  return DAY_TABS[(DAY_TABS.indexOf(t) + delta + n) % n];
}

/**
 * The tab after the shown day changed state: the story when the day you
 * were on unlocked (wasLocked, same day, now unlocked), otherwise the same.
 */
export function afterUnlock(t: DayTab, before: { day: number; locked: boolean } | null, now: { day: number; locked: boolean }): DayTab {
  return before && before.day === now.day && before.locked && !now.locked ? "story" : t;
}

/** Whether c (confirm a sample) may act: only where the samples are in sight, the story or the inputs tab. */
export function confirmVisible(t: DayTab): boolean {
  return t === "story" || t === "inputs";
}
