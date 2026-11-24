import type { Sample } from "./api";
import { quote } from "./format";

/**
 * The command [confirm] and [edit] send: `samples confirm`, with -answer
 * when the expected answer is corrected. The answer is quoted for the
 * command line (cli.Split takes quotes and escapes), and passed as
 * -answer=X so one that starts with "-" is never read as a flag.
 */
export function sampleConfirmLine(day: number, s: Pick<Sample, "part" | "short">, answer?: string): string {
  const a = answer?.trim();
  return `samples confirm -day ${day} -part ${s.part}${a ? ` -answer=${quote(a)}` : ""} ${s.short}`;
}

/** The command [drop] sends: the part's answer is removed. */
export function sampleRejectLine(day: number, s: Pick<Sample, "part" | "short">): string {
  return `samples reject -day ${day} -part ${s.part} ${s.short}`;
}

/** The question [drop] asks first. */
export function dropPrompt(s: Pick<Sample, "index" | "part" | "expected">): string {
  return `Drop sample ${s.index}'s part ${s.part} answer (${s.expected})? Without one the sample is no longer run.`;
}

/**
 * What saving the edit box does, or null when there is nothing to save
 * (empty, or the same answer on an already confirmed sample).
 */
export function editAction(s: Pick<Sample, "expected" | "provenance">, typed: string): "save" | "confirm" | null {
  const a = typed.trim();
  if (!a) return null;
  if (a === s.expected) return s.provenance === "suggested" ? "confirm" : null;
  return "save";
}

/** The line under the edit box. */
export function editHint(s: Pick<Sample, "provenance">): string {
  return `enter saves · esc cancels${s.provenance === "suggested" ? " · saving also confirms it: it then gates your runs" : ""}`;
}
