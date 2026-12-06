// The day view's inputs card (your input and the samples, one row each) and
// the input drawer: one stored entry (your input, a hand-placed one, a
// sample) with facts about its text and a snapshot of its lines.
// The logic is in inputsmodel.ts; this file only draws it.
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import type { Api, DeclinedSample, InputDetail, InputEntry, InputLine, Sample } from "./api";
import {
  answerFact, cardEntries, cellReadout, charLabel, colAt, displayText, entryName, entryTag, nextFrom, numbersLine,
  pickerOrder, rareLine, sampleFact, sectionsLine, shapeLine, thousands,
} from "./inputsmodel";
import { declinedLine, editHint, editParams, editPlan, editStart, paramsShared, type EditFields, type EditPlan } from "./sampleedit";
import { parseParams, type Params } from "./sampleparams";
import { OFF_TO } from "./publicmode";
import { sendBtn, usePublic } from "./publicview";

/** Lines per stretch of the snapshot ([more] loads the next). */
const STRETCH = 50;

const errText = (e: unknown) => String(e instanceof Error ? e.message : e);

/**
 * The inputs card: your input first, then the samples, one compact row each
 * (label, answers / each part's result). A row opens the drawer, which also
 * has the other stored inputs, and sample [edit] / [delete] / [drop].
 * Below them, the declined samples ([show]) with [restore] each.
 */
export function InputsCard(props: {
  entries: InputEntry[]; samples: Sample[]; part: number; open: string | null;
  onOpen: (id: string) => void; onConfirm: (s: Sample) => void;
  /** [decline]: not a sample (asks first). */
  onDecline: (s: Sample) => void;
  /** The samples that are out, and [restore] for one. */
  declined?: DeclinedSample[]; onRestore: (d: DeclinedSample) => void;
  onAdd: (part: number, input: string, answer: string, params: Params) => Promise<string | null>;
  /** The sample c confirms (App: the first unconfirmed one in story order). */
  cTarget?: Sample | null;
  /** The story's [use as sample]: the add form opens filled in (n: a new request). */
  prefill?: { input: string; answer: string; part: number; n: number } | null;
}) {
  const cTarget = props.cTarget;
  // Public mode: the samples show as fakes, so adding or confirming one is off (and says why).
  const pub = !!usePublic();
  const [adding, setAdding] = useState(false);
  const [input, setInput] = useState("");
  const [answer, setAnswer] = useState("");
  const [addPart, setAddPart] = useState(props.part);
  const [addParams, setAddParams] = useState("");
  const parsed = parseParams(addParams);
  const [err, setErr] = useState<string | null>(null);
  const [showDeclined, setShowDeclined] = useState(false);
  const declined = props.declined ?? [];
  const pf = props.prefill;
  useEffect(() => {
    if (!pf || pub) return;
    setAdding(true); setInput(pf.input); setAnswer(pf.answer); setAddPart(pf.part); setAddParams(""); setErr(null);
  }, [pf?.n]); // eslint-disable-line react-hooks/exhaustive-deps
  const add = async () => {
    if (pub) { setErr(OFF_TO("add a sample")); return; }
    if (parsed.error) { setErr(`params: ${parsed.error}`); return; }
    const e = await props.onAdd(addPart, input, answer, parsed.params);
    setErr(e);
    if (!e) { setAdding(false); setInput(""); setAnswer(""); setAddParams(""); }
  };
  const rows = cardEntries(props.entries);
  const others = props.entries.filter((e) => e.kind === "input" && !e.personal).length;
  const hasMine = rows.some((e) => e.personal);
  const stop = (e: MouseEvent) => e.stopPropagation();
  const row = (e: InputEntry) => {
    const parts = props.samples.filter((s) => s.id === e.id);
    return (
      <div key={e.id} className={`input-row${props.open === e.id ? " open" : ""}`} title={parts[0]?.input} onClick={() => props.onOpen(e.id)}>
        <button className="link-btn tag" onClick={(ev) => { stop(ev); props.onOpen(e.id); }}>{entryTag(e)}</button>
        {e.label && <span className="name">{e.label}</span>}
        {e.kind === "input" ? (
          <>
            <span className="muted">{answerFact(1, e.p1)}</span>
            <span className="muted">{answerFact(2, e.p2)}</span>
            <kbd>i</kbd>
          </>
        ) : parts.map((s) => {
          const f = sampleFact(s);
          return (
            <span key={s.part} className={`fact${s.part === props.part ? "" : " other"}`}>
              <span className={f.tone}>[{f.tag}]</span> <span className="muted">{f.text}</span>
              {s.provenance === "suggested" && <> <button {...sendBtn(pub, "confirm a sample")} onClick={(ev) => { stop(ev); props.onConfirm(s); }}>[confirm]</button>{cTarget && s.id === cTarget.id && s.part === cTarget.part && <> <kbd>c</kbd></>}
                {" "}<button {...sendBtn(pub, "decline a sample", "not a sample: no longer run, never suggested again")} onClick={(ev) => { stop(ev); props.onDecline(s); }}>[decline]</button></>}
            </span>
          );
        })}
      </div>
    );
  };
  return (
    <section>
      <div className="sec-head">
        <span>-- inputs --</span>
        <span className="keys">
          {adding ? <button className="link-btn" onClick={() => { setAdding(false); setErr(null); }}>[close]</button>
            : <button {...sendBtn(pub, "add a sample")} onClick={() => { setAdding(true); setAddPart(props.part); setErr(null); }}>[+ add a sample]</button>}
          {" · "}<kbd>i</kbd> your input{" · "}<kbd>t</kbd> run samples
        </span>
      </div>
      {adding && (
        <form className="add-sample" onSubmit={(e) => { e.preventDefault(); void add(); }}>
          <label className="field-label" htmlFor="sample-input">sample input</label>
          <textarea id="sample-input" value={input} onChange={(e) => setInput(e.target.value)} rows={6} spellCheck={false} />
          <div className="field">
            <select aria-label="part" value={addPart} onChange={(e) => setAddPart(Number(e.target.value))}>
              <option value={1}>part 1</option><option value={2}>part 2</option>
            </select>
            <input aria-label="expected answer" placeholder="expected answer" value={answer} onChange={(e) => setAnswer(e.target.value)} autoComplete="off" spellCheck={false} />
            <button className="primary" disabled={!input.trim() || !answer.trim() || !!parsed.error}>[add]</button>
          </div>
          <ParamsField id="sample-add-params" label={`part ${addPart} params`} value={addParams} onChange={(v) => { setAddParams(v); setErr(null); }} />
          <div className="hint">added samples are confirmed: they gate your runs{parsed.error && <span className="bad"> · params: {parsed.error}</span>}{err && <span className="bad"> · {err}</span>}</div>
        </form>
      )}
      <div className="list">
        {!hasMine && <div className="input-row none"><span className="muted">your input · not stored yet</span></div>}
        {rows.map(row)}
        {!rows.some((e) => e.kind === "sample") && <div className="empty">no samples yet</div>}
      </div>
      {others > 0 && <div className="hint">{others} other {others === 1 ? "input" : "inputs"} stored: in the drawer's picker</div>}
      {declined.length > 0 && (
        <div className="hint declined-head">
          {declined.length} declined{" "}
          <button className="link-btn" aria-expanded={showDeclined} onClick={() => setShowDeclined(!showDeclined)}>{showDeclined ? "[hide]" : "[show]"}</button>
        </div>
      )}
      {showDeclined && declined.length > 0 && (
        <div className="list declined-list">
          {declined.map((d) => (
            <div key={`${d.id}/${d.part ?? 0}`} className="input-row declined" title={d.input}>
              <span className="muted">{declinedLine(d)}</span>
              <button {...sendBtn(pub, "restore a sample", "bring it back: it runs again")} onClick={() => props.onRestore(d)}>[restore]</button>
            </div>
          ))}
        </div>
      )}
      {pub && <div className="hint">public mode: the samples show as fakes · {OFF_TO("add, confirm, decline, edit, delete or restore a sample")}</div>}
    </section>
  );
}

export function InputDrawer(props: {
  api: Api; day: number; id: string; entries: InputEntry[]; samples: Sample[];
  onPick: (id: string) => void; onClose: () => void;
  onConfirm: (s: Sample) => void;
  /** [decline] on a suggested part (asks first). */
  onDecline: (s: Sample) => void;
  /** The editor's save: null when saved, else why not. */
  onEditSample: (id: string, plan: Extract<EditPlan, { kind: "save" }>) => Promise<string | null>;
  /** [drop]: remove the part's answer (asks first); [delete]: the whole sample. */
  onDrop: (s: Sample) => void;
  onDelete: (e: InputEntry) => void;
  onNamed: () => void;
  /** In the inputs tab, in the page (else the overlay drawer). */
  inline?: boolean;
  /** The story's [edit]: open the editor at this part's answer (n: a new request). */
  edit?: { part: number; n: number } | null;
}) {
  const { api, day, id } = props;
  const entry = props.entries.find((e) => e.id === id);
  const [detail, setDetail] = useState<InputDetail | null>(null);
  const [lines, setLines] = useState<InputLine[]>([]);
  const [err, setErr] = useState<string | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const [cell, setCell] = useState<{ line: number; col: number } | null>(null);
  const [cellW, setCellW] = useState(0);
  const measure = useRef<HTMLSpanElement>(null);
  // The sample editor: what it opened with (the whole text from raw), and the part to focus.
  const [editing, setEditing] = useState<{ start: EditFields; part?: number } | null>(null);
  const pub = !!usePublic();

  useEffect(() => {
    let live = true;
    setDetail(null); setLines([]); setErr(null); setNote(null); setCell(null); setEditing(null);
    api.input(day, id, 0, STRETCH).then((d) => { if (live) { setDetail(d); setLines(d.lines); } }, (e) => { if (live) setErr(errText(e)); });
    return () => { live = false; };
  }, [api, day, id]);
  // One cell of the monospace font, for the column under the pointer.
  useLayoutEffect(() => { if (measure.current) setCellW(measure.current.getBoundingClientRect().width / 10); }, [detail]);

  const more = detail ? nextFrom(detail.from, lines.length, detail.total) : null;
  const loadMore = async () => {
    if (more === null || loadingMore) return;
    setLoadingMore(true);
    try {
      const d = await api.input(day, id, more, STRETCH, false);
      setLines((cur) => [...cur, ...d.lines]);
    } catch (e) { setNote({ ok: false, text: errText(e) }); }
    setLoadingMore(false);
  };
  const copy = async (what: "input" | "path") => {
    try {
      const text = what === "path" ? detail?.path ?? "" : await api.inputRaw(day, id);
      await navigator.clipboard.writeText(text);
      setNote({ ok: true, text: what === "path" ? "path copied" : `copied the whole input (${thousands(text.length)} characters)` });
    } catch (e) { setNote({ ok: false, text: `could not copy: ${errText(e)}` }); }
  };

  const st = detail?.stats;
  const mine = props.samples.filter((s) => s.id === id);
  const openEditor = async (part?: number) => {
    if (pub) { setNote({ ok: false, text: OFF_TO("edit a sample") }); return; }
    try {
      const text = await api.inputRaw(day, id);
      setEditing({ start: editStart(text, mine), part });
    } catch (e) { setNote({ ok: false, text: `could not open the editor: ${errText(e)}` }); }
  };
  const editN = props.edit?.n;
  useEffect(() => {
    if (editN !== undefined && entry?.kind === "sample") void openEditor(props.edit?.part);
  }, [editN, id]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <aside className={props.inline ? "input-panel" : "drawer"} role={props.inline ? "region" : "dialog"} aria-label="input">
      <div className="sec-head">
        <span>-- input --</span>
        <span className="keys">
          <button className="link-btn" onClick={() => void copy("input")} disabled={!detail} title="copy the whole input to the clipboard">[copy]</button>
          {" · "}<button className="link-btn" onClick={props.onClose}>[close]</button> <kbd>esc</kbd>
        </span>
      </div>
      <div className="field drawer-pick">
        <select aria-label="entry" value={id} onChange={(e) => props.onPick(e.target.value)}>
          {pickerOrder(props.entries).map((e) => <option key={e.id} value={e.id}>{entryTag(e)} · {entryName(e)}</option>)}
          {!entry && <option value={id}>{id.slice(0, 10)} (gone)</option>}
        </select>
      </div>
      {entry && <Names key={entry.id} entry={entry} save={async (label, owner) => {
        try { await api.inputNames(day, id, label, owner); props.onNamed(); return null; } catch (e) { return errText(e); }
      }} />}
      {detail && <div className="drawer-path"><button className="link-btn" title="click to copy the path" onClick={() => void copy("path")}>{detail.path}</button></div>}
      {note && <div className={`drawer-note ${note.ok ? "ok" : "bad"}`} role="status">{note.text}</div>}
      {entry && entry.kind === "input" && <div className="line drawer-answers muted">{answerFact(1, entry.p1)}<span>{answerFact(2, entry.p2)}</span></div>}
      {entry && entry.kind === "sample" && (
        <div className="list drawer-samples">
          {editing ? (
            <SampleEditor key={id} start={editing.start} focusPart={editing.part} suggested={mine.some((s) => s.provenance === "suggested")}
              onClose={() => setEditing(null)} onSave={(plan) => props.onEditSample(id, plan)} />
          ) : (
            <>
              {mine.map((s) => <SamplePart key={s.part} s={s} onConfirm={props.onConfirm} onDecline={props.onDecline} onDrop={props.onDrop} />)}
              <div className="line">
                <button {...sendBtn(pub, "edit a sample", "its text and expected answers")} onClick={() => void openEditor()}>[edit]</button>
                <button {...sendBtn(pub, "delete a sample", "no longer run, never suggested again; [restore] in the declined list undoes it")} onClick={() => props.onDelete(entry)}>[delete]</button>
              </div>
            </>
          )}
        </div>
      )}
      {err && <div className="bad">{err}</div>}
      {!detail && !err && <div className="empty">loading…</div>}
      {st && (
        <>
          <div className="drawer-shape">{shapeLine(st)}</div>
          <div className="chars">
            {st.chars.map((c) => <span key={c.char} className="chip"><b>{charLabel(c.char)}</b> {thousands(c.count)}</span>)}
          </div>
          <details className="drawer-more">
            <summary>more{st.traps.length > 0 && <span className="warn"> · {st.traps.length} parsing {st.traps.length === 1 ? "trap" : "traps"}</span>}</summary>
            <div className="kv">
              <div><span>grid</span><span>{st.grid ? `${st.grid.w} × ${st.grid.h}` : "no (line lengths differ)"}</span></div>
              {st.grid && st.grid.rare.length > 0 && <div><span>rare (x,y from 0)</span><span>{rareLine(st.grid.rare)}</span></div>}
              <div><span>sections</span><span>{st.sections ? sectionsLine(st.sections.list, st.sections.count) : "one (no blank lines between)"}</span></div>
              <div><span>numbers</span><span>{st.numbers ? numbersLine(st.numbers) : "none"}</span></div>
              <div><span>parsing traps</span><span>{st.traps.length === 0 ? <span className="ok">none found</span> : <span className="warn">{st.traps.join(" · ")}</span>}</span></div>
            </div>
          </details>
        </>
      )}
      {detail && (
        <>
          <div className="snap-head muted">
            <span>lines 1–{thousands(lines.length)} of {thousands(detail.total)}</span>
            <span>{cell ? cellReadout(cell.line, cell.col) : "point at a character for its column"}</span>
          </div>
          <div className="snap" onMouseLeave={() => setCell(null)}>
            <span ref={measure} className="snap-measure" aria-hidden="true">0000000000</span>
            {lines.map((l) => (
              <div className="snap-line" key={l.n}>
                <span className="ln">{l.n}</span>
                <span className="tx" onMouseMove={(e) => {
                  const c = colAt(e.clientX - e.currentTarget.getBoundingClientRect().left, cellW, [...l.text].length);
                  setCell(c === null ? null : { line: l.n, col: c });
                }}>{displayText(l.text)}</span>
                {l.cut && <span className="cut" title={`cut: the line is ${thousands(l.len)} characters`}>…</span>}
              </div>
            ))}
          </div>
          {more !== null && <button className="link-btn snap-more" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? "loading…" : `[more] lines ${more + 1}–${Math.min(more + STRETCH, detail.total)}`}</button>}
        </>
      )}
    </aside>
  );
}

/** Label and owner, editable inline (answers.toml). */
function Names(props: { entry: InputEntry; save: (label: string, owner: string) => Promise<string | null> }) {
  const { entry } = props;
  const pub = !!usePublic(); // the names shown are fakes: editing them would save a fake
  const [ed, setEd] = useState<{ label: string; owner: string; saving: boolean; err: string | null } | null>(null);
  const save = async () => {
    if (!ed || ed.saving) return;
    setEd({ ...ed, saving: true, err: null });
    const e = await props.save(ed.label, ed.owner);
    setEd((cur) => (cur ? (e ? { ...cur, saving: false, err: e } : null) : cur));
  };
  const keys = (e: KeyboardEvent) => {
    if (e.key === "Enter") { e.preventDefault(); void save(); }
    if (e.key === "Escape") { e.preventDefault(); setEd(null); }
  };
  if (!ed) {
    return (
      <div className="line drawer-names">
        <span><span className="muted">label</span> {entry.label || <span className="muted">–</span>}</span>
        <span><span className="muted">owner</span> {entry.owner || <span className="muted">–</span>}</span>
        <button {...sendBtn(pub, "name an input")}
          onClick={() => setEd({ label: entry.label ?? "", owner: entry.owner ?? "", saving: false, err: null })}>[edit]</button>
      </div>
    );
  }
  return (
    <div className="drawer-names editing">
      <div className="line">
        <input aria-label="label" placeholder="label" value={ed.label} autoFocus disabled={ed.saving} autoComplete="off" spellCheck={false}
          onChange={(e) => setEd({ ...ed, label: e.target.value, err: null })} onKeyDown={keys} />
        <input aria-label="owner" placeholder="owner" value={ed.owner} disabled={ed.saving} autoComplete="off" spellCheck={false}
          onChange={(e) => setEd({ ...ed, owner: e.target.value, err: null })} onKeyDown={keys} />
        <button className="link-btn" disabled={ed.saving} onClick={() => void save()}>[save]</button>
        <button className="link-btn" disabled={ed.saving} onClick={() => setEd(null)}>[cancel]</button>
      </div>
      <div className="hint">{ed.saving ? "saving…" : "enter saves · esc cancels · empty clears · written to answers.toml"}{ed.err && <span className="bad"> · {ed.err}</span>}</div>
    </div>
  );
}

/** A sample's part: its facts, [confirm] / [decline] when suggested, and [drop]. */
function SamplePart(props: { s: Sample; onConfirm: (s: Sample) => void; onDecline: (s: Sample) => void; onDrop: (s: Sample) => void }) {
  const { s } = props;
  const pub = !!usePublic();
  const f = sampleFact(s);
  return (
    <div className="line">
      <span className={f.tone}>[{f.tag}]</span>
      <span className="muted">{f.text}</span>
      {s.provenance === "suggested" && <>
        <button {...sendBtn(pub, "confirm a sample")} onClick={() => props.onConfirm(s)}>[confirm]</button>
        <button {...sendBtn(pub, "decline a sample", "not a sample: no longer run, never suggested again")} onClick={() => props.onDecline(s)}>[decline]</button>
      </>}
      <button {...sendBtn(pub, "drop a sample's answer", "remove this part's answer: the sample is no longer run for it (remembered)")} onClick={() => props.onDrop(s)}>[drop]</button>
    </div>
  );
}

/**
 * The sample editor: its text (exact newlines; stored with one final
 * newline) and each part's expected answer. New text is saved as a new
 * sample and this one goes out (sampleedit.ts editPlan).
 */
function SampleEditor(props: {
  start: EditFields; suggested: boolean; focusPart?: number;
  onSave: (plan: Extract<EditPlan, { kind: "save" }>) => Promise<string | null>; onClose: () => void;
}) {
  const pub = !!usePublic(); // the text and answers shown are fakes: saving them would save the fakes
  const [cur, setCur] = useState<EditFields>(props.start);
  const [err, setErr] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const save = async () => {
    if (saving) return;
    if (pub) { setErr(OFF_TO("edit a sample")); return; }
    const plan = editPlan(props.start, cur, props.suggested);
    if (plan.kind === "none") { props.onClose(); return; }
    if (plan.kind === "error") { setErr(plan.why); return; }
    setSaving(true); setErr(null);
    const e = await props.onSave(plan);
    setSaving(false);
    if (e) setErr(e); else props.onClose();
  };
  const keys = (e: KeyboardEvent) => {
    if (e.key === "Escape") { e.preventDefault(); props.onClose(); }
    // In a textarea enter is a newline: ctrl+enter saves there.
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey || (e.target as HTMLElement).tagName === "INPUT")) { e.preventDefault(); void save(); }
  };
  const set = (k: keyof EditFields) => (e: { target: { value: string } }) => { setCur({ ...cur, [k]: e.target.value }); setErr(null); };
  const setParams = (k: "params1" | "params2") => (v: string) => { setCur({ ...cur, [k]: v }); setErr(null); };
  const both = !!cur.p1.trim() && !!cur.p2.trim();
  const shared = paramsShared(cur);
  const paramsErr = editParams(cur).error;
  // Unticking "same" starts part 2 from the shared params, so nothing typed is lost.
  const tick = (on: boolean) => { setCur({ ...cur, same: on, params2: on ? cur.params2 : cur.params1 }); setErr(null); };
  return (
    <div className="sample-edit sample-editor" onKeyDown={keys}>
      <label className="field-label" htmlFor="sample-edit-text">sample input</label>
      <textarea id="sample-edit-text" value={cur.text} onChange={set("text")} rows={Math.min(16, Math.max(4, cur.text.split("\n").length + 1))}
        spellCheck={false} disabled={saving} autoFocus={!props.focusPart} />
      <div className="field">
        <span className="muted">part 1</span>
        <input aria-label="expected answer of part 1" placeholder="none" value={cur.p1} onChange={set("p1")} disabled={saving}
          autoComplete="off" spellCheck={false} autoFocus={props.focusPart === 1} />
        <span className="muted">part 2</span>
        <input aria-label="expected answer of part 2" placeholder="none" value={cur.p2} onChange={set("p2")} disabled={saving}
          autoComplete="off" spellCheck={false} autoFocus={props.focusPart === 2} />
        <button className="link-btn" disabled={saving} onClick={() => void save()}>[save]</button>
        <button className="link-btn" disabled={saving} onClick={props.onClose}>[cancel]</button>
      </div>
      {both && (
        <label className="params-same muted">
          <input type="checkbox" checked={cur.same} disabled={saving} onChange={(e) => tick(e.target.checked)} /> same params for both parts
        </label>
      )}
      {shared
        ? <ParamsField id="sample-edit-params" label="params (both parts)" value={cur.params1} onChange={setParams("params1")} disabled={saving} />
        : <>
          {cur.p1.trim() && <ParamsField id="sample-edit-params1" label="part 1 params" value={cur.params1} onChange={setParams("params1")} disabled={saving} />}
          {cur.p2.trim() && <ParamsField id="sample-edit-params2" label="part 2 params" value={cur.params2} onChange={setParams("params2")} disabled={saving} />}
        </>}
      <div className="hint">{saving ? "saving…" : `enter (ctrl+enter in the text) saves · ${editHint(props.start, cur)}`}{paramsErr && <span className="bad"> · {paramsErr}</span>}{err && err !== paramsErr && <span className="bad"> · {err}</span>}</div>
    </div>
  );
}

/**
 * A part's params: the constants the example uses in place of the real
 * puzzle's, one "name = value" per line (sampleparams.ts parseParams),
 * passed to the part's runs as AOC_PARAM_<NAME>. Real inputs never get any.
 */
function ParamsField(props: { id: string; label: string; value: string; onChange: (v: string) => void; disabled?: boolean }) {
  return (
    <div className="params-field">
      <label className="field-label" htmlFor={props.id}>{props.label} <span className="muted">· one name = value per line · the run gets AOC_PARAM_NAME</span></label>
      <textarea id={props.id} value={props.value} onChange={(e) => props.onChange(e.target.value)} disabled={props.disabled}
        rows={Math.min(6, Math.max(1, props.value.split("\n").length))} placeholder="steps = 6" spellCheck={false} autoComplete="off" />
    </div>
  );
}
