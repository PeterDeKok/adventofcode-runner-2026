import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, BenchRequested, StaleView } from "./api";
import { staleQuestion, unitName } from "./stalemodel";
import { restoreTarget } from "./confirmkeys";

/**
 * The stale re-bench's confirm (the header's "N stale", the command bar's
 * `stale`): what `aoc bench -stale` would measure, each part with its
 * reasons, and what it leaves out and why; a tick adds benchmarks of an
 * older method. Confirming queues one job over every day.
 */
export function StaleDialog(props: {
  api: Api; older?: boolean;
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

  const ready = !!view && view.parts > 0 && view.older === older && !busy;
  const go = useCallback(async () => {
    if (!ready || !view) return;
    setBusy(true);
    try {
      const j = await api.benchStale(older);
      props.onQueued(j, `stale re-bench: ${view.summary}`);
      props.onClose();
    } catch (e) {
      setError(String(e instanceof Error ? e.message : e));
      setBusy(false);
    }
  }, [api, older, props, ready, view]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      // Keys typed in a text field (the command bar, if open) never answer it.
      const t = e.target as HTMLElement;
      if (t.tagName === "TEXTAREA" || (t.tagName === "INPUT" && (t as HTMLInputElement).type === "text")) return;
      if (e.key === "Escape" || e.key === "n") { e.preventDefault(); props.onClose(); return; }
      if (e.key === "y" || (e.key === "Enter" && t.tagName !== "BUTTON")) { e.preventDefault(); void go(); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [go, props]);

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
        <div id="stale-title" className="muted">-- re-bench stale benchmarks{view ? ` · ${view.year}` : ""} --</div>
        {!view && !error && <p className="muted">looking…</p>}
        {error && <p className="bad" role="alert">{error}</p>}
        {view && (
          <>
            <p style={{ color: "var(--bright)" }}>{staleQuestion(view)}</p>
            {view.units.length > 0 && (
              <ul className="stale-list" aria-label="stale parts">
                {view.units.map((u) => <li key={`${u.day}-${u.part}-${u.solution ?? ""}`}><code>{unitName(u)}</code> <span className="muted">{u.why}</span></li>)}
              </ul>
            )}
            {view.excluded.length > 0 && (
              <>
                <div className="field-label">left out</div>
                <ul className="stale-list muted" aria-label="left out">
                  {view.excluded.map((x) => <li key={`${x.day}-${x.part}-${x.solution ?? ""}`}><code>{unitName(x)}</code> {x.why}</li>)}
                </ul>
              </>
            )}
            {view.unknown > 0 && <div className="hint">{view.unknown} unknown: measured from uncommitted code before benchmarks recorded their own code; b on the day measures them</div>}
            <label className="field-label">
              <input type="checkbox" checked={older} onChange={() => setOlder((o) => !o)} /> also benchmarks of an older method (°)
            </label>
          </>
        )}
        <div className="actions">
          <button className="ghost-btn" onClick={props.onClose}>[n] cancel</button>
          <button className="primary" disabled={!ready} onClick={() => void go()}>[y] re-bench</button>
        </div>
        <div className="hint">one job over every day; inputs measured for the code now are skipped; the README table is updated at the end</div>
      </div>
    </div>
  );
}
