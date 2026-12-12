// The stale re-bench (aoc bench -stale) in the dashboard: the header's "N
// stale" next to the total, the confirm's words, and the commit dialog's
// offer when a plan commits shared code. Pure, so the views only lay it out.
import type { CommitPlan, StaleUnit, StaleView } from "./api";
import { pad2 } from "./format";

const s = (n: number) => (n === 1 ? "" : "s");

/** The header's link next to the total (Mine only; null: nothing stale). */
export function staleLink(ov: { stale?: number } | null | undefined): { label: string; title: string } | null {
  const n = ov?.stale ?? 0;
  if (n <= 0) return null;
  return {
    label: `${n} stale`,
    title: `${n} part${s(n)} whose benchmark went stale only because shared code changed (or a real input has no benchmark of the code now): re-bench them in one job (aoc bench -stale)`,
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
