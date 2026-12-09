// Run modes on the dashboard (contract.Modes in Go): which mode r, t and
// the watcher run in, and how a run's mode is shown. Pure, so it can be
// tested; App.tsx keeps the choice.
import type { Run } from "./api";

export type ModeChoice = "auto" | "speed" | "debug" | "draw";

/** The switch's order: [mode: auto] → speed → debug → draw → auto. */
export const MODES: ModeChoice[] = ["auto", "speed", "debug", "draw"];

const KEY = "aoc.mode";

/** The next choice when the switch is clicked. */
export function nextMode(m: ModeChoice): ModeChoice {
  return MODES[(MODES.indexOf(m) + 1) % MODES.length];
}

/** A stored or sent value as a choice; anything else is auto. */
export function asMode(v: string | null | undefined): ModeChoice {
  return MODES.includes(v as ModeChoice) ? (v as ModeChoice) : "auto";
}

/**
 * The browser's choice. Kept per browser: the watcher in the daemon gets
 * the mode with its settings whenever the dashboard turns it on or the
 * switch changes, so it follows without a setting of its own. Storage may
 * be missing or throw (private windows): then the choice lasts the tab.
 */
export function loadMode(storage: Pick<Storage, "getItem"> | undefined): ModeChoice {
  try { return asMode(storage?.getItem(KEY)); } catch { return "auto"; }
}
export function saveMode(storage: Pick<Storage, "setItem"> | undefined, m: ModeChoice): void {
  try { storage?.setItem(KEY, m); } catch { /* this tab remembers */ }
}

/** The flag r and t add to their command line: nothing for auto, the CLI's defaults. */
export function modeFlag(m: ModeChoice): string {
  return m === "auto" ? "" : ` -mode ${m}`;
}

/** What the switch's hover says the choice does. */
export function modeTitle(m: ModeChoice): string {
  switch (m) {
    case "auto": return "mode auto: samples in debug, your input in speed (r, t and watch); click for speed";
    case "speed": return "mode speed: every run without debug output or drawings; click for debug";
    case "debug": return "mode debug: every run with debug output on stderr; click for draw";
    case "draw": return "mode draw: every run with debug output and drawings ($AOC_OUT frames); click for auto";
  }
}

/** A run's mode; runs from before modes ran as speed does. profile: aoc profile (a speed build in a loop, never a runtime). */
export function runVariant(r: Pick<Run, "variant">): "speed" | "debug" | "draw" | "profile" {
  return r.variant === "debug" || r.variant === "draw" || r.variant === "profile" ? r.variant : "speed";
}

/** What the run list's tag says on hover. */
export function variantTitle(r: Pick<Run, "variant">): string {
  const v = runVariant(r);
  if (v === "profile") return "profile run (aoc profile): solve in a loop with profiling on; profiled, not a benchmark, never a runtime or a best (its details open on the profile tab)";
  return `run in ${v} mode: its time includes debug output${v === "draw" ? " and drawing" : ""}`;
}

/** The run list's small tag: debug, draw and profile are marked, speed is the norm. */
export function variantTag(r: Pick<Run, "variant">): string | null {
  const v = runVariant(r);
  return v === "speed" ? null : v;
}
