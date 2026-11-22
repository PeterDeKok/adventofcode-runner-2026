// Pure helpers for the Settings view, kept apart so they can be tested.
import type { Setting } from "./api";

/** Rows in display order: a heading before each new section. */
export type Row = { heading: string } | { field: Setting };

export function rows(fields: Setting[]): Row[] {
  const out: Row[] = [];
  let section = "";
  for (const f of fields) {
    if (f.section !== section) { section = f.section; out.push({ heading: section }); }
    out.push({ field: f });
  }
  return out;
}

/** The next selectable row from i in direction d (headings are skipped). */
export function move(rs: Row[], i: number, d: number): number {
  for (let n = 0, j = i; n < rs.length; n++) {
    j = (j + d + rs.length) % rs.length;
    if ("field" in rs[j]) return j;
  }
  return i;
}

/** The value a field shows with the draft applied. */
export function shown(f: Setting, draft: Record<string, string>): string {
  if (!(f.key in draft)) return f.display || "-";
  const v = draft[f.key];
  if (f.kind === "secret") return v ? `new, ${v.length} characters` : f.display;
  return f.options?.find((o) => o.Value === v)?.Label ?? (v || "-");
}

/** Only real changes are sent: a value equal to the saved one is dropped. */
export function changes(fields: Setting[], draft: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const f of fields) {
    if (!(f.key in draft) || f.cliOnly) continue;
    const v = draft[f.key];
    if (f.kind === "secret" ? v !== "" : v !== f.value) out[f.key] = v;
  }
  return out;
}
