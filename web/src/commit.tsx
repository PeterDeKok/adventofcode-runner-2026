import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, BenchRequested, CommandResult, CommitPlan, DayView } from "./api";
import { staleOffer } from "./stalemodel";
import type { ReactNode } from "react";
import { OFF_TO } from "./publicmode";
import { usePublic } from "./publicview";
import { benchOf, benchParts, benchTarget, choiceNote, commitAckKey, commitButton, commitLine, commitStep, emptyChoice, filesNote, noteLabel, statusLetter, subject, suggestion, toggle, typeForKey, wantsLib, type CommitChoice } from "./commitflow";

/**
 * The commit dialog (C): the plan `aoc commit` would make for the day and
 * part, with the type to pick, the files to untick, the summaries, and
 * the trailers as they will be written. Committing runs `aoc commit …
 * -plan FP -yes` through the command API; warnings take one more press,
 * as in the submit box. Without a benchmark of this code it offers one
 * (b), and nothing is committed while it runs.
 */
export function CommitDialog(props: {
  api: Api; view: DayView; part: number; solution: string;
  onClose: () => void;
  onCommand: (line: string) => Promise<CommandResult | null>;
  onBench: (day: number, part: number) => void; // part 0: both
  // [re-bench N stale parts first]: the stale re-bench (days with uncommitted own code left out); its job.
  onStaleBench: () => Promise<BenchRequested | null>;
}) {
  const { api, view, part, solution } = props;
  // The stale re-bench this dialog queued, until it is done: nothing is
  // committed meanwhile, and the plan is asked for again after it.
  const [staleJob, setStaleJob] = useState<string | null>(null);
  const [staleDone, setStaleDone] = useState(0);
  useEffect(() => {
    if (!staleJob) return;
    const t = setInterval(() => {
      api.bench().then((b) => {
        if (b.done.some((j) => j.id === staleJob)) { setStaleJob(null); setStaleDone((n) => n + 1); }
      }, () => { /* the next tick asks again */ });
    }, 2000);
    return () => clearInterval(t);
  }, [api, staleJob]);
  const [choice, setChoice] = useState<CommitChoice>(emptyChoice);
  const [plan, setPlan] = useState<CommitPlan | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [acked, setAcked] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const benching = !!view.bench_job || !!staleJob;
  // The plan follows the choices, and the day (runs, a finished benchmark).
  const seq = useRef(0);
  const benchKey = `${view.bench_job ?? ""}/${view.benchmarks.length}/${view.runs.length}/${view.code_hash ?? ""}/${staleDone}`;
  useEffect(() => {
    const n = ++seq.current;
    const t = setTimeout(() => {
      api.commitPlan(view.day, { part, solution, ...choice }).then(
        (p) => { if (n === seq.current) { setPlan(p); setError(null); } },
        (e) => { if (n === seq.current) setError(String(e instanceof Error ? e.message : e)); },
      );
    }, 150);
    return () => clearTimeout(t);
  }, [api, choice, part, solution, view.day, benchKey]);

  const pub = !!usePublic();
  const step = commitStep(plan, acked, benching);
  const btn = commitButton(plan, acked, benching);
  const press = useCallback(async () => {
    if (!plan || busy || pub) return;
    if (step === "ack") { setAcked(commitAckKey(plan)); return; }
    if (step !== "commit") return;
    setBusy(true);
    const res = await props.onCommand(commitLine(plan, choice));
    setBusy(false);
    if (res && res.code === 0) { props.onClose(); return; }
    const lines = (res?.stderr || res?.stdout || "the commit failed").trim().split("\n");
    setError(lines[lines.length - 1].replace(/^aoc commit: /, ""));
  }, [busy, choice, plan, props, pub, step]);
  // b benchmarks exactly the parts without one: one part, or both in one job.
  const missing = benchParts(plan);
  const stale = staleOffer(plan);
  const rebench = useCallback(async () => {
    if (benching || !stale) return;
    const j = await props.onStaleBench();
    if (j) setStaleJob(j.id);
  }, [benching, props, stale]);
  const bench = useCallback(() => {
    const parts = benchParts(plan);
    if (parts.length > 0 && !benching) props.onBench(view.day, benchTarget(parts));
  }, [benching, plan, props, view.day]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const target = e.target as HTMLElement;
      // Typing is a text field; a focused radio or tick box still takes the keys.
      const typing = target.tagName === "TEXTAREA" || (target.tagName === "INPUT" && (target as HTMLInputElement).type === "text");
      if (e.key === "Escape") {
        e.preventDefault();
        if (typing) target.blur(); else props.onClose();
        return;
      }
      if (e.key === "Enter") {
        if (target.tagName === "BUTTON") return; // the button's own click
        e.preventDefault();
        void press();
        return;
      }
      if (typing) return;
      if (e.key === "b") { e.preventDefault(); bench(); return; }
      const t = typeForKey(plan, e.key);
      if (t) { e.preventDefault(); setChoice((c) => ({ ...c, type: t })); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [bench, plan, press, props]);

  const type = plan?.type ?? "";
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-labelledby="commit-title">
      <div className="modal commit-modal">
        <div id="commit-title" className="muted">-- commit day {view.day} part {part}{solution !== "main" ? ` (${solution})` : ""} --</div>
        {plan && <div className="hint">{plan.repo}</div>}
        {!plan && !error && <p className="muted">planning…</p>}
        {error && <p className="bad" role="alert">{error}</p>}
        {plan && (
          <>
            <fieldset className="commit-types">
              <legend className="field-label">type <span className="muted">({suggestion(plan)})</span></legend>
              {plan.types.map((t, i) => (
                <label key={t.name} className={t.name === type ? "picked" : undefined}>
                  <input type="radio" name="commit-type" checked={t.name === type} onChange={() => setChoice((c) => ({ ...c, type: t.name }))} />
                  <kbd>{i + 1}</kbd> <b>{t.name}</b> <span className="muted">{t.use}</span>
                </label>
              ))}
            </fieldset>
            <label className="field-label" htmlFor="commit-note">{noteLabel(type)}</label>
            <input id="commit-note" type="text" className="commit-input" value={choice.note} autoComplete="off" spellCheck={false}
              onChange={(e) => { const v = e.target.value; setChoice((c) => ({ ...c, note: v })); }} />
            {wantsLib(plan) && (
              <>
                <label className="field-label" htmlFor="commit-lib">summary of the lib commit (shared code goes first)</label>
                <input id="commit-lib" type="text" className="commit-input" value={choice.lib} autoComplete="off" spellCheck={false}
                  onChange={(e) => { const v = e.target.value; setChoice((c) => ({ ...c, lib: v })); }} />
              </>
            )}
            <PlanDetails plan={plan} onToggle={(path) => setChoice((c) => ({ ...c, exclude: toggle(c.exclude, path) }))}
              noBenchmark={benching ? "benchmarking… the trailers follow when it is done" : <>no benchmark of {benchOf(missing)} · <button className="link-btn" onClick={bench}>[benchmark first]</button> <kbd>b</kbd></>} />
            {stale && (
              <div className="warn" role="status">
                {staleJob ? "re-benchmarking the stale parts… the stats tables follow when it is done" : <>{stale.note} · <button className="link-btn" disabled={benching} onClick={() => void rebench()}>{stale.label}</button></>}
              </div>
            )}
          </>
        )}
        <div className="actions">
          <button className="ghost-btn" onClick={props.onClose}>[esc] cancel</button>
          <button className={btn.ack ? "primary warn-btn" : "primary"} disabled={busy || step === "blocked" || pub} title={pub ? OFF_TO("commit") : undefined} onClick={() => void press()}>{btn.label} <kbd>enter</kbd></button>
        </div>
        <div className="hint">{pub ? <span className="warn">{OFF_TO("commit")}: the plan shows fakes · </span> : null}nothing is pushed · your git config applies (signing, hooks)</div>
      </div>
    </div>
  );
}

/** The plan below the choices: the files to untick, the messages as they will be written, what stays out, the warnings and what stops it. */
function PlanDetails(props: { plan: CommitPlan; onToggle: (path: string) => void; noBenchmark: ReactNode }) {
  const { plan } = props;
  return (
    <>
      {plan.choices.length > 0 && (
        <div className="commit-files" aria-label="files">
          {plan.choices.map((f) => (
            <label key={f.path}>
              <input type="checkbox" checked={!f.excluded} onChange={() => props.onToggle(f.path)} />
              <code>{statusLetter[f.status]} {f.path}</code>{choiceNote(f) && <span className="muted">{choiceNote(f)}</span>}
            </label>
          ))}
        </div>
      )}
      {plan.commits.map((c, i) => (
        <pre key={i} className="commit-msg" aria-label={`commit ${i + 1}`}>
          <span className="commit-subject">{subject(c)}</span>{"\n"}
          {c.body ? `\n${c.body}\n` : ""}
          {c.trailers && c.trailers.length > 0 ? "\n" + c.trailers.map((t) => `${t.key}: ${t.value}`).join("\n") + "\n" : ""}
          <span className="muted">{"\n" + filesNote(c)}</span>
        </pre>
      ))}
      {plan.others.length > 0 && (
        <div className="hint">not included: {plan.others.map((o) => `${o.path} (${o.why})`).join(" · ")}</div>
      )}
      {plan.no_benchmark && <div className="warn" role="status">{props.noBenchmark}</div>}
      {plan.speedup_hint && <div className="hint" role="status">{plan.speedup_hint}</div>}
      {plan.warnings.length > 0 && (
        <ul className="submit-warnings" role="status" aria-label="warnings">
          {plan.warnings.map((w, i) => <li key={i} className="warn">⚠ {w.text}</li>)}
        </ul>
      )}
      {plan.refusals.map((r, i) => <p key={`r${i}`} className="bad">✗ {r}</p>)}
      {plan.needs.map((r, i) => <p key={`n${i}`} className="bad">needs {r}</p>)}
    </>
  );
}

/**
 * The catch-up dialog (the year strip's button): `aoc commit -all`, every
 * solved part without a solution commit, a commit per day in day order,
 * the initial skeleton first in a repo without commits. Shown together
 * and confirmed once (warnings: one more press); committing runs `aoc
 * commit -all … -plan FP -yes` through the command API.
 */
export function CatchUpDialog(props: {
  api: Api; year: number;
  onClose: () => void;
  onCommand: (line: string) => Promise<CommandResult | null>;
}) {
  const { api } = props;
  const [choice, setChoice] = useState<CommitChoice>(emptyChoice);
  const [plan, setPlan] = useState<CommitPlan | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [acked, setAcked] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);
  useEffect(() => {
    const n = ++seq.current;
    const t = setTimeout(() => {
      api.catchUpPlan(choice).then(
        (p) => { if (n === seq.current) { setPlan(p); setError(null); } },
        (e) => { if (n === seq.current) setError(String(e instanceof Error ? e.message : e)); },
      );
    }, 150);
    return () => clearTimeout(t);
  }, [api, choice]);

  const pub = !!usePublic();
  const step = commitStep(plan, acked, false);
  const btn = commitButton(plan, acked, false);
  const press = useCallback(async () => {
    if (!plan || busy || pub) return;
    if (step === "ack") { setAcked(commitAckKey(plan)); return; }
    if (step !== "commit") return;
    setBusy(true);
    const res = await props.onCommand(commitLine(plan, choice));
    setBusy(false);
    if (res && res.code === 0) { props.onClose(); return; }
    const lines = (res?.stderr || res?.stdout || "the commit failed").trim().split("\n");
    setError(lines[lines.length - 1].replace(/^aoc commit: /, ""));
  }, [busy, choice, plan, props, pub, step]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const target = e.target as HTMLElement;
      const typing = target.tagName === "TEXTAREA" || (target.tagName === "INPUT" && (target as HTMLInputElement).type === "text");
      if (e.key === "Escape") {
        e.preventDefault();
        if (typing) target.blur(); else props.onClose();
        return;
      }
      if (e.key === "Enter" && target.tagName !== "BUTTON") { e.preventDefault(); void press(); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [press, props]);

  const days = plan?.days ?? [];
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-labelledby="catchup-title">
      <div className="modal commit-modal">
        <div id="catchup-title" className="muted">-- catch up {props.year}: {days.length ? `day${days.length === 1 ? "" : "s"} ${days.join(", ")}` : "nothing solved is waiting"} --</div>
        {plan && <div className="hint">{plan.repo} · every solved part without a solution commit, a commit per day</div>}
        {!plan && !error && <p className="muted">planning…</p>}
        {error && <p className="bad" role="alert">{error}</p>}
        {plan && (
          <>
            {wantsLib(plan) && (
              <>
                <label className="field-label" htmlFor="catchup-lib">summary of the lib commit (shared code goes first)</label>
                <input id="catchup-lib" type="text" className="commit-input" value={choice.lib} autoComplete="off" spellCheck={false}
                  onChange={(e) => { const v = e.target.value; setChoice((c) => ({ ...c, lib: v })); }} />
              </>
            )}
            <PlanDetails plan={plan} onToggle={(path) => setChoice((c) => ({ ...c, exclude: toggle(c.exclude, path) }))}
              noBenchmark={<>no benchmark of some days' code: their Runtime is the fastest run (<code>{plan.bench}</code> and the like first for a real one)</>} />
          </>
        )}
        <div className="actions">
          <button className="ghost-btn" onClick={props.onClose}>[esc] cancel</button>
          <button className={btn.ack ? "primary warn-btn" : "primary"} disabled={busy || step === "blocked" || pub} title={pub ? OFF_TO("commit") : undefined} onClick={() => void press()}>{btn.label} <kbd>enter</kbd></button>
        </div>
        <div className="hint">{pub ? <span className="warn">{OFF_TO("commit")}: the plan shows fakes · </span> : null}nothing is pushed · your git config applies (signing, hooks)</div>
      </div>
    </div>
  );
}
