// A run's verdict as the views show it. A cancelled run (stopped before it
// finished: the cancel button, its client gone, a newer save, the daemon
// stopping) is listed quietly with why, and never counts.

/** A verdict in words: "timed out"; a cancelled run with why ("cancelled · cancel button"). */
export function verdictText(r: { verdict: string; reason?: string }): string {
  if (r.verdict === "cancelled" && r.reason) return `cancelled · ${r.reason}`;
  return r.verdict.replace("_", " ");
}

/** The class of a verdict's cell: ok, bad, warn; muted (quiet) for a cancelled run or none. */
export function verdictClass(v?: string): string {
  switch (v) {
    case "correct": return "ok";
    case "wrong": case "failed": case "timed_out": return "bad";
    case "unverified": return "warn";
    case "cancelled": return "muted cancelled";
  }
  return "muted";
}

/** The runs that count: every one but the cancelled. */
export function counted<T extends { verdict: string }>(runs: T[]): T[] {
  return runs.filter((r) => r.verdict !== "cancelled");
}
