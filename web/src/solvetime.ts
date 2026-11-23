// Solve times (Go: internal/solvetime). The server sends seconds; these
// format them the way adventofcode.com's personal stats do, and the CLI
// (solvetime.Format) does: h:mm:ss, ">24h" from a full day on, "—" unknown.
import type { DayView, Solve, Star } from "./api";

/** h:mm:ss, ">24h" from 24 hours on, "—" without a time. */
export function solveTime(secs?: number | null): string {
  if (secs == null || secs < 0) return "—";
  if (secs >= 86400) return ">24h";
  const s = Math.floor(secs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${Math.floor(s / 3600)}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}`;
}

/** The star's exact moment, local: "2 Dec 2026, 06:12:34" (timeZone: tests). */
export function starMoment(iso: string, timeZone?: string): string {
  return new Intl.DateTimeFormat("en-GB", {
    timeZone, day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false,
  }).format(new Date(iso));
}

/** The day card's addition to a solved part: "★ 0:12:34 · yours 0:08:10", the star's moment on hover. */
export function starLine(star: Star, timeZone?: string): { official: string; yours: string; title: string } {
  return {
    official: `★ ${solveTime(star.official_s)}`,
    yours: `yours ${solveTime(star.yours_s)}`,
    title: `star at ${starMoment(star.at, timeZone)} · official: from unlock · yours: from when you started the day`
      + (star.yours_s == null ? " (not recorded for this day)" : ""),
  };
}

/** A year-overview cell: official time, yours beside it, the rank where the team data has one. */
export function solveCell(s: Solve, timeZone?: string): { official: string; yours: string; rank: string; title: string } {
  const rank = s.rank ? `#${s.rank}` : "";
  return {
    official: solveTime(s.official_s),
    yours: solveTime(s.yours_s),
    rank,
    title: `day ${s.day} part ${s.part}: star at ${starMoment(s.at, timeZone)} · official ${solveTime(s.official_s)} · yours ${solveTime(s.yours_s)}`
      + (s.rank ? ` · #${s.rank} on the private leaderboard` : ""),
  };
}

/**
 * The page events that can count as working on the day on screen: a key
 * press, a click, a scroll (the wheel, or a scroll event). Mouse movement
 * never does: a pointer crossing the window is no sign of anyone working.
 */
export const START_EVENTS = ["keydown", "click", "wheel", "scroll"] as const;

/** What startOnInteraction needs of an event. */
export interface Interaction {
  type: string;
  /** keydown: the key ("Shift" alone is not a key press of any meaning). */
  key?: string;
  /**
   * scroll: whether the page has had a person's input just now
   * (navigator.userActivation.isActive; absent where unsupported, then
   * true). The page scrolls itself too (back to the top on a new day, the
   * command bar into view, scroll anchoring when the story arrives), and
   * that is not you.
   */
  userActive?: boolean;
}

const MODIFIERS = new Set(["Shift", "Control", "Alt", "Meta", "AltGraph", "CapsLock", "OS"]);

/** Whether an event is a person working: a key press, a click or a scroll; never mouse movement. */
export function isInteraction(ev: Interaction): boolean {
  switch (ev.type) {
    case "keydown": return !MODIFIERS.has(ev.key ?? "");
    case "click": case "wheel": return true;
    case "scroll": return ev.userActive !== false;
    default: return false;
  }
}

/**
 * The day to report as started after an interaction ("year/day"), or null.
 * before is wantsStart's key when the event happened, after the same once
 * the page has handled it: an event that took you to another day (h/l, a
 * click in the calendar, another tab) was leaving the day, not working on
 * it, so it starts neither. Each day is reported at most once per page
 * load (sent), however many keys follow.
 */
export function startOnInteraction(ev: Interaction, before: string | null, after: string | null, sent: ReadonlySet<string>): string | null {
  if (!before || before !== after || !isInteraction(ev) || sent.has(before)) return null;
  return before;
}

/**
 * The day an interaction would start ("year/day"), or null: an unlocked
 * day, shown in Mine, not started yet, without a star (solved before
 * starts were recorded: the server keeps no start), and not reported
 * already in this page.
 */
export function wantsStart(view: DayView | null, o: { shown: boolean; sent: ReadonlySet<string> }): string | null {
  if (!view || view.locked || !o.shown || view.start) return null;
  if (view.parts.some((p) => p.star)) return null;
  const key = `${view.year}/${view.day}`;
  return o.sent.has(key) ? null : key;
}
