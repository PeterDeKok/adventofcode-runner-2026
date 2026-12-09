// ° marks a benchmark measured by an older benchmark protocol (each warmup
// in its own VM): its numbers stand but are not comparable with current
// benchmarks, and the next b measures it again. The bench table, aoc bench
// stats and the README mark it; so do the day's best, the year overview,
// the header total and the calendar's tooltips.

/** What ° means, for tooltips. */
export const OLDER_METHOD = "older method: measured before warmups ran in the measuring VM, so not comparable with current benchmarks; b measures it again";

/** The header total's ° when some of the parts it sums are benchmarks of an older method; null: none. */
export function olderTotal(times: { older_method?: boolean }[]): { mark: string; title: string } | null {
  const n = times.filter((t) => t.older_method).length;
  if (n === 0) return null;
  return { mark: "°", title: `${n === 1 ? "1 part's time" : `${n} parts' times`}: ${OLDER_METHOD}` };
}
