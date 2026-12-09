// ANSI text for display: colours and text attributes (SGR) become styled
// segments; every other escape sequence is dropped (cursor moves, clears:
// the terminal replay handles those). A carriage return that is not part of
// a line end starts the line over, so progress lines show their last state.

export interface Style {
  fg?: string; bg?: string; bold?: boolean; dim?: boolean; italic?: boolean; underline?: boolean;
}
export interface Segment { text: string; style: Style }

const base16 = [
  "#3b3f51", "#e06c75", "#98c379", "#e5c07b", "#61afef", "#c678dd", "#56b6c2", "#c8ccd4",
  "#5c6370", "#ff7b86", "#b5e890", "#ffd68a", "#7cc4ff", "#de96f0", "#7fd6e0", "#ffffff",
];

/** The colour of a 256-colour palette index. */
export function color256(n: number): string {
  if (n < 16) return base16[n];
  if (n < 232) {
    const v = [0, 95, 135, 175, 215, 255];
    const i = n - 16;
    return `rgb(${v[Math.floor(i / 36)]},${v[Math.floor(i / 6) % 6]},${v[i % 6]})`;
  }
  const g = 8 + (n - 232) * 10;
  return `rgb(${g},${g},${g})`;
}

function applySGR(st: Style, params: number[]): Style {
  const s = { ...st };
  if (params.length === 0) params = [0];
  for (let i = 0; i < params.length; i++) {
    const p = params[i];
    if (p === 0) { for (const k of Object.keys(s)) delete (s as Record<string, unknown>)[k]; }
    else if (p === 1) s.bold = true;
    else if (p === 2) s.dim = true;
    else if (p === 3) s.italic = true;
    else if (p === 4) s.underline = true;
    else if (p === 22) { s.bold = false; s.dim = false; }
    else if (p === 23) s.italic = false;
    else if (p === 24) s.underline = false;
    else if (p >= 30 && p <= 37) s.fg = base16[p - 30];
    else if (p >= 90 && p <= 97) s.fg = base16[p - 90 + 8];
    else if (p === 39) delete s.fg;
    else if (p >= 40 && p <= 47) s.bg = base16[p - 40];
    else if (p >= 100 && p <= 107) s.bg = base16[p - 100 + 8];
    else if (p === 49) delete s.bg;
    else if ((p === 38 || p === 48) && params[i + 1] === 5 && i + 2 < params.length) {
      const c = color256(params[i + 2]);
      if (p === 38) s.fg = c; else s.bg = c;
      i += 2;
    } else if ((p === 38 || p === 48) && params[i + 1] === 2 && i + 4 < params.length) {
      const c = `rgb(${params[i + 2]},${params[i + 3]},${params[i + 4]})`;
      if (p === 38) s.fg = c; else s.bg = c;
      i += 4;
    }
  }
  return s;
}

// eslint-disable-next-line no-control-regex
const escRe = /\x1b(?:\[([0-9;?]*)([@-~])|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

/** Splits ANSI text into styled segments; start carries a style over. */
export function parseAnsi(text: string, start: Style = {}): { segments: Segment[]; style: Style } {
  const segments: Segment[] = [];
  let style = start;
  let line: Segment[] = []; // the current line, so \r can start it over
  const push = (t: string) => {
    // A lone \r (not before \n) starts the line over.
    const parts = t.split(/\r(?!\n)/);
    parts.forEach((part, i) => {
      if (i > 0) line = [];
      if (!part) return;
      const nl = part.lastIndexOf("\n");
      if (nl >= 0) {
        line.push({ text: part.slice(0, nl + 1), style });
        segments.push(...line);
        line = [];
        if (nl + 1 < part.length) line.push({ text: part.slice(nl + 1), style });
      } else {
        line.push({ text: part, style });
      }
    });
  };
  let last = 0;
  for (const m of text.matchAll(escRe)) {
    push(text.slice(last, m.index));
    last = (m.index ?? 0) + m[0].length;
    if (m[2] === "m") style = applySGR(style, (m[1] ?? "").split(";").filter((x) => x !== "").map(Number));
  }
  push(text.slice(last));
  segments.push(...line);
  // Merge neighbours with the same style.
  const out: Segment[] = [];
  for (const s of segments) {
    const prev = out[out.length - 1];
    if (prev && JSON.stringify(prev.style) === JSON.stringify(s.style)) prev.text += s.text;
    else out.push({ ...s });
  }
  return { segments: out.map((s) => ({ ...s, text: s.text.replace(/\r\n/g, "\n") })), style };
}

/** The style after text that starts in start: parseAnsi's style without the segments (cheap per line). */
export function endStyle(text: string, start: Style = {}): Style {
  let style = start;
  for (const m of text.matchAll(escRe)) {
    if (m[2] === "m") style = applySGR(style, (m[1] ?? "").split(";").filter((x) => x !== "").map(Number));
  }
  return style;
}

/** A structured log line: a JSON object with the usual keys. */
export interface LogLine { level: string; msg: string; time?: string; fields: [string, string][]; raw: string }

const levelKeys = ["level", "lvl", "severity", "loglevel"];
const msgKeys = ["msg", "message", "event"];
const timeKeys = ["time", "ts", "timestamp", "@timestamp", "t"];

/** Parses one line as a structured log record (null when it is not one). */
export function parseLogLine(line: string): LogLine | null {
  const t = line.trim();
  if (!t.startsWith("{") || !t.endsWith("}")) return null;
  let o: unknown;
  try { o = JSON.parse(t); } catch { return null; }
  if (!o || typeof o !== "object" || Array.isArray(o)) return null;
  const rec = o as Record<string, unknown>;
  if (Object.keys(rec).every((k) => k.startsWith("aoc_"))) return null; // aoc's own lines ({"aoc_timing_ns": N})
  const pick = (keys: string[]) => {
    for (const k of keys) if (k in rec) { const v = rec[k]; delete rec[k]; return typeof v === "string" ? v : JSON.stringify(v); }
    return undefined;
  };
  const level = (pick(levelKeys) ?? "").toLowerCase();
  const msg = pick(msgKeys) ?? "";
  const time = pick(timeKeys);
  const fields = Object.entries(rec).map(([k, v]): [string, string] => [k, typeof v === "string" ? v : JSON.stringify(v)]);
  return { level, msg, time, fields, raw: t };
}
