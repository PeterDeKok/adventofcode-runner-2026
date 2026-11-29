// Which tab a run's details show (RunOutput in output.tsx).

/** The run details' tabs: draw (the run's drawings), the output's streams, logs and replay. */
export type Tab = "draw" | "all" | "err" | "out" | "logs" | "replay";

/**
 * The tab to show. The drawings (frames players and charts) load after the
 * output: once there are any, the details open on the draw tab, unless a
 * tab was picked meanwhile. Without drawings there is no draw tab, so the
 * output is shown instead.
 */
export function runTab(tab: Tab, hasDraw: boolean, picked: boolean): Tab {
  if (hasDraw && !picked) return "draw";
  if (tab === "draw" && !hasDraw) return "all";
  return tab;
}
