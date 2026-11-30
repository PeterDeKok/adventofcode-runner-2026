import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, Setting, SettingsPage, SettingsResult } from "./api";
import { changes, move, rows, shown } from "./settingsmodel";
import { GatewayCard } from "./views";
import { PublicCard, usePublic } from "./publicview";

const cliOnlyWhy = "changes which code runs or where your credentials go, so only `aoc setup` in a terminal changes it";

/**
 * The Settings view: the settings `aoc setup` edits, in the same list.
 * j/k move, enter changes, s saves, c checks the cookie. Saving restarts
 * the daemon in place (the cookie is handed over, no new agent approval).
 */
export function Settings(props: { api: Api; onSaved: () => void; onPublic: (on: boolean) => void }) {
  const { api } = props;
  const pub = usePublic();
  const [page, setPage] = useState<SettingsPage | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [sel, setSel] = useState(1);
  const [editing, setEditing] = useState<string | null>(null);
  const [optSel, setOptSel] = useState(0);
  const [text, setText] = useState("");
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [results, setResults] = useState<SettingsResult[] | null>(null);
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const [saving, setSaving] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    try { setPage(await api.settings()); setErr(null); } catch (e) { setErr(String(e instanceof Error ? e.message : e)); }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const rs = page ? rows(page.fields) : [];
  const cur = rs[sel] && "field" in rs[sel] ? rs[sel].field : null;
  const pending = page ? changes(page.fields, draft) : {};
  const dirty = Object.keys(pending).length > 0;

  const startEdit = useCallback((f: Setting) => {
    setNote(null);
    if (f.cliOnly) { setNote({ ok: false, text: `${f.title} ${cliOnlyWhy}.` }); return; }
    const v = f.key in draft ? draft[f.key] : f.value;
    if (f.options?.length) {
      setOptSel(Math.max(0, f.options.findIndex((o) => o.Value === v)));
    } else {
      setText(f.kind === "secret" ? "" : v);
      setTimeout(() => input.current?.focus(), 0);
    }
    setEditing(f.key);
  }, [draft]);

  const commit = useCallback((f: Setting, v: string) => {
    setDraft((d) => ({ ...d, [f.key]: v }));
    setEditing(null);
  }, []);

  const save = useCallback(async () => {
    if (!page || saving) return;
    if (!dirty) { setNote({ ok: true, text: "nothing changed" }); return; }
    setSaving(true); setNote(null); setResults(null);
    try {
      const r = await api.saveSettings(pending);
      setResults(r.results ?? []);
      if (r.error) { setNote({ ok: false, text: r.error }); return; }
      setDraft({});
      setPage(r.settings);
      if (r.restarting) {
        setNote({ ok: true, text: "saved; the daemon restarts with the new settings…" });
        // The same address and token come back.
        await new Promise((res) => setTimeout(res, 600));
        for (let i = 0; i < 40; i++) {
          try { await load(); setNote({ ok: true, text: "saved; the daemon runs with the new settings" }); props.onSaved(); return; }
          catch { await new Promise((res) => setTimeout(res, 500)); }
        }
        setNote({ ok: false, text: "the daemon did not come back; start it again: aoc daemon start" });
      } else {
        setNote({ ok: true, text: "saved" });
        props.onSaved();
      }
    } catch (e) {
      setNote({ ok: false, text: String(e instanceof Error ? e.message : e) });
    } finally {
      setSaving(false);
    }
  }, [api, dirty, load, page, pending, props, saving]);

  const checkCookie = useCallback(async () => {
    setNote({ ok: true, text: "checking the cookie (one request to adventofcode.com)…" });
    try {
      const r = await api.command("cookie check");
      const out = (r.code === 0 ? r.stdout : r.stderr).trim().replace(/^aoc cookie check: /, "").replace(/^\s*->\s*/, "");
      setNote({ ok: r.code === 0, text: out || (r.code === 0 ? "the cookie works" : "the cookie check failed") });
    } catch (e) {
      setNote({ ok: false, text: String(e instanceof Error ? e.message : e) });
    }
  }, [api]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey || !page) return;
      const typing = (e.target as HTMLElement | null)?.tagName === "INPUT";
      if (typing) return; // the input handles its own keys
      if (editing && cur?.options?.length) {
        const n = cur.options.length;
        if (e.key === "j" || e.key === "ArrowDown") { e.preventDefault(); setOptSel((i) => (i + 1) % n); }
        if (e.key === "k" || e.key === "ArrowUp") { e.preventDefault(); setOptSel((i) => (i + n - 1) % n); }
        if (e.key === "Enter") { e.preventDefault(); commit(cur, cur.options[optSel].Value); }
        if (e.key === "Escape") { e.preventDefault(); setEditing(null); }
        return;
      }
      if (e.key === "j" || e.key === "ArrowDown") { e.preventDefault(); setSel((i) => move(rs, i, 1)); setNote(null); }
      if (e.key === "k" || e.key === "ArrowUp") { e.preventDefault(); setSel((i) => move(rs, i, -1)); setNote(null); }
      if (e.key === "Enter" && cur) { e.preventDefault(); startEdit(cur); }
      if (e.key === "s") { e.preventDefault(); void save(); }
      if (e.key === "c") { e.preventDefault(); void checkCookie(); }
      if (e.key === "u" && dirty) { e.preventDefault(); setDraft({}); setNote({ ok: true, text: "changes undone" }); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [checkCookie, commit, cur, dirty, editing, optSel, page, rs, save, startEdit]);

  if (err) return <div className="bad">settings: {err}</div>;
  if (!page) return <p className="muted">loading settings…</p>;

  return (
    <div className="columns">
      <main className="main">
        <div className="sec-head">
          <span>settings</span>
          <span>{dirty ? <span className="warn">unsaved changes</span> : <span title={page.profile}>{page.profile}</span>}</span>
        </div>
        <div className="settings" role="listbox" aria-label="Settings">
          {rs.map((r, i) => {
            if ("heading" in r) return <div key={`h-${r.heading}`} className="settings-head">{r.heading}</div>;
            const f = r.field;
            const changed = f.key in pending;
            return (
              <div key={f.key}>
                <div role="option" aria-selected={i === sel}
                  className={`settings-row${i === sel ? " sel" : ""}${f.cliOnly ? " cli-only" : ""}`}
                  onClick={() => { setSel(i); if (i === sel) startEdit(f); }}>
                  <span className="marker">{i === sel ? "›" : " "}</span>
                  <span className="label">{f.title}</span>
                  <span className={`value${changed ? " changed" : ""}`}>{shown(f, draft)}{changed ? " *" : ""}</span>
                  <span className="st">{f.cliOnly ? "aoc setup" : f.status}</span>
                </div>
                {editing === f.key && (f.options?.length ? (
                  <div className="settings-edit">
                    {f.options.map((o, j) => (
                      <div key={o.Value} className={`settings-opt${j === optSel ? " sel" : ""}`}
                        onClick={() => commit(f, o.Value)}>
                        <span className="marker">{j === optSel ? "›" : " "}</span>
                        <span className="label">{o.Label}</span>
                        <span className="muted">{o.Help}</span>
                      </div>
                    ))}
                    <div className="hint">j/k choose · enter pick · esc cancel</div>
                  </div>
                ) : (
                  <div className="settings-edit field">
                    <input ref={input} value={text} type={f.kind === "secret" ? "password" : "text"}
                      autoComplete="off" spellCheck={false} aria-label={f.title}
                      placeholder={f.kind === "secret" ? "paste the session cookie (hidden)" : ""}
                      onChange={(e) => setText(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") { e.preventDefault(); commit(f, text.trim()); }
                        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); setEditing(null); }
                      }} />
                    <button className="primary" onClick={() => commit(f, text.trim())}>ok</button>
                  </div>
                ))}
              </div>
            );
          })}
        </div>
        {note && <div className={note.ok ? "note" : "bad"} role="status">{note.ok ? "✓ " : "✗ "}{pub ? pub.scrub(note.text) : note.text}</div>}
        {results && results.length > 0 && (
          <ul className="settings-results">
            {results.map((r, i) => (
              <li key={i} className={r.level === "warn" ? "warn" : r.level === "ok" ? "" : "muted"}>
                {r.level === "ok" ? "✓" : r.level === "warn" ? "!" : "·"} {r.text}
              </li>
            ))}
          </ul>
        )}
      </main>
      <aside className="aside">
        {cur && (
          <div className="card plain">
            <div className="title"><span>{cur.title}</span><span>{cur.section}</span></div>
            {cur.help.split("\n").map((l, i) => <p key={i} className="settings-help">{l}</p>)}
            {cur.cliOnly && <p className="hint">Only <code>aoc setup</code> changes this: it {cliOnlyWhy.replace(/, so .*/, "")}.</p>}
          </div>
        )}
        <PublicCard on={!!pub} onPublic={props.onPublic} />
        <GatewayCard api={api} />
        <div className="card plain">
          <div className="title"><span>keys</span></div>
          <div className="keygrid">
            <kbd>j / k</kbd><span>move</span>
            <kbd>enter</kbd><span>change</span>
            <kbd>s</kbd><span>save {saving ? "(saving…)" : ""}{pub ? <span className="muted">(off: turn off public mode to save settings)</span> : null}</span>
            <kbd>u</kbd><span>undo unsaved changes</span>
            <kbd>c</kbd><span>check the cookie</span>
            <kbd>v</kbd><span>next view</span>
          </div>
        </div>
      </aside>
    </div>
  );
}
