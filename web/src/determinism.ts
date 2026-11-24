// The determinism check on the dashboard, kept pure so it can be tested.
// The daemon compares what runs and benchmarks printed anyway (Go:
// runs.Disagreements); these say so where it matters. Only differences are
// ever shown: two equal answers prove nothing, so there is no "same answer
// twice" mark, and nothing here starts a run by itself.
import type { BenchVersion, Part, PartTime, Run } from "./api";
import type { Fold } from "./watchfold";
import { quote } from "./format";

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

/**
 * A folded row of watch runs carries the mark of any run in it: a fold
 * spans code versions, so its newest run may be clean while an older one
 * (another code) disagreed with a run elsewhere in the list.
 */
export function foldDiffers(f: Fold): string | null {
  for (const r of f.runs) {
    const l = differsLabel(r);
    if (l) return l;
  }
  return null;
}

/** Why a benchmark's times cannot be trusted, or null. */
export function benchUnreliable(v: Pick<BenchVersion, "nondeterministic" | "differs">): string | null {
  if (!v.nondeterministic) return null;
  return `nondeterministic: its runs printed different answers${v.differs ? ` (${v.differs})` : ""}; the times are unreliable (the code did different work between runs)`;
}

/** The year overview's source mark for a part's time: r, b, b≈, with ! when unreliable. */
export function timeMark(t: PartTime): { mark: string; title: string } {
  if (t.source !== "bench") return { mark: "r", title: "fastest correct run" };
  let title = t.canonical ? "benchmark median" : "benchmark median (gate failed: not comparable)";
  let mark = t.canonical ? "b" : "b≈";
  if (t.nondeterministic) {
    mark += "!";
    title += " · unreliable: its runs printed different answers";
  }
  return { mark, title };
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
