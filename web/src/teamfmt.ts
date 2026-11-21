// Pure helpers for the Team view, kept separate so they can be tested.
import type { TeamMember, TeamView } from "./api";

export type Cell = "2" | "1" | "0" | "locked" | "unknown";

export interface BoardRow {
  key: string; name: string; other: boolean; stars: number | null;
  /** Why the row has no stars: null when it has them. */
  gap: string | null;
  cells: Cell[];
}

const gaps: Record<TeamMember["board"], string | null> = {
  on: null,
  no_id: "no aoc_id in team.toml",
  absent: "not on the leaderboard",
  no_snapshot: "no snapshot",
};

function cells(stars: number[] | undefined, days: number, unlocked: number): Cell[] {
  const out: Cell[] = [];
  for (let d = 1; d <= days; d++) {
    if (d > unlocked) out.push("locked");
    else if (!stars) out.push("unknown");
    else out.push(String(Math.max(0, Math.min(2, stars[d - 1] ?? 0))) as Cell);
  }
  return out;
}

/**
 * Leaderboard rows: members with stars first (most stars, then name), then
 * members without (in team.toml order), then people on the leaderboard who
 * are not in team.toml.
 */
export function boardRows(v: TeamView): BoardRow[] {
  const on = v.members.filter((m) => m.board === "on")
    .sort((a, b) => b.stars - a.stars || b.local_score - a.local_score || a.name.localeCompare(b.name));
  const off = v.members.filter((m) => m.board !== "on");
  const rows: BoardRow[] = [...on, ...off].map((m) => ({
    key: "m:" + m.handle, name: m.name, other: false,
    stars: m.board === "on" ? m.stars : null, gap: gaps[m.board],
    cells: cells(m.board === "on" ? m.day_stars : undefined, v.days, v.unlocked),
  }));
  for (const o of v.others ?? []) {
    rows.push({ key: "o:" + o.aoc_id, name: o.name, other: true, stars: o.stars, gap: null, cells: cells(o.day_stars, v.days, v.unlocked) });
  }
  return rows;
}

/** "just now", "5 min ago", "3 h ago", "2 days ago". */
export function ago(iso: string | undefined, now: number): string {
  if (!iso || iso.startsWith("0001")) return "never";
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  const d = Math.floor(s / 86400);
  return `${d} day${d === 1 ? "" : "s"} ago`;
}

/** The sync line: state, and how old the data is. */
export function syncLine(v: TeamView, now: number): { text: string; cls: "ok" | "warn" | "bad" | "muted" } {
  if (v.syncing) return { text: "syncing…", cls: "muted" };
  const st = v.sync.state;
  if (!st) return { text: "not synced yet", cls: "muted" };
  if (st === "ok") return { text: `synced ${ago(v.sync.synced_at, now)}`, cls: "ok" };
  const what = st === "no_access" ? "no access" : st === "offline" ? "unreachable" : "sync failed";
  const data = v.has_data ? ` · showing data from ${ago(v.sync.synced_at, now)}` : "";
  return { text: `${what} (tried ${ago(v.sync.attempt_at, now)})${data}`, cls: st === "offline" ? "warn" : "bad" };
}

/** Days that have benchmark results for anyone, ascending. */
export function benchDays(v: TeamView): number[] {
  const s = new Set<number>();
  for (const m of v.members) for (const c of m.bench ?? []) s.add(c.day);
  return [...s].sort((a, b) => a - b);
}
