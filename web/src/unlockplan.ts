// The at-unlock checklist of a locked day, the day card's code and fetch
// rows after unlock, and the banner that announces the day's code. Pure
// functions of the day view and the time, so they can be tested.
import type { DayView, EarlyPending } from "./api";

export type Mark = "done" | "wait" | "failed" | "skipped" | "off";

/** One line of the at-unlock checklist. */
export interface CheckLine {
  key: "create" | "story" | "input" | "samples" | "notify";
  mark: Mark;
  what: string;
  when: string; // local time it happened or will ("" unknown)
  how: string;
  title?: string; // more on hover (full paths)
  skip?: boolean; // the create line offers [skip]
  skipKey?: boolean; // ... and X does it (announced: the banner's creation)
}

const DAY_MS = 86_400_000;

/** Local "HH:MM:SS" (timeZone: tests). */
export function hms(iso: string, timeZone?: string): string {
  return new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false }).format(new Date(iso));
}

/** Local "HH:MM" (timeZone: tests). */
export function hm(iso: string, timeZone?: string): string {
  return new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", minute: "2-digit", hour12: false }).format(new Date(iso));
}

function localDate(iso: string, timeZone?: string): string {
  return new Intl.DateTimeFormat("en-US", { timeZone, month: "short", day: "numeric" }).format(new Date(iso));
}

/** HH:MM:SS on the unlock's own (local) date, else "Dec 3 14:02". */
export function sameDayTime(iso: string, unlock: string, timeZone?: string): string {
  return localDate(iso, timeZone) === localDate(unlock, timeZone) ? hms(iso, timeZone) : `${localDate(iso, timeZone)} ${hm(iso, timeZone)}`;
}

function secs(fromIso: string, toIso: string): string {
  return ((Date.parse(toIso) - Date.parse(fromIso)) / 1000).toFixed(1);
}

function baseName(p: string): string {
  return p.replace(/\/+$/, "").split("/").pop() ?? p;
}

/**
 * Whether the day shows the at-unlock checklist: while locked, and on its
 * own calendar day after unlock until the story is in (the fetches finish
 * in view; a failed one says why).
 */
export function showChecklist(view: DayView, now: number): boolean {
  if (view.locked) return true;
  return view.articles.length === 0 && !!view.auto_fetch && now < Date.parse(view.unlock) + DAY_MS;
}

/** The at-unlock checklist, one line per step, in the order they happen. */
export function checklist(view: DayView, now: number, autoFetch: boolean, notify: string, timeZone?: string): CheckLine[] {
  const out: CheckLine[] = [];
  const e = view.early_code;
  if (e) {
    const what = `create ${e.dir}/`;
    const at = e.at ? hms(e.at, timeZone) : "";
    switch (e.state) {
      case "off":
        out.push({ key: "create", mark: "off", what, when: "", how: "by hand (n), or aoc setup -early-code yes" });
        break;
      case "waiting":
        out.push({ key: "create", mark: "wait", what, when: at, how: "as aoc new: missing files only", skip: true });
        break;
      case "pending": {
        const left = Math.max(0, Math.ceil((Date.parse(e.at ?? "") - now) / 1000));
        out.push({ key: "create", mark: "wait", what, when: at, how: left > 0 ? `creating in ${left} s` : "creating now", skip: true, skipKey: true });
        break;
      }
      case "created": {
        const files = (e.files ?? []).join(", ");
        const repo = e.repo ? ` in ${baseName(e.repo)}` : "";
        const fresh = e.repo_files?.length ? " (new repo)" : "";
        const hand = e.by === "new" ? " · by hand" : "";
        out.push({ key: "create", mark: "done", what, when: at, how: `${files}${repo}${fresh}${hand}`, title: e.repo });
        break;
      }
      case "exists":
        out.push({ key: "create", mark: "done", what, when: at, how: "already there; nothing changed", title: e.repo });
        break;
      case "skipped":
        out.push({ key: "create", mark: "skipped", what, when: at, how: view.code ? "started by hand since" : "n or aoc new starts it" });
        break;
      case "failed":
        out.push({ key: "create", mark: "failed", what, when: at, how: e.error ?? "failed" });
        break;
    }
  }

  const f = view.fetched ?? {};
  const delay = view.auto_fetch ? secs(view.unlock, view.auto_fetch.at) : null;
  if (f.story) {
    out.push({ key: "story", mark: "done", what: "fetch story", when: hms(f.story, timeZone), how: `unlock + ${secs(view.unlock, f.story)} s` });
  } else if (f.story_error) {
    out.push({ key: "story", mark: "failed", what: "fetch story", when: "", how: `${f.story_error}; retried with backoff` });
  } else if (autoFetch) {
    out.push({
      key: "story", mark: "wait", what: "fetch story", when: view.auto_fetch ? hms(view.auto_fetch.at, timeZone) : "",
      how: `unlock + ${delay ?? "a few"} s (your clock's lead + 1 s)`,
    });
  } else {
    out.push({ key: "story", mark: "off", what: "fetch story", when: "", how: "auto-fetch is off: run fetch" });
  }

  if (f.input) {
    out.push({ key: "input", mark: "done", what: "fetch input", when: hms(f.input, timeZone), how: f.story ? `story + ${secs(f.story, f.input)} s` : "" });
  } else if (f.input_error && f.story) {
    out.push({ key: "input", mark: "failed", what: "fetch input", when: "", how: `${f.input_error}; retried with backoff` });
  } else {
    out.push({ key: "input", mark: autoFetch ? "wait" : "off", what: "fetch input", when: "", how: "right after the story (spaced 5 s)" });
  }

  const n = view.samples.length;
  out.push(f.story
    ? { key: "samples", mark: "done", what: "suggest samples", when: "", how: n === 0 ? "none found in the story" : `${n} to confirm` }
    : { key: "samples", mark: autoFetch ? "wait" : "off", what: "suggest samples", when: "", how: "from the story" });

  const ready = !!f.story && (view.input || !!f.input);
  out.push({
    key: "notify", mark: ready ? "done" : notify === "granted" ? "wait" : "off", what: "notify", when: "",
    how: ready ? (notify === "granted" ? "desktop notification" : "ready") : notify === "granted" ? "desktop notification when ready" : "notifications are not allowed here",
  });
  return out;
}

/**
 * The day card's code row: the day's directory and when it was made ("—":
 * no code), by the daemon or by hand (aoc new, n). No time when neither
 * recorded it (made before records, or by aoc setup).
 */
export function codeRow(view: DayView, timeZone?: string): { text: string; title?: string } | null {
  if (!view.code_dir) return null;
  if (!view.code) return { text: "—" };
  const e = view.early_code;
  const title = `${view.repo.replace(/\/+$/, "")}/${view.code_dir}`;
  const hand = e?.by === "new" ? " by hand" : "";
  const when = e?.state === "created" && e.at ? ` · created ${hm(e.at, timeZone)}${hand}` : "";
  return { text: `${view.code_dir}/${when}`, title };
}

/** The day card's fetch row: when the story and the input came in. */
export function fetchedRow(view: DayView, timeZone?: string): { story: string; input: string } {
  const f = view.fetched ?? {};
  const t = (iso?: string, have?: boolean) => iso ? sameDayTime(iso, view.unlock, timeZone) : have ? "cached" : "—";
  return { story: t(f.story, view.articles.length > 0), input: t(f.input, view.input) };
}

/** The banner text for an announced creation ("" when there is none). */
export function earlyBanner(p: EarlyPending | undefined, shownYear: number, now: number): string {
  if (!p) return "";
  const left = Math.max(0, Math.ceil((Date.parse(p.at) - now) / 1000));
  const which = p.year !== shownYear ? ` (${p.year})` : "";
  return `creating ${p.dir}/${which} ${left > 0 ? `in ${left} s` : "now"}`;
}

/** The key that skips an announced creation (the banner's [skip]). */
export const SKIP_KEY = "X";

/**
 * What X skips: the announced creation, while the banner shows it (every
 * view but Settings); null otherwise, so the key does nothing. A day only
 * waiting for its window is not announced: its [skip] is a click.
 */
export function skipTarget(p: EarlyPending | undefined, tab: string): { year: number; day: number } | null {
  if (!p || tab === "settings") return null;
  return { year: p.year, day: p.day };
}
