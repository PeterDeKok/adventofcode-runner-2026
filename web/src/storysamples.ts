// Samples where you read them: which of the story's example blocks became
// a sample, where its expected answer is in the text, and what the badge on
// the block says (handoff item 11, sample confirm). The server suggests a
// sample from a block's text (internal/puzzle Samples: the block's text with
// a final newline), so a sample is found again by that text: no extra field
// is needed. An edited sample has new text, so it is found by the text it
// was first made from (Sample.original), and stays where it was. Pure functions of the story's blocks and emphasized answers, in
// page order, and the day's samples and runs.
import type { Run, Sample } from "./api";
import { paramsStale, paramsSuffix, runHasParams } from "./sampleparams";
import { counted } from "./verdict";

/**
 * The story in page order: example blocks (<pre>), emphasized answers
 * (<code><em>) and other inline code, per article (part - 1). Inline code
 * carries its group: the list item or paragraph it is in, so an inline
 * sample's answer is looked for in its own sentence.
 */
export type Token = { kind: "block" | "em" | "code"; article: number; text: string; group?: number };

/** A sample's part, as one key: its entry and part. */
export const sampleKey = (s: Pick<Sample, "id" | "part">) => `${s.id}/${s.part}`;

/** A block's text as the server reads it: with exactly one final newline. */
export function blockText(t: string): string {
  return t.replace(/\n*$/, "") + "\n";
}

export interface StoryMap {
  /** Per token index of a block: the samples taken from it (by part). */
  byBlock: Record<number, Sample[]>;
  /** Per token index of an emphasized answer: the sample whose expected answer it is. */
  answerAt: Record<number, string>;
  /** Sample keys in story order (by their block, then part); samples not in the story are left out. */
  order: string[];
}

/**
 * Finds each sample's block (the first block with its text) and its
 * expected answer: the first emphasized answer equal to it after the block
 * in the sample's part, or from the start of that part's article when the
 * block is in an earlier part (part 2 often reuses part 1's example).
 *
 * A one-line sample no block has may be an example written inline (older
 * puzzles; invented: "`++` results in `2` lamps"): then it is the first inline code
 * with its text in the sample's part, and its expected answer the first code
 * or emphasized answer equal to it after that, in the same list item or
 * paragraph.
 */
export function mapStory(tokens: Token[], samples: Sample[]): StoryMap {
  const byBlock: Record<number, Sample[]> = {};
  const answerAt: Record<number, string> = {};
  const placed: { at: number; s: Sample }[] = [];
  for (const s of samples) {
    const texts = sampleTexts(s);
    let at = -1;
    for (const want of texts) {
      at = tokens.findIndex((t) => t.kind === "block" && blockText(t.text) === want);
      if (at >= 0) break;
    }
    if (at < 0) {
      for (const want of texts) if (placeInline(tokens, s, want, byBlock, answerAt, placed)) break;
      continue;
    }
    (byBlock[at] ??= []).push(s);
    placed.push({ at, s });
    const art = s.part - 1;
    const from = tokens[at].article === art ? at + 1 : tokens.findIndex((t) => t.article === art);
    if (from < 0) continue;
    for (let i = from; i < tokens.length && tokens[i].article === art; i++) {
      const t = tokens[i];
      if (t.kind === "em" && t.text.trim() === s.expected.trim() && !(i in answerAt)) { answerAt[i] = sampleKey(s); break; }
    }
  }
  for (const k of Object.keys(byBlock)) byBlock[Number(k)].sort((a, b) => a.part - b.part);
  placed.sort((a, b) => a.at - b.at || a.s.part - b.s.part);
  return { byBlock, answerAt, order: placed.map((p) => sampleKey(p.s)) };
}

/** The texts a sample is looked for by: the one it was first made from (an edited sample), then its own. */
export function sampleTexts(s: Pick<Sample, "input" | "original">): string[] {
  const own = blockText(s.input);
  if (!s.original) return [own];
  const first = blockText(s.original);
  return first === own ? [own] : [first, own];
}

/** mapStory for a sample no block has: its inline code (by text want), and its answer in the same group; false when not found. */
function placeInline(tokens: Token[], s: Sample, want: string, byBlock: Record<number, Sample[]>, answerAt: Record<number, string>, placed: { at: number; s: Sample }[]): boolean {
  if (want.indexOf("\n") !== want.length - 1) return false; // inline examples are one line
  const art = s.part - 1;
  // The same text may appear earlier as a plain mention (invented: "moves are
  // `+` and `-`" above "`+` gives `1`"): the example is the first one whose
  // own item or paragraph also holds its answer, else the first one.
  const found: { at: number; ans: number }[] = [];
  tokens.forEach((t, i) => { if (t.kind === "code" && t.article === art && blockText(t.text) === want) found.push({ at: i, ans: answerIn(i) }); });
  if (found.length === 0) return false;
  const { at, ans } = found.find((f) => f.ans >= 0) ?? found[0];
  (byBlock[at] ??= []).push(s);
  placed.push({ at, s });
  if (ans >= 0) answerAt[ans] = sampleKey(s);
  return true;

  // The first code or emphasized answer equal to the sample's after code i, in its group.
  function answerIn(i: number): number {
    const g = tokens[i].group;
    for (let j = i + 1; j < tokens.length && tokens[j].article === art && tokens[j].group === g; j++) {
      const t = tokens[j];
      if (t.kind !== "block" && t.text.trim() === s.expected.trim() && !(j in answerAt)) return j;
    }
    return -1;
  }
}

/**
 * The sample c confirms: the first unconfirmed one in story order, then
 * any other unconfirmed one (not shown in the story); null when none.
 */
export function confirmTarget(order: string[], samples: Sample[]): Sample | null {
  const open = samples.filter((s) => s.provenance === "suggested");
  for (const k of order) {
    const s = open.find((x) => sampleKey(x) === k);
    if (s) return s;
  }
  return open[0] ?? null;
}

export interface Badge {
  tone: "unconfirmed" | "pass" | "fail" | "stale" | "idle";
  /** "sample 1 · p1 → 14", with the part's params after it: "sample 2 · p1 → 16 · steps=6" */
  head: string;
  /** After the head: "3/3 runs pass", "got 12", "not run on this code"… */
  note: string;
  stale: boolean;
}

/**
 * A sample's badge: unconfirmed (waiting for [confirm]); confirmed and its
 * runs of the code as it is all pass ("k/k runs pass"); its latest run
 * failed (red); its runs were all of older code or other params (◷,
 * muted); never run. Only runs with the part's params as they are now
 * count: a run with other params answered another question. A cancelled
 * run never counts.
 */
export function badge(s: Sample, runs: Pick<Run, "input" | "part" | "verdict" | "code" | "answer" | "params">[], codeHash?: string): Badge {
  const head = `sample ${s.index} · p${s.part} → ${s.expected}${paramsSuffix(s.params)}`;
  const mine = counted(runs).filter((r) => r.input === s.id && r.part === s.part && runHasParams(s, r));
  const now = codeHash ? mine.filter((r) => r.code === codeHash) : mine;
  const otherParams = paramsStale(s);
  const stale = !!s.last && (otherParams || (!!codeHash && !!s.last.code && s.last.code !== codeHash));
  if (s.provenance === "suggested") {
    const got = s.last ? (s.last.verdict === "correct" ? " · passes" : ` · got ${s.last.answer ?? s.last.verdict.replace("_", " ")}`) : "";
    return { tone: "unconfirmed", head, note: `unconfirmed${got}`, stale };
  }
  if (!s.last) return { tone: "idle", head, note: "not run yet", stale: false };
  if (s.last.verdict !== "correct") return { tone: "fail", head, note: `got ${s.last.answer ?? s.last.verdict.replace("_", " ")}`, stale };
  if (stale || now.length === 0) return { tone: "stale", head, note: otherParams ? "not run with these params" : "not run on this code", stale: true };
  const pass = now.filter((r) => r.verdict === "correct").length;
  return { tone: pass === now.length ? "pass" : "fail", head, note: `${pass}/${now.length} runs pass`, stale: false };
}

/** What [use as sample] fills in as the expected answer: the first emphasized answer after the block, in its article ("" none). */
export function answerAfter(tokens: Token[], at: number): string {
  for (let i = at + 1; i < tokens.length && tokens[i].article === tokens[at].article; i++) {
    if (tokens[i].kind === "em") return tokens[i].text.trim();
    if (tokens[i].kind === "block") break;
  }
  return "";
}
