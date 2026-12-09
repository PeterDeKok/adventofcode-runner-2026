// The solve strip: one sticky line at the top of the day view that says
// what was sent, what is about to be, and why it can't or shouldn't be now
// (handoff item 11, topics 1, 8 and 9). It explains; submitting works as
// before (submitflow.ts). Pure functions of the day's data, the answer box
// and the time, so every state can be tested: nothing here guesses from
// timing ("smart yes, magic no").
import type { BenchVersion, CommitStatus, DayView, Part, Preview, Sample, Submission } from "./api";
import { countdown, clock, pad2 } from "./format";
import { mmss } from "./readystrip";
import { solveTime } from "./solvetime";
import { paramsStale } from "./sampleparams";
import { submitButton } from "./submitflow";

/** How an item is coloured; "link" items are clickable (their action). */
export type Tone = "ok" | "bad" | "warn" | "muted" | "ans" | "stale" | "gold" | "link" | "";

/** What clicking an item does (the strip component wires these up). */
export type StripAction = "edit" | "p2story" | "gonext" | "upcoming" | "skip" | "problems" | "wrong";

/**
 * One piece of the strip. short: the text at narrow widths (shortened, never
 * dropped); key: the hotkey shown after it.
 */
export interface Item {
  text: string; short?: string; tone?: Tone; title?: string; action?: StripAction; key?: string;
  /** The stale mark (◷) before the text: from a run on older code. */
  stale?: boolean;
}

/** A wrong answer sent for the shown part. */
export interface Wrong { answer: string; hint: string; at: string }

export interface StripButton {
  kind: "submit" | "commit" | "next";
  label: string; short?: string; key: string;
  ack?: boolean; disabled: boolean; why?: string;
}

export interface StripModel {
  day: string; dayShort: string;
  /** The part chips: on is the selected part; accepted: its accepted answer (★, the value on hover). */
  parts: { part: number; on: boolean; accepted?: string }[];
  /** "sent" while solving, "solved" once both parts are accepted. */
  sentLabel: "sent" | "solved";
  /** The sent section's items when there are no wrong answers to list (nothing, the stars, the accepted answer). */
  sent: Item[];
  /** Wrong answers of the shown part; fold: always as "n wrong ▾" (too many for the line). */
  wrong: Wrong[]; fold: boolean;
  /** A note in the sent section that is not a step ("p1 uncommitted"). */
  marker?: Item;
  next: Item[];
  /** Items about other things: another day's unlock, problems to fix, an announced code creation. */
  extra: Item[];
  button: StripButton;
  state: "locked" | "solve" | "solved-part" | "commit" | "done";
}

/** A sample ratio from each sample's latest run, for one part. */
export interface SampleRatio { total: number; pass: number; fail: number; notRun: number; stale: number }

/**
 * Each of the part's samples counted by its latest run: passed (correct),
 * failed (any other verdict), not run; stale when that run saw other code
 * than the day's code now, or other params than the sample's part has now.
 */
export function sampleRatio(samples: Pick<Sample, "part" | "last" | "params">[], part: number, codeHash?: string): SampleRatio {
  const r: SampleRatio = { total: 0, pass: 0, fail: 0, notRun: 0, stale: 0 };
  for (const s of samples) {
    if (s.part !== part) continue;
    r.total++;
    if (!s.last) { r.notRun++; continue; }
    if (s.last.verdict === "correct") r.pass++; else r.fail++;
    if ((codeHash && s.last.code && s.last.code !== codeHash) || paramsStale(s)) r.stale++;
  }
  return r;
}

/** The samples item: "samples 3/3", with what fails, is stale or has not run in brackets. */
export function samplesItem(r: SampleRatio): Item[] {
  if (r.total === 0) return [{ text: "no samples", tone: "muted", title: "the inputs tab adds one; samples run before your input" }];
  const allStale = r.stale === r.total;
  const tone: Tone = allStale ? "stale" : r.fail > 0 ? "bad" : r.pass === r.total ? "ok" : "warn";
  const out: Item[] = [{
    text: `samples ${r.pass}/${r.total}`, tone, stale: allStale,
    title: `from each sample's latest run${r.stale ? `; ◷ ${r.stale} of them on older code` : ""}`,
  }];
  const long: string[] = [], short: string[] = [];
  if (r.fail) { long.push(`${r.fail} ${r.fail === 1 ? "fails" : "fail"}`); short.push(`✗${r.fail}`); }
  if (r.notRun) { long.push(`${r.notRun} not run`); short.push(`–${r.notRun}`); }
  if (r.stale && !allStale) { long.push(`${r.stale} ◷ older code`); short.push(`◷${r.stale}`); }
  if (long.length) out.push({ text: `(${long.join(", ")})`, short: `(${short.join(" ")})`, tone: "muted" });
  return out;
}

const hintWords: Record<string, string> = { too_low: "too low", too_high: "too high", someone_else: "right for someone else" };

/** The shown part's wrong answers, oldest first. */
export function wrongAnswers(subs: Submission[], day: number, part: number): Wrong[] {
  return subs
    .filter((s) => s.day === day && s.part === part && s.outcome === "wrong")
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
    .map((s) => ({ answer: s.answer, hint: s.hint ? hintWords[s.hint] ?? s.hint.replace(/_/g, " ") : "wrong", at: clock(s.at) }));
}

/** AoC's bounds ("> 4518 and < 5230") as a range: "4518‥5230", "> 4518", "< 5230". */
export function boundsText(b?: string): string | null {
  if (!b) return null;
  const lo = /> *(-?\d+)/.exec(b)?.[1];
  const hi = /< *(-?\d+)/.exec(b)?.[1];
  if (lo && hi) return `${lo}‥${hi}`;
  return lo ? `> ${lo}` : hi ? `< ${hi}` : b;
}

/** A submit warning in a few words (the full text is the title). */
export const warningWords: Record<string, string> = {
  same_as_part1: "same as part 1",
  sample_answer: "a sample's answer",
  code_changed: "code changed since",
  unclean_run: "not clean",
  typed_differs: "code says otherwise",
  nondeterministic: "nondeterministic",
};

/** Which parts of the day still need a commit (from git), [] when none or unknown. */
export function uncommitted(c: CommitStatus | undefined, parts: Pick<Part, "part" | "accepted">[]): number[] {
  if (!c) return [];
  return parts.filter((p) => p.accepted && !c.parts[p.part - 1]).map((p) => p.part);
}

/** Whether a measured commit is one of the day's solution commits (short or full hashes). */
function atSolution(commit: string | undefined, c: CommitStatus): boolean {
  return !!commit && c.parts.some((h) => !!h && (commit.startsWith(h) || h.startsWith(commit)));
}

/**
 * Whether a benchmark row is of the day's code now. By the code hash (the
 * files the day's runs see) when both are known: a benchmark taken before
 * the commit, on a dirty tree, is current once that code is committed
 * unchanged. Without either hash (older results), by git: measured on a
 * clean tree at a solution commit, nothing changed since; without git, by
 * nothing (undefined).
 */
function rowCurrent(b: Pick<BenchVersion, "code_hash" | "commit" | "dirty">, c: CommitStatus | undefined, codeHash: string | undefined): boolean | undefined {
  if (codeHash && b.code_hash) return b.code_hash === codeHash;
  if (!c) return undefined;
  return !c.changed && !b.dirty && atSolution(b.commit, c);
}

/**
 * A benchmark row of other code than the day's now (◷ in the stats tab).
 * Without the hashes or git there is nothing to compare with: never stale.
 */
export function benchRowStale(b: Pick<BenchVersion, "code_hash" | "commit" | "dirty">, c: CommitStatus | undefined, codeHash?: string): boolean {
  return rowCurrent(b, c, codeHash) === false;
}

/**
 * Whether the day's benchmarks are for the code as it is: "current" when
 * each accepted part's time for the bench solution is a benchmark (the
 * server's rule for every view, besttime.Part: a benchmark of the day's
 * code now that is not nondeterministic), so the strip and the part line
 * cannot disagree; "stale" when there are benchmarks but not of this code
 * (or only unreliable ones); "none" without any.
 */
export function benchState(v: Pick<DayView, "benchmarks" | "parts" | "bench">): "current" | "stale" | "none" {
  if ((v.benchmarks ?? []).length === 0) return "none";
  const sol = v.bench || "main";
  const ok = v.parts.filter((p) => p.accepted).every((p) =>
    (sol === "main" ? p.best_source : p.best_by_solution?.[sol]?.source) === "bench");
  return ok ? "current" : "stale";
}

export interface StripInput {
  view: Pick<DayView, "day" | "locked" | "unlock" | "parts" | "samples" | "submissions" | "code_hash" | "commit" | "benchmarks" | "bench" | "code" | "code_dir" | "articles">;
  part: number;
  answer: string;
  /** The answer's preview (null until in), its key and the acknowledgement given (submitflow.ts). */
  preview: Preview | null; pvKey: string; acked: string | null;
  now: number;
  busy: boolean;
  /** The auto-fetch line while the story is on its way (unlockplan/fetchProgress), else null. */
  fetching?: string | null;
  /** Part 2's story arrived while the story was out of sight: offer a link to it. */
  p2Pending?: boolean;
  /** The day g n goes to (null: none open). */
  nextDay: number | null;
  /** Another day's unlock to point at, while the ready strip would (readystrip.ts line). */
  upcoming?: { day: number; at: number } | null;
  /** Problems in the way of that unlock: how many, and whether any needs fixing (not just notes). */
  problems?: { count: number; amber: boolean };
  /** An announced creation of a day's code ("creating d02/ in 30 s"). */
  early?: string;
}

/** The strip's content for a day view. */
export function solveStrip(i: StripInput): StripModel {
  const v = i.view;
  const p = v.parts.find((x) => x.part === i.part);
  const both = v.parts.length >= 2 && v.parts.every((x) => x.accepted);
  const parts = [1, 2].map((n) => ({ part: n, on: n === i.part, accepted: v.parts.find((x) => x.part === n)?.accepted }));
  const extra = extraItems(i);
  const base = { day: `day ${pad2(v.day)}`, dayShort: `d${pad2(v.day)}`, parts, extra, fold: false, wrong: [] as Wrong[] };
  const unc = uncommitted(v.commit, v.parts);

  if (v.locked || (i.fetching && v.articles.length === 0)) {
    const left = Date.parse(v.unlock) - i.now;
    const next: Item[] = v.locked
      ? [{ text: `unlocks in ${countdown(left)}`, short: `in ${left >= 3600_000 ? countdown(left) : mmss(left)}`, tone: "" },
        { text: "· the story tab has the checklist", short: "· story tab", tone: "muted" }]
      : [{ text: i.fetching ?? "", tone: "warn" }];
    return {
      ...base, sentLabel: "sent", sent: [{ text: "nothing", tone: "muted" }], next, state: "locked",
      button: { kind: "submit", label: "[Submit]", key: "s", disabled: true, why: v.locked ? `day ${v.day} is still locked` : "the story is still on its way" },
    };
  }

  if (both) {
    const stars: Item[] = v.parts.flatMap((x) => [
      { text: "★", tone: "gold" as Tone, title: `part ${x.part}: ${x.accepted}` },
      { text: x.star ? solveTime(x.star.official_s) : x.accepted ?? "", tone: "" as Tone, title: x.star ? "from unlock" : "accepted answer" },
    ]);
    const bench = benchState(v);
    const c = v.commit;
    const committedAny = !!c && c.parts.some(Boolean);
    const needCommit = !!c && v.code && (unc.length > 0 || (!!c.changed && committedAny));
    if (needCommit && c) {
      const dir = v.code_dir ? `${v.code_dir.replace(/\/$/, "").split("/").pop()}/` : `day ${v.day}`;
      const next: Item[] = unc.length > 0
        ? [{ text: `commit ${unc.length === 2 ? "parts 1 + 2" : `part ${unc[0]}`}`, tone: "" }]
        : [{ text: `~ ${dir} changed since commit`, short: "~ changed since commit", tone: "warn", title: "git status lists files of this day's code: C commits them" }];
      // Label first, then ◷, as the done step's "· bench ◷ — b" (not the leading stale mark).
      if (unc.length === 0 && bench === "stale") next.push({ text: "· bench ◷", tone: "stale", title: "the benchmarks were measured on the code before these changes" });
      return {
        ...base, sentLabel: "solved", sent: stars, next, state: "commit",
        button: { kind: "commit", label: "[commit]", key: "C", disabled: i.busy, why: i.busy ? "a command is running" : undefined },
      };
    }
    const next: Item[] = [];
    if (c && committedAny) next.push({ text: "✓ committed", short: "✓", tone: "ok", title: `solution commit ${c.parts.filter(Boolean).join(" · ")}` });
    else if (!c) next.push({ text: v.code ? "no git repo: nothing to commit" : "no code here", short: v.code ? "no git" : "no code", tone: "muted" });
    // Each item after the first carries its own "· " (the strip only spaces them).
    const sep = next.length > 0 ? "· " : "";
    next.push(bench === "current"
      ? { text: `${sep}bench ✓`, tone: "ok", title: "benchmarked on this code" }
      : { text: `${sep}${bench === "stale" ? "bench ◷ — b" : "bench — b"}`, short: `${sep}bench —`, tone: "muted", title: bench === "stale" ? "the benchmarks are of other code: b measures this one" : "not benchmarked yet: b measures it" });
    if (i.nextDay !== null) next.push({ text: `· day ${pad2(i.nextDay)} open`, short: `· d${pad2(i.nextDay)}`, tone: "link", action: "gonext", key: "g n" });
    return {
      ...base, sentLabel: "solved", sent: stars, next, state: "done",
      button: i.nextDay !== null
        ? { kind: "next", label: `[day ${pad2(i.nextDay)} ▸]`, short: `[d${pad2(i.nextDay)} ▸]`, key: "g n", disabled: false }
        : { kind: "next", label: "[next day ▸]", short: "[next ▸]", key: "g n", disabled: true, why: "every unlocked day is solved" },
    };
  }

  const wrong = wrongAnswers(v.submissions ?? [], v.day, i.part);
  const sentBase = { ...base, wrong, fold: wrong.length > 2, sentLabel: "sent" as const };
  const marker: Item | undefined = i.part === 2 && unc.includes(1)
    ? { text: "p1 uncommitted", short: "p1 ✗C", tone: "muted", title: "part 1's solution has no commit yet: C commits it (the commit can also wait until part 2)" }
    : undefined;

  if (p?.accepted) {
    const other = i.part === 1 ? 2 : 1;
    return {
      ...sentBase, marker, wrong: [], fold: false,
      sent: [{ text: "★", tone: "gold" }, { text: p.accepted, tone: "ans", title: p.star ? `from unlock ${solveTime(p.star.official_s)}` : undefined }],
      next: [{ text: `part ${i.part} is solved`, tone: "ok" }, { text: `· p switches to part ${other}`, short: `· p: part ${other}`, tone: "muted" }],
      state: "solved-part",
      button: { kind: "submit", label: "[Submit]", key: "s", disabled: true, why: `part ${i.part} is solved` },
    };
  }

  const next: Item[] = [];
  if (i.p2Pending && i.part === 2) next.push({ text: "part 2 story ↓", short: "p2 story ↓", tone: "link", action: "p2story" });
  const ratio = sampleRatio(v.samples ?? [], i.part, v.code_hash);
  const answer = i.answer.trim();
  const btn = submitButton(i.pvKey, i.preview, i.acked);
  const button: StripButton = {
    kind: "submit", label: btn.label, short: btn.ack ? "⚠ anyway" : undefined, key: "s", ack: btn.ack,
    disabled: i.busy || answer === "",
    why: answer === "" ? "the answer box is empty" : i.busy ? "a command is running" : btn.note,
  };
  if (answer === "") {
    next.push({ text: "no answer yet", tone: "muted", action: "edit" }, { text: "·", tone: "muted" }, ...samplesItem(ratio),
      { text: "· r runs the samples, then your input", short: "· r runs", tone: "muted" });
    return { ...sentBase, sent: [{ text: "nothing", tone: "muted" }], marker, next, state: "solve", button };
  }

  const fromRun = !!p?.from_run && i.answer === p.default_answer;
  next.push({ text: answer, tone: "ans", action: "edit", title: "edit the answer: opens the submit box" });
  next.push(fromRun
    ? { text: `from ${p?.from_watch ? "watch run" : "run"} #${p?.from_run}`, short: `#${p?.from_run}`, tone: "muted" }
    : { text: "typed", tone: "muted", title: "typed in the submit box, not from a run" });
  const pv = i.preview;
  const cool = p?.preview?.cooldown_until ? Date.parse(p.preview.cooldown_until) - i.now : 0;
  const stale = fromRun && !!p?.stale;
  const samples = samplesItem(ratio);
  if (cool > 0) {
    // Why not now comes first: the line may not fit, the reason must.
    next.push({ text: "·", tone: "muted" },
      { text: `cooldown ${mmss(cool)}, submit refused`, short: `wait ${mmss(cool)}`, tone: "warn", title: "AoC's wrong-answer wait: submitting now is refused" },
      { text: "·", tone: "muted" }, ...samples);
  } else if (pv?.refusal) {
    const known = wrong.find((w) => w.answer === answer);
    next.push({ text: "·", tone: "muted" }, known
      ? { text: `already sent at ${known.at}: ${known.hint}, refused`, short: `sent ${known.at}, refused`, tone: "bad", title: pv.refusal }
      : { text: pv.refusal, short: "refused", tone: "bad", title: pv.refusal });
  } else {
    if (stale) next.push({ text: "·", tone: "muted" }, { text: "⚠ code changed since", short: "⚠ changed", tone: "warn", title: "this answer is from a run of older code" });
    next.push({ text: "·", tone: "muted" }, ...samples.map((s) => (stale ? { ...s, tone: "stale" as Tone, stale: true } : s)));
    const warns = (pv?.warnings ?? []).filter((w) => !(stale && w.code === "code_changed"));
    const bounds = boundsText(pv?.bounds);
    if (warns.length > 0) {
      const w = warns[0];
      next.push({ text: "·", tone: "muted" }, {
        text: `⚠ ${warningWords[w.code] ?? w.code.replace(/_/g, " ")}${warns.length > 1 ? ` +${warns.length - 1}` : ""}`,
        tone: "warn", title: warns.map((x) => x.text).join("\n"),
      });
    } else if (fromRun && !stale && !bounds) {
      next.push({ text: "·", tone: "muted" }, { text: "current code", tone: "ok", title: "the answer comes from the code as it is now" });
    }
    if (bounds) next.push({ text: "·", tone: "muted" }, { text: `in ${bounds}`, tone: "ok", title: `AoC said: answer ${pv?.bounds}` });
    if (warns.length === 0 && !stale && !bounds) next.push({ text: "· asks to confirm", short: "· confirms", tone: "muted" });
  }
  return { ...sentBase, sent: [{ text: "nothing", tone: "muted" }], marker, next, state: "solve", button };
}

/** Another day's unlock, the problems in its way and an announced code creation. */
function extraItems(i: StripInput): Item[] {
  const out: Item[] = [];
  const u = i.upcoming;
  if (u) {
    out.push(i.now < u.at
      ? { text: `day ${pad2(u.day)} in ${mmss(u.at - i.now)}`, short: `d${pad2(u.day)} ${mmss(u.at - i.now)}`, tone: "link", action: "upcoming", key: "G" }
      : { text: `day ${pad2(u.day)} unlocked`, short: `d${pad2(u.day)} out`, tone: "link", action: "gonext", key: "g n" });
  }
  if (i.problems && i.problems.count > 0) {
    const n = i.problems.count;
    out.push({ text: `⚠ ${n} to fix ▾`, short: `⚠ ${n} ▾`, tone: i.problems.amber ? "warn" : "muted", action: "problems", title: "what would get in the way of the unlock, each with its fix" });
  }
  if (i.early) out.push({ text: i.early, tone: "warn", action: "skip", key: "X", title: "[skip]: the day's code is not created by itself (n still starts it)" });
  return out;
}

/**
 * The day g n goes to: the newest unlocked day when it has a part open,
 * else the first unlocked day with a part open; null when every unlocked
 * day has both stars.
 */
export function nextOpenDay(days: { day: number; locked: boolean; stars: number }[]): number | null {
  const open = days.filter((d) => !d.locked);
  if (open.length === 0) return null;
  const newest = open[open.length - 1];
  if (newest.stars < 2) return newest.day;
  return open.find((d) => d.stars < 2)?.day ?? null;
}
