// Samples where you read them: which of the story's example blocks became
// a sample, where its expected answer is in the text, and what the badge on
// the block says (handoff item 11, sample confirm). The server suggests a
// sample from a block's text (internal/puzzle Samples: the block's text with
// a final newline), so a sample is found again by that text: no extra field
// is needed. Pure functions of the story's blocks and emphasized answers, in
// page order, and the day's samples and runs.
import type { Run, Sample } from "./api";

/** The story in page order: example blocks (<pre>) and emphasized answers (<code><em>), per article (part - 1). */
export type Token = { kind: "block" | "em"; article: number; text: string };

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
 */
export function mapStory(tokens: Token[], samples: Sample[]): StoryMap {
  const byBlock: Record<number, Sample[]> = {};
  const answerAt: Record<number, string> = {};
  const placed: { at: number; s: Sample }[] = [];
  for (const s of samples) {
    const want = blockText(s.input);
    const at = tokens.findIndex((t) => t.kind === "block" && blockText(t.text) === want);
    if (at < 0) continue;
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
  /** "sample 1 · p1 → 14" */
  head: string;
  /** After the head: "3/3 runs pass", "got 12", "not run on this code"… */
  note: string;
  stale: boolean;
}

/**
 * A sample's badge: unconfirmed (waiting for [confirm]); confirmed and its
 * runs of the code as it is all pass ("k/k runs pass"); its latest run
 * failed (red); its runs were all of older code (◷, muted); never run.
 */
export function badge(s: Sample, runs: Pick<Run, "input" | "part" | "verdict" | "code" | "answer">[], codeHash?: string): Badge {
  const head = `sample ${s.index} · p${s.part} → ${s.expected}`;
  const mine = runs.filter((r) => r.input === s.id && r.part === s.part);
  const now = codeHash ? mine.filter((r) => r.code === codeHash) : mine;
  const stale = !!s.last && !!codeHash && !!s.last.code && s.last.code !== codeHash;
  if (s.provenance === "suggested") {
    const got = s.last ? (s.last.verdict === "correct" ? " · passes" : ` · got ${s.last.answer ?? s.last.verdict.replace("_", " ")}`) : "";
    return { tone: "unconfirmed", head, note: `unconfirmed${got}`, stale };
  }
  if (!s.last) return { tone: "idle", head, note: "not run yet", stale: false };
  if (s.last.verdict !== "correct") return { tone: "fail", head, note: `got ${s.last.answer ?? s.last.verdict.replace("_", " ")}`, stale };
  if (stale || now.length === 0) return { tone: "stale", head, note: "not run on this code", stale: true };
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
