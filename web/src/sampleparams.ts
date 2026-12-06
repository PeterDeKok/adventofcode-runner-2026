// Sample params: the constants an example uses in place of the real
// puzzle's ("after 6 steps"), per sample part (answers.toml [p1.params]),
// passed to that part's runs as AOC_PARAM_<NAME>. The rules mirror
// internal/inputs params.go; the server checks them again.
import type { Run, Sample } from "./api";

export type Params = Record<string, string>;

export const MAX_PARAMS = 16;
export const MAX_NAME = 32;
export const MAX_VALUE_BYTES = 256;
const NAME = /^[a-z][a-z0-9_]*$/;

const sortedKeys = (p?: Params) => Object.keys(p ?? {}).sort();

/** Params as shown next to a sample or run: "size=11,7 steps=6", sorted by name ("" none). */
export function paramsText(p?: Params): string {
  return sortedKeys(p).map((k) => `${k}=${p![k]}`).join(" ");
}

/** The editor's text for params: one "name = value" per line, sorted. */
export function formatParams(p?: Params): string {
  return sortedKeys(p).map((k) => `${k} = ${p![k]}`).join("\n");
}

/** Whether two parts' params are the same (absent and empty are). */
export function sameParams(a?: Params, b?: Params): boolean {
  const ka = sortedKeys(a), kb = sortedKeys(b);
  return ka.length === kb.length && ka.every((k, i) => k === kb[i] && a![k] === b![k]);
}

/**
 * Parses the editor's text: one "name = value" per line (blank lines
 * skipped; spaces around the name and value trimmed; the value may hold
 * "="). error says what breaks the rules, with the line, else params.
 */
export function parseParams(text: string): { params: Params; error?: string } {
  const params: Params = {};
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line) continue;
    const at = `line ${i + 1}`;
    const eq = line.indexOf("=");
    if (eq < 0) return { params, error: `${at}: want name = value` };
    const name = line.slice(0, eq).trim(), value = line.slice(eq + 1).trim();
    if (name.length > MAX_NAME) return { params, error: `${at}: the name is longer than ${MAX_NAME} characters` };
    if (!NAME.test(name)) return { params, error: `${at}: a name is a lowercase letter, then lowercase letters, digits or _` };
    if (name in params) return { params, error: `${at}: ${name} is given twice` };
    if (value.includes("\0")) return { params, error: `${at}: the value holds a NUL character` };
    if (new TextEncoder().encode(value).length > MAX_VALUE_BYTES) return { params, error: `${at}: the value is longer than ${MAX_VALUE_BYTES} bytes` };
    params[name] = value;
  }
  if (Object.keys(params).length > MAX_PARAMS) return { params, error: `at most ${MAX_PARAMS} params per part` };
  return { params };
}

/** Whether a sample's latest run ran with other params than the part has now (stale, as when the code changed). */
export function paramsStale(s: Pick<Sample, "params" | "last">): boolean {
  return !!s.last && !sameParams(s.params, s.last.params);
}

/** Whether a run counts for the sample's params as they are now. */
export const runHasParams = (s: Pick<Sample, "params">, r: Pick<Run, "params">) => sameParams(s.params, r.params);

/** " · steps=6" after a sample's answer ("" none). */
export function paramsSuffix(p?: Params): string {
  const t = paramsText(p);
  return t ? ` · ${t}` : "";
}
