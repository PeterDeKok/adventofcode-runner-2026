// The day view's inputs card (your input and the samples, one row each) and
// the input drawer: one stored entry (your input, a hand-placed one, a
// sample) with facts about its text and a snapshot of its lines.
// The logic is in inputsmodel.ts; this file only draws it.
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import type { Api, InputDetail, InputEntry, InputLine, Sample } from "./api";
import {
  answerFact, cardEntries, cellReadout, charLabel, colAt, displayText, entryName, entryTag, nextFrom, numbersLine,
  pickerOrder, rareLine, sampleFact, sectionsLine, shapeLine, thousands,
} from "./inputsmodel";
import { editAction, editHint } from "./sampleedit";
import { OFF_TO } from "./publicmode";
import { sendBtn, usePublic } from "./publicview";

/** Lines per stretch of the snapshot ([more] loads the next). */
const STRETCH = 50;

const errText = (e: unknown) => String(e instanceof Error ? e.message : e);

/**
 * The inputs card: your input first, then the samples, one compact row each
 * (label, answers / each part's result). A row opens the drawer, which also
 * has the other stored inputs, and sample [edit] / [drop].
 */
export function InputsCard(props: {
  entries: InputEntry[]; samples: Sample[]; part: number; open: string | null;
  onOpen: (id: string) => void; onConfirm: (s: Sample) => void;
  onAdd: (part: number, input: string, answer: string) => Promise<string | null>;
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
  const [err, setErr] = useState<string | null>(null);
  const pf = props.prefill;
  useEffect(() => {
    if (!pf || pub) return;
    setAdding(true); setInput(pf.input); setAnswer(pf.answer); setAddPart(pf.part); setErr(null);
  }, [pf?.n]); // eslint-disable-line react-hooks/exhaustive-deps
  const add = async () => {
    if (pub) { setErr(OFF_TO("add a sample")); return; }
    const e = await props.onAdd(addPart, input, answer);
    setErr(e);
    if (!e) { setAdding(false); setInput(""); setAnswer(""); }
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
        ) : parts.length === 0 ? <span className="muted">no expected answers: not run</span> : parts.map((s) => {
          const f = sampleFact(s);
          return (
            <span key={s.part} className={`fact${s.part === props.part ? "" : " other"}`}>
              <span className={f.tone}>[{f.tag}]</span> <span className="muted">{f.text}</span>
              {s.provenance === "suggested" && <> <button {...sendBtn(pub, "confirm a sample")} onClick={(ev) => { stop(ev); props.onConfirm(s); }}>[confirm]</button>{cTarget && s.id === cTarget.id && s.part === cTarget.part && <> <kbd>c</kbd></>}</>}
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
            <button className="primary" disabled={!input.trim() || !answer.trim()}>[add]</button>
          </div>
          <div className="hint">added samples are confirmed: they gate your runs{err && <span className="bad"> · {err}</span>}</div>
        </form>
      )}
      <div className="list">
        {!hasMine && <div className="input-row none"><span className="muted">your input · not stored yet</span></div>}
        {rows.map(row)}
        {!rows.some((e) => e.kind === "sample") && <div className="empty">no samples yet</div>}
      </div>
      {others > 0 && <div className="hint">{others} other {others === 1 ? "input" : "inputs"} stored: in the drawer's picker</div>}
      {pub && <div className="hint">public mode: the samples show as fakes · {OFF_TO("add, confirm, edit or drop a sample")}</div>}
    </section>
  );
}

export function InputDrawer(props: {
  api: Api; day: number; id: string; entries: InputEntry[]; samples: Sample[];
  onPick: (id: string) => void; onClose: () => void;
  onConfirm: (s: Sample) => void;
  // [edit]: confirm with this answer (null: saved, else why not); [drop]: remove the part's answer.
  onEdit: (s: Sample, answer: string) => Promise<string | null>;
  onDrop: (s: Sample) => void;
  onNamed: () => void;
  /** In the inputs tab, in the page (else the overlay drawer). */
  inline?: boolean;
  /** The story's [edit]: open this part's edit box (n: a new request). */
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

  useEffect(() => {
    let live = true;
    setDetail(null); setLines([]); setErr(null); setNote(null); setCell(null);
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
          {mine.length === 0 ? <div className="empty">no expected answers: this sample is not run</div>
            : mine.map((s) => <SamplePart key={s.part} s={s} onConfirm={props.onConfirm} onEdit={props.onEdit} onDrop={props.onDrop}
              start={props.edit?.part === s.part ? props.edit.n : undefined} />)}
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

/** A sample's part: its facts, [confirm] when suggested, and [edit] / [drop]. */
function SamplePart(props: {
  s: Sample; onConfirm: (s: Sample) => void;
  onEdit: (s: Sample, answer: string) => Promise<string | null>; onDrop: (s: Sample) => void;
  /** A request to open the edit box (the story's [edit]). */
  start?: number;
}) {
  const { s } = props;
  const pub = !!usePublic(); // the expected answer shown is a fake: saving it would save the fake
  const [ed, setEd] = useState<{ value: string; err: string | null; saving: boolean } | null>(null);
  useEffect(() => {
    if (props.start !== undefined && !pub) setEd({ value: s.expected, err: null, saving: false });
  }, [props.start]); // eslint-disable-line react-hooks/exhaustive-deps
  const f = sampleFact(s);
  const save = async () => {
    if (!ed || ed.saving) return;
    if (pub) { setEd({ ...ed, err: OFF_TO("edit a sample") }); return; }
    const act = editAction(s, ed.value);
    if (!act) { setEd(null); return; }
    setEd({ ...ed, saving: true, err: null });
    const e = await props.onEdit(s, act === "save" ? ed.value.trim() : "");
    setEd((cur) => (cur ? (e ? { ...cur, saving: false, err: e } : null) : cur));
  };
  if (ed) {
    // Typing here never reaches the normal-mode keys (App ignores keys
    // aimed at an input); enter and esc are handled by the box itself.
    return (
      <div className="sample-edit">
        <div className="line">
          <span className={f.tone}>[{f.tag}]</span>
          <span>part {s.part}</span>
          <span className="muted">expected</span>
          <input aria-label={`expected answer of sample ${s.index} part ${s.part}`} value={ed.value} autoFocus disabled={ed.saving}
            autoComplete="off" spellCheck={false}
            onChange={(e) => setEd({ ...ed, value: e.target.value, err: null })}
            onKeyDown={(e) => {
              if (e.key === "Enter") { e.preventDefault(); void save(); }
              if (e.key === "Escape") { e.preventDefault(); setEd(null); }
            }} />
          <button className="link-btn" disabled={ed.saving} onClick={() => void save()}>[save]</button>
          <button className="link-btn" disabled={ed.saving} onClick={() => setEd(null)}>[cancel]</button>
        </div>
        <div className="hint">{ed.saving ? "saving…" : editHint(s)}{ed.err && <span className="bad"> · {ed.err}</span>}</div>
      </div>
    );
  }
  return (
    <div className="line">
      <span className={f.tone}>[{f.tag}]</span>
      <span className="muted">{f.text}</span>
      {s.provenance === "suggested" && <button {...sendBtn(pub, "confirm a sample")} onClick={() => props.onConfirm(s)}>[confirm]</button>}
      <button {...sendBtn(pub, "edit a sample", "correct the expected answer")} onClick={() => setEd({ value: s.expected, err: null, saving: false })}>[edit]</button>
      <button {...sendBtn(pub, "drop a sample's answer", "remove this part's answer: the sample is no longer run for it")} onClick={() => props.onDrop(s)}>[drop]</button>
    </div>
  );
}
