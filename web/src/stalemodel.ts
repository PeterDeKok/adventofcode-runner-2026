// The stale re-bench (aoc bench -stale) in the dashboard: the header's "N
// not current" next to the total, the dialog's words and lists, and the
// commit dialog's offer when a plan commits shared code. Pure, so the views
// only lay it out.
import type { CommitPlan, StaleExcluded, StaleUnit, StaleView } from "./api";
import { pad2 } from "./format";

const s = (n: number) => (n === 1 ? "" : "s");

/** The header's link next to the total (Mine only; null: everything solved
 * has a current benchmark). N counts the stale parts, the ones left out and
 * the ones never benchmarked; parts not solved never count. */
export function staleLink(ov: { stale?: number; not_current?: number } | null | undefined): { label: string; title: string } | null {
  const n = ov?.not_current ?? 0;
  if (n <= 0) return null;
  const st = ov?.stale ?? 0;
  return {
    label: `${n} not current`,
    title: `${n} solved part${s(n)} without a benchmark of the code now (${st} stale only because shared code changed; the rest left out or never benchmarked): re-bench or bench them anyway in one job (aoc bench -stale)`,
  };
}

/** An estimate in words, as the CLI says it: "~40 s", "~3 min". */
export function estimateText(secs: number): string {
  if (secs < 90) return `~${Math.max(Math.round(secs), 1)} s`;
  return `~${Math.round(secs / 60)} min`;
}

/** The confirm's question: "Re-bench 4 parts over 3 days, 9 measurements, ~3 min?". */
export function staleQuestion(v: StaleView): string {
  if (v.parts === 0) return "Nothing is stale.";
  return `Re-bench ${v.summary}, ${estimateText(v.estimate)}?`;
}

/** The dialog's second list and what follows it: the parts not current but
 * left out (each with its reason; anyway: [a] benches it), and the parts
 * not solved, never offered. */
export function leftOut(v: StaleView): { left: StaleExcluded[]; unsolved: StaleExcluded[] } {
  const left: StaleExcluded[] = [];
  const unsolved: StaleExcluded[] = [];
  for (const x of v.excluded) (x.code === "not_solved" ? unsolved : left).push(x);
  return { left, unsolved };
}

/** The dialog's default (enter, the primary button): [a] when it was asked
 * for (`stale all`) or nothing is stale but something else is offered. */
export function defaultChoice(v: StaleView | null, all: boolean): "stale" | "all" {
  if (all) return "all";
  if (v && v.parts === 0 && (v.all_parts ?? 0) > 0) return "all";
  return "stale";
}

/** The dialog's two choices, each with its count and estimate: [y] the
 * stale parts, [a] those plus every left-out part that is solved. */
export function staleChoices(v: StaleView): { stale: { n: number; text: string }; all: { n: number; text: string } } {
  const all = v.all_parts ?? v.parts;
  return {
    stale: { n: v.parts, text: v.parts > 0 ? `${v.summary}, ${estimateText(v.estimate)}` : "nothing is stale" },
    all: { n: all, text: all > 0 ? `${v.all_summary ?? v.summary}, ${estimateText(v.all_estimate ?? v.estimate)}` : "nothing to benchmark" },
  };
}

/** A unit's day, part and solution: "d04 p2", "d04 p2 (fast)". */
export function unitName(u: Pick<StaleUnit, "day" | "part" | "solution">): string {
  return `d${pad2(u.day)} p${u.part}${u.solution && u.solution !== "main" ? ` (${u.solution})` : ""}`;
}

/** The commit dialog's offer before a plan that commits shared code (null: none). */
export function staleOffer(plan: CommitPlan | null): { label: string; note: string } | null {
  const n = plan?.stale ?? 0;
  if (!plan || n <= 0) return null;
  return {
    label: `[re-bench ${n} stale part${s(n)} first]`,
    note: `${n} part${s(n)} went stale only through shared code${plan.stale_summary ? ` (${plan.stale_summary})` : ""}: without a re-bench their rows in these commits' stats tables are –`,
  };
}
