// The inputs card and drawer, the parts that are plain logic (tested
// without a DOM): names, order, and the lines facts are shown in.
import type { InputAnswer, InputEntry, InputStats, Sample, Section } from "./api";
import { paramsStale, paramsSuffix } from "./sampleparams";

/** The picker's name: label, else owner, else the short hash. */
export function entryName(e: Pick<InputEntry, "label" | "owner" | "short">): string {
  return e.label || e.owner || e.short;
}

/** What kind of entry it is, as the runs list names it. */
export function entryTag(e: Pick<InputEntry, "personal" | "kind" | "index">): string {
  if (e.kind === "sample") return `sample ${e.index ?? "?"}`;
  return e.personal ? "your input" : "input";
}

function rank(e: InputEntry): number {
  if (e.kind === "sample") return 2;
  return e.personal ? 0 : 1;
}

/** The drawer's picker: your input, other inputs, then samples (by number). */
export function pickerOrder(all: InputEntry[]): InputEntry[] {
  return [...all].sort((a, b) => rank(a) - rank(b) || (a.index ?? 0) - (b.index ?? 0) || a.id.localeCompare(b.id));
}

/**
 * The card's rows: your input and the samples. Other (hand-placed) inputs
 * are only in the drawer's picker.
 */
export function cardEntries(all: InputEntry[]): InputEntry[] {
  return pickerOrder(all).filter((e) => e.personal || e.kind === "sample");
}

/** The entry key i opens: your input, else the first one there is. */
export function iTarget(all: InputEntry[]): InputEntry | undefined {
  return pickerOrder(all)[0];
}

export function thousands(n: number): string {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

function range(lo: number, hi: number): string {
  return lo === hi ? String(lo) : `${lo}–${hi}`;
}

/** "120 lines × 260 · 31,320 bytes · final newline: yes" (× 3–260 when lengths differ). */
export function shapeLine(s: Pick<InputStats, "lines" | "min_len" | "max_len" | "bytes" | "final_newline">): string {
  const lines = `${thousands(s.lines)} ${s.lines === 1 ? "line" : "lines"}`;
  return `${lines} × ${range(s.min_len, s.max_len)} · ${thousands(s.bytes)} ${s.bytes === 1 ? "byte" : "bytes"} · final newline: ${s.final_newline ? "yes" : "no"}`;
}

/** A character as shown in the counts: whitespace and invisible ones named. */
export function charLabel(c: string): string {
  switch (c) {
    case " ": return "␠ space";
    case "\t": return "⇥ tab";
    case "\r": return "\\r";
  }
  const cp = c.codePointAt(0) ?? 0;
  if (cp < 0x20 || cp === 0x7f || (cp >= 0x80 && cp < 0xa0) || cp === 0xfeff || cp === 0x200b) {
    return `U+${cp.toString(16).toUpperCase().padStart(4, "0")}`;
  }
  return c;
}

/** A line as the snapshot draws it: a tab is one visible cell, so columns line up with the stats. */
export function displayText(t: string): string {
  return t.replace(/\t/g, "⇥");
}

/**
 * The column (from 0) under the pointer, x pixels into a line's text with
 * cells cellW wide, or null past its end (len characters shown).
 */
export function colAt(x: number, cellW: number, len: number): number | null {
  if (cellW <= 0 || x < 0) return null;
  const c = Math.floor(x / cellW);
  return c < len ? c : null;
}

/** The readout for the cell under the pointer: 1-based line/col and 0-based x,y. */
export function cellReadout(line: number, col: number): string {
  return `line ${line} · col ${col + 1} · x=${col} y=${line - 1}`;
}

/** One section's shape: "3 × 7–8" (lines × length). */
export function sectionShape(s: Pick<Section, "lines" | "min_len" | "max_len">): string {
  return `${s.lines} × ${range(s.min_len, s.max_len)}`;
}

/**
 * Sections in a line, runs of equal shapes folded: "3 sections: 1 × 15,
 * 2× (3 × 7–8)"; the server sends at most 100 of count.
 */
export function sectionsLine(list: Section[], count: number): string {
  const parts: string[] = [];
  for (let i = 0; i < list.length;) {
    const shape = sectionShape(list[i]);
    let j = i + 1;
    while (j < list.length && sectionShape(list[j]) === shape) j++;
    parts.push(j - i === 1 ? shape : `${j - i}× (${shape})`);
    i = j;
  }
  const more = count > list.length ? `, … ${count - list.length} more` : "";
  return `${count} sections: ${parts.join(", ")}${more}`;
}

/** "rare: S at 3,7 · E at 4,2 0,9" (x,y from 0). */
export function rareLine(rare: { char: string; at: [number, number][] }[]): string {
  return rare.map((r) => `${charLabel(r.char)} at ${r.at.map(([x, y]) => `${x},${y}`).join(" ")}`).join(" · ");
}

/** "412 numbers · -17 … 98123 · negatives: yes · up to 5 digits". */
export function numbersLine(n: { count: number; min: string; max: string; negatives: boolean; max_digits: number }): string {
  return `${thousands(n.count)} ${n.count === 1 ? "number" : "numbers"} · ${n.min === n.max ? n.min : `${n.min} … ${n.max}`} · negatives: ${n.negatives ? "yes" : "no"} · up to ${n.max_digits} ${n.max_digits === 1 ? "digit" : "digits"}`;
}

/** An input's answer for a part, compact: "p1 accepted 1234", "p2 –". */
export function answerFact(part: number, a?: InputAnswer): string {
  return a ? `p${part} ${a.provenance} ${a.value}` : `p${part} –`;
}

export type FactTone = "ok" | "bad" | "warn" | "muted";

/** A sample part's facts, compact: tag, text and colour. */
export function sampleFact(s: Pick<Sample, "part" | "expected" | "provenance" | "last" | "params">): { tag: string; text: string; tone: FactTone } {
  const params = paramsSuffix(s.params);
  if (s.provenance === "suggested") return { tag: "??", text: `p${s.part} suggested ${s.expected}${params}`, tone: "warn" };
  if (!s.last) return { tag: "--", text: `p${s.part} expects ${s.expected}${params}`, tone: "muted" };
  if (paramsStale(s)) return { tag: "◷", text: `p${s.part} expects ${s.expected}${params} · not run with these params`, tone: "muted" };
  const pass = s.last.verdict === "correct";
  return { tag: pass ? "pass" : "fail", text: `p${s.part} expects ${s.expected}${params}${pass ? "" : ` · got ${s.last.answer ?? s.last.reason ?? "–"}`}`, tone: pass ? "ok" : "bad" };
}

/** Where [more] continues, or null when the snapshot reached the end. */
export function nextFrom(from: number, shown: number, total: number): number | null {
  const n = from + shown;
  return n < total ? n : null;
}
