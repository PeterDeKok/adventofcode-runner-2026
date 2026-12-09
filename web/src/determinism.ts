// The determinism check on the dashboard, kept pure so it can be tested.
// The daemon compares what runs and benchmarks printed anyway (Go:
// runs.Disagreements); these say so where it matters. Only differences are
// ever shown: two equal answers prove nothing, so there is no "same answer
// twice" mark, and nothing here starts a run by itself.
import type { BenchVersion, Part, PartTime, Run } from "./api";
import { quote } from "./format";
import { OLDER_METHOD } from "./oldermethod";

/** A run's mark: "⚠ same code, different answers: #4 7291 · #6 7290", or null. */
export function differsLabel(r: Pick<Run, "differs">): string | null {
  return r.differs ? `⚠ same code, different answers: ${r.differs}` : null;
}

/**
 * The disagreements among the runs, once each, for the line above the run
 * list: every affected run carries the same text, so repeating it under
 * each answer filled the list. Keyed by the text (one per code and input).
 */
export function differsSummary(runs: Pick<Run, "differs" | "label">[]): { label: string; differs: string }[] {
  const seen = new Set<string>();
  const out: { label: string; differs: string }[] = [];
  for (const r of runs) {
    if (!r.differs || seen.has(r.differs)) continue;
    seen.add(r.differs);
    out.push({ label: r.label, differs: r.differs });
  }
  return out;
}

/** Why a benchmark's times cannot be trusted, or null. */
export function benchUnreliable(v: Pick<BenchVersion, "nondeterministic" | "differs">): string | null {
  if (!v.nondeterministic) return null;
  return `nondeterministic: its runs printed different answers${v.differs ? ` (${v.differs})` : ""}; the times are unreliable (the code did different work between runs)`;
}

/**
 * The year overview's source mark for a part's time: b, b≈ (the benchmark
 * gate failed) or r (no benchmark of the code now: its fastest dev run).
 * Unreliable (nondeterministic) benchmarks never get here: the server skips them.
 */
export function timeMark(t: PartTime): { mark: string; title: string; older?: boolean } {
  const solve = t.timing === "harness" ? " · the solve call alone (aoc's timing harness), not the process" : "";
  if (t.source !== "bench") return { mark: "r", title: "no benchmark of the code now: its fastest correct dev run (not a benchmark)" + solve };
  const m = t.canonical
    ? { mark: "b", title: "benchmark median of the code now" + solve }
    : { mark: "b≈", title: "benchmark median of the code now (gate failed: not comparable)" + solve };
  return t.older_method ? { ...m, title: `${m.title} · ${OLDER_METHOD}`, older: true } : m;
}

/**
 * The submit box's [run again]: the command that runs the code its answer
 * came from once more, through the normal run path (samples, then your
 * input), so a second answer can be compared. Offered only while the box
 * holds that run's answer and the code is still the code that run saw: a
 * run now runs the code as it is, so after an edit it would not be "again".
 * null: nothing to offer.
 */
export function runAgainLine(day: number, part: Part | undefined, answer: string, runs: Run[]): string | null {
  if (!part?.from_run_id || part.stale || answer !== part.default_answer) return null;
  const r = runs.find((x) => x.id === part.from_run_id);
  if (!r) return null;
  const sol = r.solution && r.solution !== "main" ? ` -s ${quote(r.solution)}` : "";
  return `run ${day} -p ${part.part}${sol}`;
}
