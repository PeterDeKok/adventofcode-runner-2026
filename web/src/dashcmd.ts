// Dashboard-only commands: navigation and view actions handled by the page,
// never sent to the CLI. They are tried before a line goes to the service.

import type { Completion, YearRef } from "./api";

export type DashAction =
  | { kind: "goto"; year?: number; day?: number; part?: number }
  | { kind: "view"; tab: "mine" | "team" | "settings" }
  | { kind: "solution"; name: string }
  | { kind: "overview" } | { kind: "keys" } | { kind: "unlock" }
  | { kind: "public"; on?: boolean } // public mode (13); no on: switch it
  | { kind: "stale"; older?: boolean; all?: boolean }; // the stale re-bench's dialog (aoc bench -stale; all: [a] preselected, -all)

export interface DashCtx {
  years: YearRef[]; // the years the dashboard knows, with their day counts
  year: number;     // the year shown
  solutions: string[];
  day?: number;     // the day view's day (absent: another view); day commands (profile) need it
  cli?: string[];   // the CLI's command names (for prefixes; absent: not loaded yet)
}

/** The day view's command bar entry for profile (the CLI's own `profile DAY …` completes too). */
export const profileCommand: Completion = {
  text: "profile ",
  help: "this day: profile the part shown (profile 1, profile 2: that part): where its time goes, solve in a loop with pprof; not a benchmark",
  complete: true,
};

/**
 * `profile [part]` in the day view, as the CLI line it stands for: the
 * day shown, the part given (1, 2, p2, part 2) else the part shown, the
 * solution selected. null: not that form (the CLI's own `profile DAY
 * -p P …`, which runs as typed), or not in a day view.
 */
export function profileLine(line: string, ctx: Pick<DashCtx, "day">, part: number, solution: string): string | null {
  const ws = words(line);
  if (ws[0] !== "profile" || !ctx.day) return null;
  const rest = ws.slice(1).join(" ");
  const m = /^(?:(?:part |p)?([12]))?$/.exec(rest);
  if (!m) return null;
  return `profile ${ctx.day} -p ${m[1] ?? part}${solution && solution !== "main" ? ` -s ${solution}` : ""}`;
}

export const dashCommands: Completion[] = [
  { text: "goto ", help: "dashboard: go to a year, day or part (goto y2015d1p2, goto 5, go to year 2015 day 1)" },
  { text: "year ", help: "dashboard: show another year" },
  { text: "day ", help: "dashboard: go to a day" },
  { text: "part ", help: "dashboard: select part 1 or 2" },
  { text: "view ", help: "dashboard: mine, team or settings" },
  { text: "solution ", help: "dashboard: select one of the day's solutions" },
  { text: "overview ", help: "dashboard: show or hide the year overview", complete: true },
  { text: "keys ", help: "dashboard: the keyboard shortcuts", complete: true },
  { text: "unlock ", help: "dashboard: unlock the session cookie (asks your SSH agent)", complete: true },
  { text: "stale ", help: "dashboard: re-bench the parts whose benchmark went stale only because shared code changed, or bench every solved part that is not current (opens the dialog; stale all: [a] preselected; stale older: benchmarks of an older method too)", complete: true },
  { text: "public ", help: "dashboard: public mode on or off: fakes for answers, input, timings, names (for screenshots; this browser)", complete: true },
];

const words = (line: string) => line.trim().toLowerCase().split(/\s+/).filter(Boolean);

/** Reads a goto target: y2015d1p2 (any of the three), or year/day/part
 * words with numbers, or bare numbers (a four-digit year, then day, part). */
function target(ws: string[]): { year?: number; day?: number; part?: number } | null {
  const t: { year?: number; day?: number; part?: number } = {};
  const compact = /^(?:y(\d{4}))?(?:d(\d{1,2}))?(?:p([12]))?$/;
  for (let i = 0; i < ws.length; i++) {
    const w = ws[i];
    const c = compact.exec(w);
    if (c && (c[1] || c[2] || c[3])) {
      if (c[1]) t.year = Number(c[1]);
      if (c[2]) t.day = Number(c[2]);
      if (c[3]) t.part = Number(c[3]);
      continue;
    }
    if ((w === "year" || w === "day" || w === "part") && /^\d+$/.test(ws[i + 1] ?? "")) {
      t[w] = Number(ws[++i]);
      continue;
    }
    if (/^\d{4}$/.test(w) && t.year === undefined) { t.year = Number(w); continue; }
    if (/^\d{1,2}$/.test(w)) {
      if (t.day === undefined) { t.day = Number(w); continue; }
      if (t.part === undefined) { t.part = Number(w); continue; }
    }
    if (/^\d+\/\d+$/.test(w)) { const [y, d] = w.split("/").map(Number); t.year = y; t.day = d; continue; }
    return null;
  }
  return t.year || t.day || t.part ? t : null;
}

/** The dashboard action a line asks for, or null for a CLI command. */
export function parseDash(line: string, ctx: DashCtx): DashAction | { error: string } | null {
  let ws = words(line);
  if (ws.length === 0) return null;
  if (ws[0] === "go" && ws[1] === "to") ws = ["goto", ...ws.slice(2)];
  else if (ws[0] === "go") ws = ["goto", ...ws.slice(1)];
  const [cmd, ...rest] = ws;
  switch (cmd) {
    case "goto": case "year": case "day": case "part": {
      const t = target(cmd === "goto" ? rest : [cmd, ...rest]);
      if (!t) return { error: `${cmd}: say where, e.g. goto y2015d1p2, goto 5, go to year 2015 day 1 part 2` };
      if (t.year !== undefined && !ctx.years.some((y) => y.year === t.year)) return { error: `no event in ${t.year}` };
      const days = ctx.years.find((y) => y.year === (t.year ?? ctx.year))?.days ?? 25;
      if (t.day !== undefined && (t.day < 1 || t.day > days)) return { error: `${t.year ?? ctx.year} has days 1 to ${days}` };
      if (t.part !== undefined && t.part !== 1 && t.part !== 2) return { error: "part 1 or 2" };
      return { kind: "goto", ...t };
    }
    case "view":
      if (rest[0] === "mine" || rest[0] === "team" || rest[0] === "settings") return { kind: "view", tab: rest[0] };
      return { error: "view mine, view team or view settings" };
    case "solution":
      if (rest.length === 1 && ctx.solutions.includes(rest[0])) return { kind: "solution", name: rest[0] };
      return { error: `solution: one of ${ctx.solutions.join(", ")}` };
    case "overview": return rest.length ? null : { kind: "overview" };
    case "keys": return rest.length ? null : { kind: "keys" };
    case "unlock": return rest.length ? null : { kind: "unlock" };
    case "stale": {
      if (rest.length === 0) return { kind: "stale" };
      const words = new Set(rest);
      if (words.size === rest.length && rest.every((w) => w === "older" || w === "all")) {
        return { kind: "stale", ...(words.has("older") ? { older: true } : {}), ...(words.has("all") ? { all: true } : {}) };
      }
      return { error: "stale, stale all, or stale older" };
    }
    case "bench": // the CLI's bench -stale, as the dashboard's dialog (a dry run lists it in the CLI's words)
      if ((rest[0] === "stale" || rest[0] === "-stale") && !rest.includes("-dry-run")) {
        const ws = rest.slice(1);
        return { kind: "stale", older: ws.some((w) => w === "older" || w === "-older"), ...(ws.some((w) => w === "all" || w === "-all") ? { all: true } : {}) };
      }
      return null;
    case "public":
      if (rest.length === 0) return { kind: "public" };
      if (rest.length === 1 && (rest[0] === "on" || rest[0] === "off")) return { kind: "public", on: rest[0] === "on" };
      return { error: "public on or public off" };
  }
  return null;
}

/** Completions for dashboard commands, the verbose goto step by step. */
export function completeDash(line: string, ctx: DashCtx): Completion[] {
  const trailing = line.endsWith(" ") || line === "";
  const ws = words(line);
  const word = trailing ? "" : (ws.pop() ?? "");
  const head = ws.join(" ");
  const pre = head ? head + " " : "";
  const out: Completion[] = [];
  // complete: the line runs as it is (a goto step word still wants its number).
  const offer = (text: string, help = "", complete = true) => { if (text.startsWith(word)) out.push({ text: pre + text + " ", help, complete }); };
  if (ws.length === 0) {
    for (const c of dashCommands) if (c.text.startsWith(word)) out.push(c);
    if ("go to ".startsWith(word) && word) out.push({ text: "go to ", help: "dashboard: go to year Y day D part P" });
    if (ctx.day && profileCommand.text.startsWith(word)) out.push(profileCommand);
    return out;
  }
  if (ws[0] === "profile" && ws.length === 1 && ctx.day) {
    offer("1", `profile day ${ctx.day} part 1`);
    offer("2", `profile day ${ctx.day} part 2`);
    return out;
  }
  // go to year Y day D part P (also after goto, year, day)
  const verbose = head === "go to" || head.startsWith("go to ") || head === "goto" || head.startsWith("goto ");
  if (verbose || ws[0] === "year" || ws[0] === "day" || ws[0] === "part") {
    const last = ws[ws.length - 1];
    const has = (k: string) => ws.includes(k);
    const yearGiven = ws[ws.indexOf("year") + 1];
    const year = has("year") && /^\d{4}$/.test(yearGiven ?? "") ? Number(yearGiven) : ctx.year;
    const days = ctx.years.find((y) => y.year === year)?.days ?? 25;
    if (last === "year") for (const y of [...ctx.years].reverse()) offer(String(y.year), y.stars ? `${y.stars}★` : "");
    else if (last === "day") for (let d = 1; d <= days; d++) offer(String(d), `${year} day ${d}`);
    else if (last === "part") { offer("1"); offer("2"); }
    else if (verbose) {
      if (!has("year")) offer("year", "then the year", false);
      if (!has("day")) offer("day", "then the day", false);
      if (!has("part")) offer("part", "then 1 or 2", false);
    }
    return out;
  }
  if (ws[0] === "view" && ws.length === 1) for (const t of ["mine", "team", "settings"]) offer(t);
  if (ws[0] === "solution" && ws.length === 1) for (const s of ctx.solutions) offer(s);
  if (ws[0] === "stale" && ws.length === 1) { offer("all", "every solved part that is not current: [a] preselected"); offer("older", "benchmarks of an older method (°) too"); }
  if (ws[0] === "public" && ws.length === 1) { offer("on", "fakes for private data"); offer("off", "everything as it is"); }
  return out;
}

/** A command-bar line's scope: "aoc …" only the CLI, "dashboard …" only the
 * dashboard's commands, else both. rest is the line without the prefix. */
export function scope(line: string): { only: "aoc" | "dashboard" | null; prefix: string; rest: string } {
  const m = /^\s*(aoc|dashboard)\s+/.exec(line);
  if (!m) return { only: null, prefix: "", rest: line };
  return { only: m[1] as "aoc" | "dashboard", prefix: m[1] + " ", rest: line.slice(m[0].length) };
}

/** The two prefixes, offered for the first word. */
export const scopePrefixes: Completion[] = [
  { text: "aoc ", help: "only the aoc CLI's commands (the same as in a terminal)" },
  { text: "dashboard ", help: "only the dashboard's own commands (goto, view, …)" },
];

/**
 * The line with its first word in full when it is a unique prefix and the
 * command it names is the dashboard's (`ov` is overview, `prof 2` in the
 * day view is profile 2): the same rule as the CLI's prefixes, over every
 * first word the bar knows, the dashboard's and the CLI's. An ambiguous
 * prefix with a dashboard command among its matches is an error listing
 * them. Everything else is left as typed: the CLI resolves (and refuses)
 * its own prefixes. only: the line's scope (scope()).
 */
export function expandPrefix(line: string, ctx: DashCtx, only: "aoc" | "dashboard" | null = null): string | { error: string } {
  if (only === "aoc") return line;
  const m = /^(\s*)(\S+)(.*)$/s.exec(line);
  if (!m) return line;
  const w = m[2].toLowerCase();
  const dash = new Set(dashCommands.map((c) => c.text.trim()));
  if (ctx.day) dash.add("profile");
  // Without the CLI's names a dashboard prefix could hide a CLI command: no expansion.
  if (only === null && !ctx.cli) return line;
  const cli = only === "dashboard" ? [] : ctx.cli ?? [];
  if (dash.has(w) || w === "go" || cli.includes(w)) return line;
  const matches = [...new Set([...dash, ...cli])].filter((n) => n.startsWith(w)).sort();
  if (!matches.some((n) => dash.has(n))) return line;
  if (matches.length > 1) return { error: `"${m[2]}" is ambiguous: ${matches.join(", ")}` };
  return m[1] + matches[0] + m[3];
}
