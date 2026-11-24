import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, CommandResult, CommitPlan, DayView } from "./api";
import { commitAckKey, commitButton, commitLine, commitStep, emptyChoice, noteLabel, statusLetter, subject, toggle, typeForKey, wantsLib, type CommitChoice } from "./commitflow";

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
  onBench: (day: number, part: number) => void;
}) {
  const { api, view, part, solution } = props;
  const [choice, setChoice] = useState<CommitChoice>(emptyChoice);
  const [plan, setPlan] = useState<CommitPlan | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [acked, setAcked] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const benching = !!view.bench_job;
  // The plan follows the choices, and the day (runs, a finished benchmark).
  const seq = useRef(0);
  const benchKey = `${view.bench_job ?? ""}/${view.benchmarks.length}/${view.runs.length}/${view.code_hash ?? ""}`;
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

  const step = commitStep(plan, acked, benching);
  const btn = commitButton(plan, acked, benching);
  const press = useCallback(async () => {
    if (!plan || busy) return;
    if (step === "ack") { setAcked(commitAckKey(plan)); return; }
    if (step !== "commit") return;
    setBusy(true);
    const res = await props.onCommand(commitLine(plan, choice));
    setBusy(false);
    if (res && res.code === 0) { props.onClose(); return; }
    const lines = (res?.stderr || res?.stdout || "the commit failed").trim().split("\n");
    setError(lines[lines.length - 1].replace(/^aoc commit: /, ""));
  }, [busy, choice, plan, props, step]);
  const bench = useCallback(() => { if (plan?.no_benchmark && !benching) props.onBench(view.day, plan.part); }, [benching, plan, props, view.day]);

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
              <legend className="field-label">type <span className="muted">(suggested: {plan.suggested}, {plan.why})</span></legend>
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
            {plan.choices.length > 0 && (
              <div className="commit-files" aria-label="files">
                {plan.choices.map((f) => (
                  <label key={f.path}>
                    <input type="checkbox" checked={!f.excluded} onChange={() => setChoice((c) => ({ ...c, exclude: toggle(c.exclude, f.path) }))} />
                    <code>{statusLetter[f.status]} {f.path}</code>{f.shared && <span className="muted"> · shared</span>}
                  </label>
                ))}
              </div>
            )}
            {plan.commits.map((c, i) => (
              <pre key={i} className="commit-msg" aria-label={`commit ${i + 1}`}>
                <span className="commit-subject">{subject(c)}</span>{"\n"}
                {c.body ? `\n${c.body}\n` : ""}
                {c.trailers && c.trailers.length > 0 ? "\n" + c.trailers.map((t) => `${t.key}: ${t.value}`).join("\n") + "\n" : ""}
                <span className="muted">{c.empty ? "\n(no files: the code went into the commit before)" : "\n" + c.files.map((f) => `${statusLetter[f.status]} ${f.path}`).join("\n")}</span>
              </pre>
            ))}
            {plan.others.length > 0 && (
              <div className="hint">not included: {plan.others.map((o) => `${o.path} (${o.why})`).join(" · ")}</div>
            )}
            {plan.no_benchmark && (
              <div className="warn" role="status">
                {benching ? "benchmarking… the trailers follow when it is done" : <>no benchmark of this code · <button className="link-btn" onClick={bench}>[benchmark first]</button> <kbd>b</kbd></>}
              </div>
            )}
            {plan.warnings.length > 0 && (
              <ul className="submit-warnings" role="status" aria-label="warnings">
                {plan.warnings.map((w, i) => <li key={i} className="warn">⚠ {w.text}</li>)}
              </ul>
            )}
            {plan.refusals.map((r, i) => <p key={`r${i}`} className="bad">✗ {r}</p>)}
            {plan.needs.map((r, i) => <p key={`n${i}`} className="bad">needs {r}</p>)}
          </>
        )}
        <div className="actions">
          <button className="ghost-btn" onClick={props.onClose}>[esc] cancel</button>
          <button className={btn.ack ? "primary warn-btn" : "primary"} disabled={busy || step === "blocked"} onClick={() => void press()}>{btn.label} <kbd>enter</kbd></button>
        </div>
        <div className="hint">nothing is pushed · your git config applies (signing, hooks)</div>
      </div>
    </div>
  );
}
