// The strip at the top of every view around an unlock (internal/readiness):
// a countdown with a way to the day, and what would get in the way of
// starting it, each with its fix. The daemon sends the check; the browser
// adds what only it knows: its notification permission, whether it still
// reaches the daemon, and whether you went to the day. Pure functions of
// those and the time, so they can be tested.
import type { Problem, Upcoming } from "./api";

/** How long before an unlock the check opens (readiness.Lead). */
export const LEAD_MS = 10 * 60_000;
/** A state older than this means the daemon is gone (it is reloaded every 10 s in a window). */
export const STALE_MS = 90_000;

export type Permission = NotificationPermission | "unsupported";

export interface StripInput {
  up?: Upcoming;
  now: number;
  /** Where the dashboard is: the tab, and the year and day shown. */
  tab: "mine" | "team" | "settings";
  year: number;
  day: number | null;
  /** The locked day's own ready check is on screen: it shows the cookie, VM and notification lines. */
  panel: boolean;
  /** You went to the day after its unlock (this tab or another). */
  visited: boolean;
  permission: Permission;
  /** The last state could not be loaded, or is older than STALE_MS. */
  daemonGone: boolean;
}

export interface Strip {
  /** "Day 2 unlocks in 9:41" or "Day 2 is out" (null: hidden: you are on the day). */
  line: string | null;
  year: number;
  day: number;
  problems: Problem[];
  /** Something to fix (info alone stays calm). */
  amber: boolean;
}

/** m:ss (h:mm:ss beyond an hour), like readiness.Countdown. */
export function mmss(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  const pad = (n: number) => String(n).padStart(2, "0");
  return s >= 3600 ? `${Math.floor(s / 3600)}:${pad(Math.floor((s % 3600) / 60))}:${pad(s % 60)}` : `${Math.floor(s / 60)}:${pad(s % 60)}`;
}

/** The order the problems are listed in (readiness's codes). */
const ORDER = ["cookie", "vm", "daemon", "code", "notify", "clock", "watch"];
/** Lines the locked day's ready check has itself (with their fix). */
const IN_PANEL = new Set(["cookie", "vm", "notify"]);

/** The browser's part: notifications, when you asked for one before unlock. */
export function notifyProblem(up: Upcoming, permission: Permission): Problem | null {
  if (!up.notify_unlock || permission === "granted") return null;
  if (permission === "default") return { code: "notify", text: "notifications not allowed yet", action: "ask" };
  if (permission === "denied") return { code: "notify", text: "notifications blocked: allow notifications for this site" };
  return { code: "notify", text: "this browser cannot notify", info: true };
}

/** Whether the shown day is the one that unlocks (the Mine view, that year). */
export function onTheDay(up: Upcoming, tab: StripInput["tab"], year: number, day: number | null): boolean {
  return tab === "mine" && year === up.year && day === up.day;
}

/** The strip (null: nothing to show). */
export function strip(i: StripInput): Strip | null {
  const up = i.up;
  // A gone daemon sends nothing new: the last check holds while its window does.
  if (!up || i.now < Date.parse(up.from) || i.now >= Date.parse(up.to)) return null;
  const at = Date.parse(up.at);
  const here = onTheDay(up, i.tab, i.year, i.day);
  let line: string | null;
  if (i.now < at) line = here ? null : `Day ${up.day} unlocks in ${mmss(at - i.now)}`;
  else line = here || i.visited ? null : `Day ${up.day} is out`;

  let problems: Problem[] = [];
  if (!up.story) {
    // Without the daemon, its list is out of date and nothing on it can be fixed from here.
    problems = i.daemonGone ? [{ code: "daemon", text: "daemon not reachable", cmd: "aoc daemon start" }] : [...up.problems];
    const n = notifyProblem(up, i.permission);
    if (n) problems.push(n);
    if (i.panel) problems = problems.filter((p) => !IN_PANEL.has(p.code));
    problems.sort((a, b) => ORDER.indexOf(a.code) - ORDER.indexOf(b.code));
  }
  if (line === null && problems.length === 0) return null;
  return { line, year: up.year, day: up.day, problems, amber: problems.some((p) => !p.info) };
}

/** A problem's fix: a button (label), or the command to run (with a word before it). */
export function fix(p: Problem, day: number): { button?: string; cmd?: string; prefix?: string } {
  switch (p.action) {
    case "unlock": return { button: "[unlock]" };
    case "warm": return { button: "[warm VM]" };
    case "new": return { button: p.dir && !p.dir.startsWith("day ") ? `[create ${p.dir}/]` : `[create day ${day}]` };
    case "watch": return { button: `[watch day ${day} instead]` };
    case "ask": return { button: "[allow notifications]" };
  }
  if (!p.cmd) return {};
  return { cmd: p.cmd, prefix: p.code === "daemon" ? "start:" : undefined };
}

/** localStorage keys: the day was visited after unlock; its notification was sent. */
export const visitedKey = (year: number, day: number) => `aoc.visited.${year}-${day}`;
export const noticeKey = (year: number, day: number) => `aoc.unlock-notice.${year}-${day}`;

/**
 * Whether going to the day now counts as a visit: on it, at or after its
 * unlock (before, the big countdown is there; leaving and coming back after
 * unlock is what the strip waits for).
 */
export function visits(up: Upcoming | undefined, now: number, tab: StripInput["tab"], year: number, day: number | null): boolean {
  return !!up && now >= Date.parse(up.at) && now < Date.parse(up.to) && onTheDay(up, tab, year, day);
}

/**
 * The desktop notification before unlock, if one is due: opted in, allowed,
 * from LEAD before the unlock until it, and not sent yet for this day (sent
 * says so, across tabs).
 */
export function unlockNotice(up: Upcoming | undefined, now: number, permission: Permission, sent: boolean): { title: string; body: string } | null {
  if (!up || !up.notify_unlock || permission !== "granted" || sent || up.story) return null;
  const at = Date.parse(up.at);
  if (now < at - LEAD_MS || now >= at) return null;
  const min = Math.max(1, Math.ceil((at - now) / 60_000));
  return { title: `Day ${up.day} unlocks in ${min} min`, body: "The dashboard has the countdown, and what would get in the way." };
}

/**
 * [watch day N instead]: the watcher on the other day goes off, and one on
 * the day's part 1 comes on, with the same solution (main if the day has no
 * such solution: the caller retries with main).
 */
export function watchMove(p: Problem, up: Upcoming): { off: { year: number; day: number }; on: { year: number; day: number; part: number; solution: string } } | null {
  if (p.action !== "watch" || !p.watch_day || !p.watch_year) return null;
  return {
    off: { year: p.watch_year, day: p.watch_day },
    on: { year: up.year, day: up.day, part: 1, solution: p.watch_solution || "main" },
  };
}
