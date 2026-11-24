import type { BenchStatus } from "./api";
import { duration } from "./format";

/** The Benchmarks section's one status line; retry: offer [retry]. */
export interface BenchLine { text: string; tone: "warn" | "bad"; retry: boolean }

export function ordinal(n: number): string {
  const t = n % 100;
  if (t >= 11 && t <= 13) return `${n}th`;
  return `${n}${["th", "st", "nd", "rd"][n % 10] ?? "th"}`;
}

function hhmm(t: Date): string {
  return `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
}

/**
 * benchLine says where the day's benchmark is: its place in line (or why it
 * waits, and when the worker tries again), its phase and runs, or why it
 * failed. null: nothing to show.
 */
export function benchLine(st: BenchStatus | undefined, legacy: "queued" | "running" | undefined, now: number): BenchLine | null {
  if (!st) { // a daemon from before bench_status
    if (!legacy) return null;
    return { text: legacy === "running" ? "measuring…" : "queued…", tone: "warn", retry: false };
  }
  if (st.state === "failed") return { text: `failed: ${st.error ?? "unknown error"}`, tone: "bad", retry: true };
  if (st.state === "queued") {
    if (st.deferred) {
      const at = st.retry ? Date.parse(st.retry) : NaN;
      return { text: `deferred: ${st.deferred}${at > now ? ` · retried ${hhmm(new Date(at))}` : ""}`, tone: "warn", retry: false };
    }
    return { text: st.position ? `queued · ${ordinal(st.position)} in line` : "queued", tone: "warn", retry: false };
  }
  const done = st.done ?? 0, total = st.total ?? 0;
  let text: string;
  switch (st.phase) {
    case "building": text = total > 1 ? `building ${done + 1}/${total}` : "building"; break;
    case "qualifying": text = "qualifying run"; break;
    case "warming up": text = `warming up ${done}/${total}`; break;
    case "measuring": text = `measuring ${done}/${total}`; break;
    default: text = "starting";
  }
  if (st.so_far_ns) text += ` · ${duration(st.so_far_ns)} so far`;
  return { text, tone: "warn", retry: false };
}
