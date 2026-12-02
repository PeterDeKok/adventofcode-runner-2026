// Formatting helpers shared by the views.

export function duration(ns?: number | null): string {
  if (ns == null) return "–";
  // Solve times (aoc's timing harness) are this small.
  if (ns < 1e3) return `${Math.round(ns)} ns`;
  if (ns < 1e4) return `${(ns / 1e3).toFixed(1)} µs`;
  const ms = ns / 1e6;
  if (ms < 1) return `${(ns / 1e3).toFixed(0)} µs`;
  if (ms < 10) return `${ms.toFixed(1)} ms`;
  if (ms < 1000) return `${ms.toFixed(0)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)} s`;
  return `${Math.floor(ms / 60_000)}m ${Math.round((ms % 60_000) / 1000)}s`;
}

/**
 * A run's runtime as shown: the solve time when aoc's timing harness
 * measured it (solve: true), else the process's wall time.
 */
export function runtime(m: { wall_ns?: number; solve_ns?: number }): { ns?: number; solve: boolean } {
  return m.solve_ns != null ? { ns: m.solve_ns, solve: true } : { ns: m.wall_ns, solve: false };
}

/** The tooltip of a solve time. */
export const SOLVE_TITLE = "the solve call alone, timed by aoc's harness (aoc.toml timing = \"harness\"), not the process start-up";

export function bytes(b?: number | null): string {
  if (b == null) return "–";
  if (b < 1 << 20) return `${(b / 1024).toFixed(0)} KB`;
  if (b < 1 << 30) return `${(b / (1 << 20)).toFixed(1)} MB`;
  return `${(b / (1 << 30)).toFixed(2)} GB`;
}

/** What a run printed, per stream: "stdout 3 B · stderr 1.5 MiB · build 12 KiB" (Go: runs.HumanBytes). */
export function printedLine(p: { out?: number; err?: number; build?: number }): string {
  const human = (n: number) => {
    if (n < 1024) return `${n} B`;
    let f = n, unit = "B";
    for (const u of ["KiB", "MiB", "GiB", "TiB"]) { if (f < 1024) break; f /= 1024; unit = u; }
    return `${f >= 100 ? f.toFixed(0) : f.toFixed(1).replace(/\.0$/, "")} ${unit}`;
  };
  return ([["stdout", p.out], ["stderr", p.err], ["build", p.build]] as const)
    .filter(([, n]) => (n ?? 0) > 0).map(([k, n]) => `${k} ${human(n!)}`).join(" · ");
}

export function cpu(user?: number, sys?: number): string {
  if (user == null || sys == null) return "–";
  return duration(user + sys);
}

/** hh:mm:ss, or "Nd hh:mm:ss" beyond a day. */
export function countdown(ms: number): string {
  if (ms <= 0) return "00:00:00";
  const s = Math.floor(ms / 1000);
  const d = Math.floor(s / 86400);
  const pad = (n: number) => String(n).padStart(2, "0");
  const hms = `${pad(Math.floor((s % 86400) / 3600))}:${pad(Math.floor((s % 3600) / 60))}:${pad(s % 60)}`;
  return d > 0 ? `${d}d ${hms}` : hms;
}

/** A short elapsed time: "7s", "3m 04s", "1h 02m". */
export function elapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${pad2(s % 60)}s`;
  return `${Math.floor(s / 3600)}h ${pad2(Math.floor((s % 3600) / 60))}m`;
}

export function pad2(n: number): string { return String(n).padStart(2, "0"); }

export function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
}

/**
 * The zone's short name ("CET", "EST", "IST"). Intl gives an abbreviation
 * only where the locale knows one (en-US says "GMT+1" for Central Europe),
 * so a few English locales are tried before settling for the GMT offset.
 */
export function zoneAbbr(d: Date, timeZone?: string): string {
  let fallback = "";
  for (const loc of [undefined, "en-GB", "en-US", "en-IN", "en-AU"]) {
    const name = new Intl.DateTimeFormat(loc, { timeZone, timeZoneName: "short" })
      .formatToParts(d).find((p) => p.type === "timeZoneName")?.value ?? "";
    if (name && !/^(GMT|UTC)([+-−]|$)/.test(name)) return name;
    fallback ||= name;
  }
  return fallback;
}

/** "Mon Dec 7 · 00:00 EST · 06:00 CET" (timeZone: the local zone, for tests) */
export function unlockText(iso: string, timeZone?: string): string {
  const d = new Date(iso);
  const est = new Intl.DateTimeFormat("en-US", {
    timeZone: "America/New_York", weekday: "short", month: "short", day: "numeric",
    hour: "2-digit", minute: "2-digit", hour12: false, timeZoneName: "short",
  }).formatToParts(d);
  const get = (t: string) => est.find((p) => p.type === t)?.value ?? "";
  const local = new Intl.DateTimeFormat([], { timeZone, hour: "2-digit", minute: "2-digit", hour12: false }).format(d);
  return `${get("weekday")} ${get("month")} ${get("day")} · ${get("hour")}:${get("minute")} ${get("timeZoneName")} · ${local} ${zoneAbbr(d, timeZone)}`;
}

/** Shell-quote one argument for a command line the CLI parser will split. */
export function quote(s: string): string {
  return /^[A-Za-z0-9_./:=+-]+$/.test(s) ? s : `'${s.replaceAll("'", `'\\''`)}'`;
}
