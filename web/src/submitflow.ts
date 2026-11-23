import type { Part, Preview } from "./api";
import { quote } from "./format";

/**
 * The submit box's answer source: the id of the run it was filled from, as
 * long as the box still holds that run's answer; otherwise it was typed
 * (undefined). The warnings differ: a run's answer can come from code that
 * changed since, a typed one can disagree with what the code says now.
 */
export function answerRun(part: Part | undefined, answer: string): string | undefined {
  return part?.from_run_id && answer === part.default_answer ? part.from_run_id : undefined;
}

/** Identifies a preview's question: the answer, its part and its source. */
export function previewKey(part: number, answer: string, run: string | undefined): string {
  return `${part}\u0000${answer.trim()}\u0000${run ?? ""}`;
}

/**
 * Identifies what an acknowledgement covers: this answer with exactly these
 * warnings. A different answer, or a warning that appeared since, makes the
 * old acknowledgement count for nothing.
 */
export function ackKey(key: string, pv: Preview): string {
  return `${key}\u0000${(pv.warnings ?? []).map((w) => w.code).join(",")}`;
}

/**
 * What a submit press (s, enter, the button) does:
 * - "wait": the preview for this answer is not in yet; fetch it, then decide.
 * - "ack": it has warnings not yet acknowledged; the press acknowledges them.
 * - "submit": today's flow, the command and its usual confirmation.
 * A refused answer goes the usual way too: the command says why.
 */
export function submitStep(key: string, pv: Preview | null, acked: string | null): "wait" | "ack" | "submit" {
  if (!pv) return "wait";
  if (pv.refusal || !(pv.warnings?.length)) return "submit";
  return acked === ackKey(key, pv) ? "submit" : "ack";
}

/**
 * The command a submit runs. -run names the answer's source; -ack passes
 * the warnings acknowledged here, so `aoc submit` does not ask about them
 * again (it still asks about any that appeared since, then confirms as
 * always). A negative answer follows "--", or it would be read as a flag.
 */
export function submitLine(day: number, part: number, answer: string, run: string | undefined, pv: Preview | null): string {
  const codes = pv && !pv.refusal ? (pv.warnings ?? []).map((w) => w.code) : [];
  const a = answer.trim();
  return `submit ${day} -p ${part}${run ? ` -run ${quote(run)}` : ""}${codes.length ? ` -ack ${codes.join(",")}` : ""} ${a.startsWith("-") ? "-- " : ""}${quote(a)}`;
}

/** The submit button's label and the line under it, for submitStep's state. */
export function submitButton(key: string, pv: Preview | null, acked: string | null): { label: string; ack: boolean; note: string } {
  if (pv && submitStep(key, pv, acked) === "ack") {
    const n = pv.warnings?.length ?? 0;
    return { label: "⚠ submit anyway", ack: true, note: `${n} warning${n === 1 ? "" : "s"}: this press acknowledges, then submit asks to confirm` };
  }
  return { label: "[Submit]", ack: false, note: pv?.warnings?.length && !pv.refusal ? "warnings acknowledged · asks to confirm" : "asks to confirm" };
}
