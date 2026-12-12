import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, BenchRequested, StaleView } from "./api";
import { defaultChoice, leftOut, staleChoices, staleQuestion, unitName } from "./stalemodel";
import { restoreTarget } from "./confirmkeys";

/**
 * The stale re-bench's dialog (the header's "N not current", the command
 * bar's `stale`): what `aoc bench -stale` would measure, each part with its
 * reasons, then what is not current but left out, each with why; a tick
 * adds benchmarks of an older method. [y] queues the stale parts, [a]
 * those plus every left-out part that is solved (-all), one job over every
 * day. all: [a] is the default (enter), as `stale all` opens it.
 */
export function StaleDialog(props: {
  api: Api; older?: boolean; all?: boolean;
  onClose: () => void;
  onQueued: (j: BenchRequested, what: string) => void;
}) {
  const { api } = props;
  const [older, setOlder] = useState(!!props.older);
  const [view, setView] = useState<StaleView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);
  useEffect(() => {
    const n = ++seq.current;
    api.staleBench(older).then(
      (v) => { if (n === seq.current) { setView(v); setError(null); } },
      (e) => { if (n === seq.current) setError(String(e instanceof Error ? e.message : e)); },
    );
  }, [api, older]);

  const choices = view ? staleChoices(view) : null;
  const current = !!view && view.older === older && !busy;
  const ready = current && !!choices && choices.stale.n > 0;
  const readyAll = current && !!choices && choices.all.n > 0;
  const preferAll = defaultChoice(view, !!props.all) === "all";
  const go = useCallback(async (all: boolean) => {
    if (!view || !choices || !(all ? readyAll : ready)) return;
    setBusy(true);
    try {
      const j = await api.benchStale(older, false, all);
      props.onQueued(j, all ? `bench not current: ${choices.all.text}` : `stale re-bench: ${view.summary}`);
      props.onClose();
    } catch (e) {
      setError(String(e instanceof Error ? e.message : e));
      setBusy(false);
    }
  }, [api, choices, older, props, ready, readyAll, view]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      // Keys typed in a text field (the command bar, if open) never answer it.
      const t = e.target as HTMLElement;
      if (t.tagName === "TEXTAREA" || (t.tagName === "INPUT" && (t as HTMLInputElement).type === "text")) return;
      if (e.key === "Escape" || e.key === "n") { e.preventDefault(); props.onClose(); return; }
      if (e.key === "y") { e.preventDefault(); void go(false); return; }
      if (e.key === "a") { e.preventDefault(); void go(true); return; }
      if (e.key === "Enter" && t.tagName !== "BUTTON") { e.preventDefault(); void go(preferAll); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [go, preferAll, props]);

  const { left, unsolved } = view ? leftOut(view) : { left: null, unsolved: null };

  // It takes the focus while open and gives it back after (confirmkeys.ts restoreTarget).
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const saved = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    box.current?.focus({ preventScroll: true });
    return () => {
      const usable = saved !== null && saved !== document.body && saved.isConnected;
      restoreTarget(saved, usable, document.getElementById("cmd"))?.focus({ preventScroll: true });
    };
  }, []);

  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-labelledby="stale-title">
      <div className="modal commit-modal" ref={box} tabIndex={-1} style={{ outline: "none" }}>
        <div id="stale-title" className="muted">-- benchmarks not current{view ? ` · ${view.year}` : ""} --</div>
        {!view && !error && <p className="muted">looking…</p>}
        {error && <p className="bad" role="alert">{error}</p>}
        {view && left && unsolved && (
          <>
            <p style={{ color: "var(--bright)" }}>{staleQuestion(view)}</p>
            <div className="field-label">re-bench (only shared code changed)</div>
            {view.units.length > 0 ? (
              <ul className="stale-list" aria-label="stale parts">
                {view.units.map((u) => <li key={`${u.day}-${u.part}-${u.solution ?? ""}`}>✓ <code>{unitName(u)}</code> <span className="muted">{u.why}</span></li>)}
              </ul>
            ) : <p className="muted">none</p>}
            {left.length > 0 && (
              <>
                <div className="field-label">not current, left out</div>
                <ul className="stale-list muted" aria-label="not current, left out">
                  {left.map((x) => <li key={`${x.day}-${x.part}-${x.solution ?? ""}`} title={x.anyway ? "[a] benchmarks it anyway" : "not offered"}>{x.anyway ? "+" : "\u00a0"} <code>{unitName(x)}</code> {x.why}</li>)}
                </ul>
              </>
            )}
            {unsolved.length > 0 && <div className="hint">not solved, never offered: {unsolved.map((x) => unitName(x)).join(", ")}</div>}
            {view.unknown > 0 && <div className="hint">{view.unknown} unknown: measured from uncommitted code before benchmarks recorded their own code; [a] measures them</div>}
            {choices && (
              <div className="hint">[y] {choices.stale.text} · [a] {choices.all.text}</div>
            )}
            <label className="field-label">
              <input type="checkbox" checked={older} onChange={() => setOlder((o) => !o)} /> also benchmarks of an older method (°)
            </label>
          </>
        )}
        <div className="actions">
          <button className="ghost-btn" onClick={props.onClose}>[n] cancel</button>
          <button className={preferAll ? "ghost-btn" : "primary"} disabled={!ready} onClick={() => void go(false)}>[y] re-bench{choices ? ` ${choices.stale.n}` : ""}</button>
          <button className={preferAll ? "primary" : "ghost-btn"} disabled={!readyAll} onClick={() => void go(true)}>[a] bench these too{choices ? ` (${choices.all.n})` : ""}</button>
        </div>
        <div className="hint">one job over every day; inputs measured for the code now are skipped; the README table is updated at the end</div>
      </div>
    </div>
  );
}
