import type { CommitPlan, CommitStatus, PlannedCommit } from "./api";
import { quote } from "./format";

/** The dialog's choices, which the plan is asked for and the command repeats. */
export interface CommitChoice {
  type: string; // "" takes the suggestion, if there is one
  note: string; // the summary, or a solution commit's body
  lib: string; // the lib commit's summary, when shared code goes first
  exclude: string[]; // unticked paths
}

export const emptyChoice: CommitChoice = { type: "", note: "", lib: "", exclude: [] };

/** C opens the dialog: only on an unlocked day that has code. */
export function canCommit(view: { locked: boolean; code: boolean } | null | undefined): boolean {
  return !!view && !view.locked && view.code;
}

/** What the note field is for, given the type. */
export function noteLabel(type: string): string {
  if (type === "solution" || type === "measure") return "body (optional; the subject is the puzzle's title)";
  if (type === "lib") return "summary of the lib commit";
  return "summary";
}

/** Whether the lib summary field is needed: a lib commit goes first (and the type is not lib, whose summary is the note). */
export function wantsLib(plan: CommitPlan | null): boolean {
  return !!plan && plan.type !== "lib" && plan.commits.some((c) => c.type === "lib");
}

/** Ticks a path in or out. */
export function toggle(exclude: string[], path: string): string[] {
  return exclude.includes(path) ? exclude.filter((p) => p !== path) : [...exclude, path].sort();
}

/** `type(scope): summary`, as git will show it. */
export function subject(c: PlannedCommit): string {
  return c.scope ? `${c.type}(${c.scope}): ${c.summary}` : `${c.type}: ${c.summary}`;
}

export const statusLetter: Record<string, string> = { added: "A", modified: "M", deleted: "D" };

/** Identifies what an acknowledgement covers: this plan with exactly these warnings. */
export function commitAckKey(plan: CommitPlan): string {
  return `${plan.fingerprint}\u0000${plan.warnings.map((w) => w.code).join(",")}`;
}

/**
 * What a commit press (enter, the button) does:
 * - "blocked": a refusal, something missing, or a benchmark running;
 * - "ack": warnings not yet acknowledged; the press acknowledges them;
 * - "commit": the command runs.
 */
export function commitStep(plan: CommitPlan | null, acked: string | null, benching: boolean): "blocked" | "ack" | "commit" {
  if (!plan || benching || plan.refusals.length > 0 || plan.needs.length > 0 || plan.commits.length === 0) return "blocked";
  if (plan.warnings.length > 0 && acked !== commitAckKey(plan)) return "ack";
  return "commit";
}

/**
 * The parts whose Runtime in the plan is not a benchmark of this code
 * (both, in a day commit where neither has one); [] when every one is.
 * A server that does not name them meant the part asked for.
 */
export function benchParts(plan: CommitPlan | null): number[] {
  if (!plan?.no_benchmark) return [];
  return plan.bench_parts?.length ? plan.bench_parts : [plan.part];
}

/** The part a benchmark of these parts is asked for: one part, or 0 for both (one job, aoc bench's default). */
export function benchTarget(parts: number[]): number {
  return parts.length === 1 ? parts[0] : 0;
}

/** benchTarget's part as words: "part 1", "parts 1 and 2" (0). */
export function benchPartsName(part: number): string {
  return part > 0 ? `part ${part}` : "parts 1 and 2";
}

/** What the warning says has no benchmark: "part 1's code", "parts 1 and 2's code". */
export function benchOf(parts: number[]): string {
  if (parts.length === 0) return "this code";
  return `${benchPartsName(benchTarget(parts))}'s code`;
}

/** The button's label for commitStep's state. */
export function commitButton(plan: CommitPlan | null, acked: string | null, benching: boolean): { label: string; ack: boolean } {
  const step = commitStep(plan, acked, benching);
  if (step === "ack") return { label: "⚠ commit anyway", ack: true };
  if (plan && !plan.type) return { label: "[pick a type]", ack: false };
  const n = plan?.commits.length ?? 0;
  return { label: n > 1 ? `[commit ${n}]` : "[commit]", ack: false };
}

/**
 * The command the dialog runs: exactly the plan it showed (-plan, so one
 * that changed since is refused), its warnings acknowledged here (-ack),
 * and no second question (-yes: the dialog was it).
 */
export function commitLine(plan: CommitPlan, c: CommitChoice): string {
  const args = [plan.all ? "commit -all" : plan.type === "repo" && !plan.day ? "commit -type repo" : `commit ${plan.day} -p ${plan.part} -type ${plan.type}`];
  if (plan.solution) args.push(`-s ${quote(plan.solution)}`);
  if (c.note.trim() && !plan.all) args.push(`-m ${quote(c.note.trim())}`);
  if (c.lib.trim()) args.push(`-lib ${quote(c.lib.trim())}`);
  if (c.exclude.length) args.push(`-exclude ${quote(c.exclude.join(","))}`);
  if (plan.warnings.length) args.push(`-ack ${[...new Set(plan.warnings.map((w) => w.code))].join(",")}`);
  args.push(`-plan ${plan.fingerprint} -yes`);
  return args.join(" ");
}

/** Keys 1..8 pick a type, in the order the plan offers them. */
export function typeForKey(plan: CommitPlan | null, key: string): string | null {
  const i = Number(key) - 1;
  return plan && /^[1-9]$/.test(key) && i < plan.types.length ? plan.types[i].name : null;
}

/** The type legend's note: the suggestion and why, or why there is none (nothing is preselected then). */
export function suggestion(plan: CommitPlan): string {
  return plan.suggested ? `suggested: ${plan.suggested}, ${plan.why}` : `nothing suggested: ${plan.why}`;
}

/** What a commit without files says instead of its file list. */
export function filesNote(c: PlannedCommit): string {
  if (!c.empty) return c.files.map((f) => `${statusLetter[f.status]} ${f.path}`).join("\n");
  return c.type === "measure" ? "(no files: it only records the part's numbers)" : "(no files)";
}

/** Where a tickable path belongs, after its name ("" for the day's own); the README whose only change is aoc's table says so. */
export function choiceNote(f: CommitPlan["choices"][number]): string {
  return f.shared ? " · shared" : f.stats ? " · stats table" : f.repo ? " · repo" : "";
}

/** A part's commit state in one character: ✓ committed, ~ committed and the day's code changed since, – not committed. */
export function commitMark(s: CommitStatus | null | undefined, part: number): string {
  const hash = s?.parts[part - 1];
  if (!hash) return "–";
  return s?.changed ? "~" : "✓";
}

/**
 * The day card's commit row, short enough for the card: `not committed`,
 * `✓ 3b9a1c2` (both parts in one commit, the usual), or per part
 * `p1 ✓ 3b9a1c2 · p2 –`; then `· changed since` when the day's code
 * differs from what git has.
 */
export function commitRow(s: CommitStatus): { text: string; changed: boolean } {
  const [h1, h2] = s.parts;
  const changed = !!s.changed && (!!h1 || !!h2);
  let text: string;
  if (!h1 && !h2) text = "not committed";
  else if (h1 === h2) text = `✓ ${h1}`;
  else text = [h1, h2].map((h, i) => `p${i + 1} ${h ? `✓ ${h}` : "–"}`).join(" · ");
  return { text: text + (changed ? " · changed since" : ""), changed };
}

/** The catch-up button's label ("" hides it): the solved parts waiting, and the skeleton when the repo has no commits. */
export function catchUpLabel(v: { uncommitted: number; unborn?: boolean; commits?: CommitStatus[] | null }): string {
  if (!v.commits) return "";
  if (v.uncommitted === 0) return v.unborn ? "[commit the skeleton]" : "";
  return `[commit ${v.uncommitted} solved part${v.uncommitted === 1 ? "" : "s"}${v.unborn ? " + skeleton" : ""}]`;
}

