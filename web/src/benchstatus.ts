import type { BenchRequested, BenchStatus } from "./api";
import { duration } from "./format";

/**
 * The Benchmarks section's one status line; retry: offer [retry]; again:
 * nothing was measured because this code was (offer B, a forced run).
 */
export interface BenchLine { text: string; tone: "warn" | "bad"; retry: boolean; again?: boolean }

export function ordinal(n: number): string {
  const t = n % 100;
  if (t >= 11 && t <= 13) return `${n}th`;
  return `${n}${["th", "st", "nd", "rd"][n % 10] ?? "th"}`;
}

function hhmm(t: Date): string {
  return `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
}

/** A time as the day view shows it: 22:45 today, else Nov 23, 22:45. */
function when(t: Date, now: number): string {
  if (t.toDateString() === new Date(now).toDateString()) return hhmm(t);
  return t.toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

/**
 * queueLines is the benchmark queue as the Benchmarks section lists it,
 * one line per queued job: "#1 2026 day 4 part 1", this day's marked.
 */
export function queueLines(st: BenchStatus | undefined): string[] {
  return (st?.queue ?? []).map((q) => `#${q.position} ${q.what}${q.day ? " (this day)" : ""}${q.deferred ? ` · waiting: ${q.deferred}` : ""}`);
}

/**
 * requestText is what a benchmark request says in the toast: "benchmark
 * queued (#2): day 4 part 1", "benchmark already queued (#1): …". A daemon
 * from before the queue sends no note: "queued".
 */
export function requestText(r: Pick<BenchRequested, "note">, what: string): string {
  return `benchmark ${r.note ?? "queued"}: ${what}`;
}

/**
 * cachedText says that a benchmark measured nothing because the same code
 * (same tree, executor, input, part, VM profile, solution) was measured
 * already, and when that was.
 */
export function cachedText(st: BenchStatus, now: number): string {
  const at = st.reused ? Date.parse(st.reused) : NaN;
  return `already benchmarked: same code as ${Number.isNaN(at) ? "an earlier result" : `the ${when(new Date(at), now)} result`}`;
}

/**
 * benchLine says where the day's benchmark is: its place in line (or why it
 * waits, and when the worker tries again), its phase and runs, why it
 * failed, or that it reused an earlier result (part: the one shown, named
 * when the job was for the other). null: nothing to show.
 */
export function benchLine(st: BenchStatus | undefined, legacy: "queued" | "running" | undefined, now: number, part?: number): BenchLine | null {
  if (!st) { // a daemon from before bench_status
    if (!legacy) return null;
    return { text: legacy === "running" ? "measuring…" : "queued…", tone: "warn", retry: false };
  }
  if (st.state === "failed") return { text: `failed: ${st.error ?? "unknown error"}`, tone: "bad", retry: true };
  if (st.state === "cached") {
    const other = st.part && part && st.part !== part ? ` (part ${st.part})` : "";
    return { text: cachedText(st, now) + other, tone: "warn", retry: false, again: true };
  }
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
