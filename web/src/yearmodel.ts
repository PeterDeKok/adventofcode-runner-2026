// The top of the page and the year overview (36): the calendar's layout,
// the year line's star bars, the year strip's three states, and the
// overview table's columns, aggregates and shared log axis. Pure, so the
// view (yearview.tsx, top.tsx) only lays it out.
import type { CommitStatus, DayTile, FetchState, PartTime, Solve, UnlockRef, YearOverview, YearRef } from "./api";
import { countdown, duration, pad2 } from "./format";

/**
 * Columns of the calendar: one row up to 13 days (layout A: the 12-day
 * years), else two balanced rows with the longer first (B: 25 days as
 * 13 + 12), so no block is left alone on a row.
 */
export function calendarColumns(days: number): number {
  return days <= 13 ? Math.max(days, 1) : Math.ceil(days / 2);
}

/** The year line's thin gold bar: how full, 0..1 (no data: empty). */
export function starFill(y: YearRef): number {
  if (!y.data || y.days <= 0) return 0;
  return Math.min(1, Math.max(0, y.stars / (2 * y.days)));
}

/** A block's second line: its text, a muted part tag before it ("p1"), the full story for the tooltip. */
export interface TileSub { text: string; tag?: string; why?: string }

/**
 * A solved day's block time: the sum of both parts' times, each the one the
 * year overview and the header total take (the server's times), so the
 * blocks add up to that total. One part timed: its time, compact, with its
 * part as the tag ("p1" + "21ms"). None: no number, only the tooltip.
 */
export function tileTime(t: DayTile): TileSub {
  const solved = [1, 2].slice(0, t.stars); // part 2 opens only after part 1
  const times = solved.map((p) => t.times?.find((x) => x.part === p));
  const what = solved.map((p, i) => {
    const pt = times[i];
    if (!pt) return `p${p} no timed run`;
    const older = pt.source === "bench" && pt.older_method ? " ° older method" : "";
    return `p${p} ${duration(pt.ns)} (${pt.source ?? "run"}${pt.source === "bench" && !pt.canonical ? " ≈" : ""}${older}${pt.timing === "harness" ? ", solve call" : ""})`;
  });
  if (t.stars === 1) what.push("part 2 not solved");
  const timed = times.filter((x): x is PartTime => !!x);
  if (timed.length === 0) return { text: t.stars === 2 ? "solved" : "", why: what.join(" · ") };
  if (timed.length === 2) {
    const sum = timed[0].ns + timed[1].ns;
    const mixed = (timed[0].timing === "harness") !== (timed[1].timing === "harness");
    return { text: duration(sum), why: [...what, `sum ${duration(sum)}${mixed ? " (mixed: a solve time and a process time, not one measure)" : ""}`].join(" · ") };
  }
  return { text: duration(timed[0].ns).replace(" ", ""), tag: `p${timed[0].part}`, why: what.join(" · ") };
}

/** A fetch state as a block label, at most 8 characters to fit the block; fetchWhy has the full reason. */
export function fetchLabel(f: FetchState): string {
  return f.state === "queued" ? "queued" : f.state === "fetching" ? "fetching" : "failed";
}

/** A fetch state in full, for the block's tooltip. */
export function fetchWhy(f: FetchState): string {
  return f.state === "queued" ? "fetch queued" : f.state === "fetching" ? "fetching the story and input" : `fetch failed${f.error ? `: ${f.error}` : ""}`;
}

/**
 * A calendar block's second line. Status words ("part 1 open") are gone:
 * the stars say that. What is left is the best time, the unlock, and why
 * a day has nothing to show yet (its fetch). At most 8 characters (6 after
 * a part tag), so it fits the block at every width (13 blocks in a 960 px
 * row, styles.css); the reason in full is in why, for the tooltip.
 */
export function tileSub(t: DayTile, nextLocked: number | undefined, now: number): TileSub {
  if (t.locked) {
    if (t.day !== nextLocked) return { text: `Dec ${t.day}` };
    const left = Date.parse(t.unlock) - now;
    // A day or more away: days and hours ("2d 05h"), the full countdown on hover.
    if (left < 86400_000) return { text: countdown(left) };
    return { text: `${Math.floor(left / 86400_000)}d ${pad2(Math.floor(left / 3600_000) % 24)}h`, why: `unlocks in ${countdown(left)}` };
  }
  if (t.stars > 0) return tileTime(t);
  if (t.fetch) return { text: fetchLabel(t.fetch), why: fetchWhy(t.fetch) };
  if (t.story_parts === 0) return { text: "no story", why: "story and input not fetched yet" };
  return t.input ? { text: "" } : { text: "no input", why: "input not fetched yet" };
}

/** Solve times the overview shows: from unlock in the current year, from your start in past ones. */
export type SolveBasis = "unlock" | "start";

export function solveBasis(year: number, currentYear: number): SolveBasis {
  return year >= currentYear ? "unlock" : "start";
}

/** The one wording for both bases, used by the label, the tooltips and the footnote. */
export function basisText(b: SolveBasis): string {
  return b === "unlock" ? "from unlock to the star" : "from when you started the day to the star";
}

/** A star's solve time in seconds on a basis (null: not recorded). */
export function solveSecs(s: Solve | undefined, b: SolveBasis): number | null {
  if (!s) return null;
  const v = b === "unlock" ? s.official_s : s.yours_s;
  return v == null || v < 0 ? null : v;
}

/** Compact solve time, as the overview table shows it: m:ss under an hour, h:mm:ss, ">24h", "–". */
export function shortSolve(secs: number | null): string {
  if (secs == null) return "–";
  if (secs >= 86400) return ">24h";
  const s = Math.floor(secs);
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, r = s % 60;
  return h > 0 ? `${h}:${pad2(m)}:${pad2(r)}` : `${m}:${pad2(r)}`;
}

/** Interpolated median, as the server's box stats compute it (null: no values). */
export function median(xs: number[]): number | null {
  if (xs.length === 0) return null;
  const s = [...xs].sort((a, b) => a - b);
  const x = 0.5 * (s.length - 1), i = Math.floor(x);
  return i + 1 >= s.length ? s[s.length - 1] : s[i] + (x - i) * (s[i + 1] - s[i]);
}

/** min, median, max and total of a column (null: nothing in it). */
export interface Agg { min: number; median: number; max: number; total: number }
export function aggregate(xs: (number | null | undefined)[]): Agg | null {
  const v = xs.filter((x): x is number => x != null);
  if (v.length === 0) return null;
  return { min: Math.min(...v), median: median(v)!, max: Math.max(...v), total: v.reduce((a, b) => a + b, 0) };
}

/** A day's commit mark over its solved parts: ✓ all committed, ~ changed since, – a solved part without one (or nothing solved). */
export function dayCommit(s: CommitStatus | null | undefined, solved: number[]): "✓" | "~" | "–" {
  if (!s || solved.length === 0) return "–";
  if (solved.some((p) => !s.parts[p - 1])) return "–";
  return s.changed ? "~" : "✓";
}

/** One row of the overview table. */
export interface DayRow {
  day: number;
  stars: number;
  locked: boolean;
  lang: string; // executor, "" unknown
  solve: [number | null, number | null]; // seconds, on the year's basis
  solves: [Solve | undefined, Solve | undefined];
  time: [PartTime | undefined, PartTime | undefined]; // ns 0: solved without a run
  runs: number;
  bench: boolean; // a benchmark of a solved part exists
  commit: "✓" | "~" | "–" | null; // null: no git repo
}

export function dayRows(v: YearOverview, tiles: DayTile[], b: SolveBasis): DayRow[] {
  const rows: DayRow[] = [];
  for (let d = 1; d <= v.days; d++) {
    const tile = tiles.find((t) => t.day === d);
    const time = [1, 2].map((p) => v.times.find((t) => t.day === d && t.part === p) ?? v.untimed.find((t) => t.day === d && t.part === p)) as DayRow["time"];
    const solves = [1, 2].map((p) => v.solves?.find((s) => s.day === d && s.part === p)) as DayRow["solves"];
    const solved = [1, 2].filter((_, i) => time[i] || solves[i]);
    rows.push({
      day: d,
      stars: tile?.stars ?? solved.length,
      locked: tile?.locked ?? false,
      lang: v.langs?.[d - 1] ?? "",
      solve: [solveSecs(solves[0], b), solveSecs(solves[1], b)],
      solves,
      time,
      runs: v.runs?.[d - 1] ?? 0,
      bench: time.some((t) => t?.source === "bench"),
      commit: v.commits ? dayCommit(v.commits[d - 1], solved) : null,
    });
  }
  return rows;
}

/** The days with a solved part that is not committed, or changed since its commit. */
export function uncommittedDays(rows: DayRow[]): number[] {
  return rows.filter((r) => r.commit !== null && r.commit !== "✓" && r.stars > 0).map((r) => r.day);
}

/** The year strip's "next" section, long (1366 px) and short (960 px), and the day [open] goes to. */
export interface StripNext { long: string; short: string; time?: string; day: number | null; countdown: boolean; done: boolean }

/**
 * Three states, from data only: the current year before an unlock (the
 * countdown first), a year with an open part (the first one), a year with
 * every star (then [open] goes to the first uncommitted day).
 */
export function stripNext(o: { days: DayTile[]; next?: UnlockRef; now: number; uncommitted: number[] }): StripNext {
  if (o.next) {
    const left = countdown(Date.parse(o.next.at) - o.now);
    return { long: `day ${pad2(o.next.day)} in`, short: `d${pad2(o.next.day)} in`, time: left, day: o.next.day, countdown: true, done: false };
  }
  const open = o.days.find((t) => !t.locked && t.stars < 2);
  if (open) {
    const p = open.stars + 1;
    return { long: `day ${pad2(open.day)} part ${p} open`, short: `d${pad2(open.day)} p${p} open`, day: open.day, countdown: false, done: false };
  }
  if (o.days.length > 0 && o.days.every((t) => t.stars === 2)) {
    return { long: "all ★", short: "all ★", day: o.uncommitted[0] ?? null, countdown: false, done: true };
  }
  return { long: "nothing open", short: "nothing open", day: null, countdown: false, done: false };
}

/** "(days 04, 11)": the finished year's leftovers, at most a few named. */
export function dayList(days: number[], max = 4): string {
  if (days.length === 0) return "";
  const shown = days.slice(0, max).map(pad2).join(", ");
  return `(day${days.length === 1 ? "" : "s"} ${shown}${days.length > max ? ", …" : ""})`;
}

const MS = 1e6;
/**
 * The overview's one log axis, in ns: decades from 1 ms to 10 s, widened
 * by a decade at a time only when a time falls outside, so the ticks stay
 * put from year to year.
 */
export function logAxis(values: number[]): { lo: number; hi: number; ticks: number[] } {
  let lo = MS, hi = 10_000 * MS;
  for (const v of values) {
    if (v <= 0) continue;
    while (v < lo) lo /= 10;
    while (v > hi) hi *= 10;
  }
  const ticks: number[] = [];
  for (let t = lo; t <= hi * 1.0001; t *= 10) ticks.push(Math.round(t));
  return { lo, hi, ticks };
}

/** A tick's label: "1 ms", "10 s", "100 µs". */
export function tickLabel(ns: number): string {
  if (ns < 1e6) return `${ns / 1e3} µs`;
  if (ns < 1e9) return `${ns / 1e6} ms`;
  return `${ns / 1e9} s`;
}

/** Where a time sits on the axis, 0..1 (clamped). */
export function axisPos(ns: number, ax: { lo: number; hi: number }): number {
  if (ns <= 0) return 0;
  const x = (Math.log10(ns) - Math.log10(ax.lo)) / (Math.log10(ax.hi) - Math.log10(ax.lo));
  return Math.min(1, Math.max(0, x));
}

/** A language tile: the executor's monogram and its own colour, muted (variant b). */
export interface LangTile { label: string; title: string; rgb: [number, number, number] | null }

const LANGS: Record<string, { label: string; rgb: [number, number, number] }> = {
  go: { label: "Go", rgb: [0, 173, 216] },
  node: { label: "JS", rgb: [95, 160, 78] }, // node's green: Python has the yellow
  python: { label: "Py", rgb: [255, 212, 59] },
  rust: { label: "Rs", rgb: [222, 165, 132] },
  typescript: { label: "TS", rgb: [49, 120, 198] },
};

export function langTile(exec: string): LangTile | null {
  if (!exec) return null;
  const k = LANGS[exec.toLowerCase()];
  if (k) return { label: k.label, title: exec, rgb: k.rgb };
  const label = exec.slice(0, 2);
  return { label: label.charAt(0).toUpperCase() + label.slice(1), title: exec, rgb: null };
}

/** The tile's muted colours from its own: a faint fill, a half border, the text lifted towards white. */
export function tileStyle(rgb: [number, number, number]): { background: string; border: string; color: string } {
  const [r, g, b] = rgb;
  const lift = (c: number) => Math.round(c + (255 - c) * 2 / 3);
  return {
    background: `rgba(${r},${g},${b},.22)`,
    border: `1px solid rgba(${r},${g},${b},.55)`,
    color: `rgb(${lift(r)},${lift(g)},${lift(b)})`,
  };
}

/** The day j/k moves the highlight to: one step, within the year. */
export function stepDay(day: number, delta: number, days: number): number {
  return Math.min(days, Math.max(1, day + delta));
}
