import type { DeclinedSample, Sample } from "./api";
import { quote } from "./format";
import { formatParams, parseParams, sameParams, type Params } from "./sampleparams";
import { blockText } from "./storysamples";

/**
 * The command [confirm] sends: `samples confirm`, with -answer when the
 * expected answer is corrected. The answer is quoted for the command line
 * (cli.Split takes quotes and escapes), and passed as -answer=X so one that
 * starts with "-" is never read as a flag.
 */
export function sampleConfirmLine(day: number, s: Pick<Sample, "part" | "short">, answer?: string): string {
  const a = answer?.trim();
  return `samples confirm -day ${day} -part ${s.part}${a ? ` -answer=${quote(a)}` : ""} ${s.short}`;
}

const partFlag = (part?: number) => (part ? ` -part ${part}` : "");

/** The command [decline] sends: not a sample, remembered (the server decides: this part only, or the whole sample). */
export function sampleDeclineLine(day: number, s: Pick<Sample, "part" | "short">): string {
  return `samples decline -day ${day} -part ${s.part} ${s.short}`;
}

/** The command [drop] (one part's answer) and [delete] (no part: the whole sample) send; remembered. */
export function sampleDeleteLine(day: number, short: string, part?: number): string {
  return `samples delete -day ${day}${partFlag(part)} ${short}`;
}

/** The command [restore] sends, for a declined sample (no part) or one part of it. */
export function sampleRestoreLine(day: number, d: Pick<DeclinedSample, "short" | "part">): string {
  return `samples restore -day ${day}${partFlag(d.part)} ${d.short}`;
}

/** Whether [decline] on this part takes only the part (the other part is a confirmed sample) or the whole sample. */
export function declineScope(s: Pick<Sample, "id" | "part">, all: Pick<Sample, "id" | "part" | "provenance">[]): "part" | "whole" {
  return all.some((x) => x.id === s.id && x.part !== s.part && x.provenance === "confirmed") ? "part" : "whole";
}

/** The question [decline] asks first. */
export function declinePrompt(s: Pick<Sample, "id" | "index" | "part" | "expected">, all: Pick<Sample, "id" | "part" | "provenance">[]): string {
  if (declineScope(s, all) === "part") {
    return `Decline sample ${s.index}'s part ${s.part} suggestion (${s.expected})? Part ${3 - s.part} stays a confirmed sample; part ${s.part} is never suggested for it again.`;
  }
  return `Decline sample ${s.index}: not a sample? It is no longer run and never suggested again (the declined list's [restore] undoes it).`;
}

/** The question [drop] asks first: the part's answer, or the sample when it is its last part. */
export function dropPrompt(s: Pick<Sample, "id" | "index" | "part" | "expected">, all: Pick<Sample, "id" | "part">[]): string {
  const last = !all.some((x) => x.id === s.id && x.part !== s.part);
  return `Drop sample ${s.index}'s part ${s.part} answer (${s.expected})? ${last ? "It is its last one: the sample is deleted" : "The sample is no longer run for it"}, and never suggested again (the declined list's [restore] undoes it).`;
}

/** The question [delete] asks first. */
export function deletePrompt(index: number | undefined): string {
  return `Delete sample ${index ?? "?"}? It is no longer run and never suggested again (the declined list's [restore] undoes it).`;
}

/**
 * The sample editor's fields: the text, each part's expected answer (""
 * none), and each part's params as typed (one "name = value" per line).
 * same: one params field for both parts (only when both have an answer).
 */
export interface EditFields { text: string; p1: string; p2: string; params1: string; params2: string; same: boolean }

/**
 * The editor as it opens: the sample's text, its parts' answers and params.
 * "Same for both parts" is ticked when both parts are there with the same
 * params (none counts), so a shared constant is entered once; parts with
 * different params open apart, so nothing is lost by opening the editor.
 */
export function editStart(text: string, parts: Pick<Sample, "part" | "expected" | "params">[]): EditFields {
  const at = (p: number) => parts.find((s) => s.part === p);
  const a = at(1), b = at(2);
  return {
    text, p1: a?.expected ?? "", p2: b?.expected ?? "",
    params1: formatParams(a?.params), params2: formatParams(b?.params),
    same: !!a && !!b && sameParams(a.params, b.params),
  };
}

/** Whether the editor shows one params field for both parts: the tick is on and both parts have an answer. */
export const paramsShared = (cur: EditFields) => cur.same && !!cur.p1.trim() && !!cur.p2.trim();

/**
 * Each part's params as the editor would save them, or the first rule they
 * break (inline, as you type). A part without an answer has none; with the
 * shared field, part 2 gets part 1's.
 */
export function editParams(cur: EditFields): { p1: Params; p2: Params; error?: string } {
  const one = parseParams(cur.params1);
  if (one.error) return { p1: {}, p2: {}, error: `${paramsShared(cur) ? "params" : "part 1 params"}: ${one.error}` };
  const two = paramsShared(cur) ? one : parseParams(cur.params2);
  if (two.error) return { p1: {}, p2: {}, error: `part 2 params: ${two.error}` };
  return { p1: cur.p1.trim() ? one.params : {}, p2: cur.p2.trim() ? two.params : {} };
}

/** The text as it is stored: LF line ends and exactly one final newline (blockText). */
export const storedText = (t: string) => blockText(t.replace(/\r\n/g, "\n"));

export type EditPlan =
  | { kind: "none" } // nothing changed, nothing to confirm
  | { kind: "error"; why: string }
  | { kind: "save"; newText: boolean; input: string; p1: string; p2: string; params: { p1: Params; p2: Params } };

/**
 * What saving the editor does: nothing (no change and nothing suggested),
 * refuse (no text, no answer, an answer of more than one line), or save:
 * new text makes a new sample (newText), the same text only sets the
 * answers. Saved answers are confirmed, so an unchanged suggestion is saved
 * too (as [confirm] would).
 */
export function editPlan(start: EditFields, cur: EditFields, suggested: boolean): EditPlan {
  const p1 = cur.p1.trim(), p2 = cur.p2.trim();
  if (!cur.text.trim()) return { kind: "error", why: "the sample's text is empty" };
  if (!p1 && !p2) return { kind: "error", why: "give at least one expected answer ([delete] removes the sample)" };
  if (/[\r\n]/.test(p1 + p2)) return { kind: "error", why: "an answer is one line" };
  const params = editParams(cur);
  if (params.error) return { kind: "error", why: params.error };
  const was = editParams(start);
  const newText = storedText(cur.text) !== storedText(start.text);
  if (!newText && !suggested && p1 === start.p1.trim() && p2 === start.p2.trim() && sameParams(params.p1, was.p1) && sameParams(params.p2, was.p2)) return { kind: "none" };
  return { kind: "save", newText, input: storedText(cur.text), p1, p2, params: { p1: params.p1, p2: params.p2 } };
}

/** The line under the editor. */
export function editHint(start: EditFields, cur: EditFields): string {
  const base = "saving confirms the answers: they gate your runs · an empty answer: none for that part · esc cancels";
  return storedText(cur.text) !== storedText(start.text) && cur.text.trim()
    ? `new text: saved as a new sample, this one goes to the declined list (its past runs stay) · ${base}`
    : base;
}

const HOW: Record<DeclinedSample["how"], string> = {
  declined: "declined", deleted: "deleted", edited: "edited", withdrawn: "withdrawn by a newer parser", dropped: "dropped (all answers removed)",
};

/** One row of the declined list: "sample 1a2b3c4d · p1 14 · declined 2026-12-01". */
export function declinedLine(d: DeclinedSample): string {
  const parts = [d.p1 && `p1 ${d.p1.value}`, d.p2 && `p2 ${d.p2.value}`].filter(Boolean).join(" · ");
  const what = d.part ? `part ${d.part} of sample ${d.short}` : `sample ${d.short}`;
  const how = d.how === "edited" && d.replaced_by ? `edited into ${d.replaced_by}` : HOW[d.how] ?? d.how;
  return [what, parts, `${how}${d.at ? ` ${d.at.slice(0, 10)}` : ""}`].filter(Boolean).join(" · ");
}
