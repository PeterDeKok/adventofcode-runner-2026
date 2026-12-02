// Dashboard errors, explained: the text block the crash screen shows and
// copies, and the report of it to the daemon's log (POST /api/client-error,
// internal/server/clienterror.go). No app state, no hooks: this runs when
// the app itself is what broke.
import { sessionToken } from "./api";

/** render: a component threw (the crash screen); error / rejection: outside render. */
export type CrashKind = "render" | "error" | "rejection";

export interface Crash {
  kind: CrashKind;
  message: string;
  stack?: string;
  componentStack?: string;
  /** The section whose boundary caught it (absent: the whole dashboard). */
  section?: string;
}

export interface CrashEnv { version: string; time: Date; path: string; userAgent: string }

/** The server's cap on a report (maxClientError); the text stays under it. */
export const MAX_REPORT_BYTES = 16 * 1024;
const MAX_MESSAGE = 2000;
const MAX_STACK = 6000;

/** An error's message and stack, whatever was thrown. */
export function errorParts(e: unknown): { message: string; stack?: string } {
  try {
    if (e instanceof Error) {
      const name = e.name && e.name !== "Error" ? `${e.name}: ` : "";
      return { message: name + (e.message || "(no message)"), stack: typeof e.stack === "string" ? e.stack : undefined };
    }
    if (typeof e === "string") return { message: e };
    if (e === undefined || e === null) return { message: String(e) };
    let s: string | undefined;
    try { s = JSON.stringify(e); } catch { /* cyclic: String below */ }
    return { message: s ?? String(e) };
  } catch {
    return { message: "(an error that cannot be described)" };
  }
}

function clip(s: string, n: number): string {
  return s.length <= n ? s : `${s.slice(0, n)}\n… (${s.length - n} more characters)`;
}

/** Cuts s to at most max UTF-8 bytes (whole characters). */
export function clipBytes(s: string, max: number): string {
  const enc = new TextEncoder();
  if (enc.encode(s).length <= max) return s;
  const tail = "\n… (cut)";
  const room = max - enc.encode(tail).length;
  let lo = 0, hi = s.length;
  while (lo < hi) { // the longest prefix that fits with the tail
    const mid = Math.ceil((lo + hi) / 2);
    if (enc.encode(s.slice(0, mid)).length <= room) lo = mid; else hi = mid - 1;
  }
  let cut = s.slice(0, lo);
  if (/[\uD800-\uDBFF]$/.test(cut)) cut = cut.slice(0, -1); // no half surrogate pair
  return cut + tail;
}

/** The report: what the crash screen shows under [copy] and the daemon logs. */
export function buildReport(c: Crash, env: CrashEnv): string {
  const lines = [
    `aoc dashboard error (${c.kind})`,
    `version: ${env.version}`,
    `time:    ${isNaN(env.time.getTime()) ? "unknown" : env.time.toISOString()}`,
    `path:    ${env.path}`,
    `agent:   ${env.userAgent}`,
  ];
  if (c.section) lines.push(`section: ${c.section}`);
  lines.push(`message: ${clip(c.message, MAX_MESSAGE)}`);
  const cs = c.componentStack?.replace(/^\n+/, "").trimEnd();
  if (cs) lines.push("", "component stack:", clip(cs, MAX_STACK));
  const js = c.stack?.trimEnd();
  if (js) lines.push("", "js stack:", clip(js, MAX_STACK));
  return clipBytes(lines.join("\n"), MAX_REPORT_BYTES);
}

/** The aoc version the server put in the page (none under `npm run dev`). */
export function pageVersion(): string {
  try {
    return document.querySelector('meta[name="aoc-version"]')?.getAttribute("content") || "unknown";
  } catch {
    return "unknown";
  }
}

/** This page's environment, now. The path leaves out the hash (the dev server's token). */
export function crashEnv(): CrashEnv {
  const g = globalThis as { location?: Location; navigator?: Navigator };
  return {
    version: pageVersion(),
    time: new Date(),
    path: g.location ? g.location.pathname + g.location.search : "?",
    userAgent: g.navigator?.userAgent ?? "?",
  };
}

/** Sends a report to the daemon's log; resolves whether it was logged. Never throws. */
export async function sendReport(kind: CrashKind, text: string): Promise<boolean> {
  try {
    const res = await fetch("/api/client-error", {
      method: "POST",
      headers: { "X-AOC-Token": sessionToken(), "Content-Type": "application/json" },
      body: JSON.stringify({ kind, text }),
      keepalive: true, // a [reload] right after still delivers it
    });
    return res.ok;
  } catch {
    return false;
  }
}

/**
 * A reporter for one page: each distinct error once, at most max in all, so
 * an error in a loop sends one report (the daemon also rate-limits). sent
 * is null for a report it did not send.
 */
export function makeReporter(send: (kind: CrashKind, text: string) => Promise<boolean>, env: () => CrashEnv, max = 10) {
  const seen = new Set<string>();
  return (c: Crash): { text: string; sent: Promise<boolean> | null } => {
    const key = `${c.kind}\n${c.section ?? ""}\n${c.message}\n${(c.stack ?? "").split("\n", 3).join("\n")}`;
    const text = buildReport(c, env());
    if (seen.has(key) || seen.size >= max) return { text, sent: null };
    seen.add(key);
    return { text, sent: send(c.kind, text) };
  };
}

/** The page's reporter. */
export const report = makeReporter(sendReport, crashEnv);

// Errors that are not errors: the browser's own notice that a ResizeObserver
// callback took more than a frame.
const BENIGN = /ResizeObserver loop/;

/**
 * Reports uncaught errors and unhandled rejections outside render. They do
 * not replace the page: most leave it working (a failed fetch, a handler
 * that threw once), and the crash screen is for a render that cannot go on.
 */
export function installErrorReporting(w: Window): void {
  w.addEventListener("error", (ev: ErrorEvent) => {
    const p = ev.error !== undefined && ev.error !== null ? errorParts(ev.error) : { message: ev.message || "(no message)" };
    if (BENIGN.test(p.message)) return;
    const where = ev.filename ? `\n    at ${ev.filename}:${ev.lineno}:${ev.colno}` : "";
    report({ kind: "error", message: p.message, stack: p.stack ?? (where ? where.trimStart() : undefined) });
  });
  w.addEventListener("unhandledrejection", (ev: PromiseRejectionEvent) => {
    const p = errorParts(ev.reason);
    report({ kind: "rejection", message: p.message, stack: p.stack });
  });
}

/** Copies text; resolves whether it worked (the clipboard API, else a selection). */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch { /* fall back */ }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}

/**
 * The last resort when even the crash screen failed (React's uncaught
 * error): plain DOM text in the root, no React.
 */
export function plainCrash(root: HTMLElement, text: string): void {
  try {
    root.textContent = "";
    const h = document.createElement("h1");
    h.textContent = "The dashboard crashed";
    const pre = document.createElement("pre");
    pre.textContent = text;
    pre.style.cssText = "white-space:pre-wrap;overflow:auto;max-height:70vh";
    const p = document.createElement("p");
    p.textContent = "Reload the page to try again. The report below was also sent to the daemon's log (journalctl --user -u aoc-daemon).";
    root.style.cssText = "padding:20px;color:#cccccc;font-family:monospace";
    root.append(h, p, pre);
  } catch { /* nothing left to do */ }
}
