// The day view's frame: the solve strip (solvestrip.ts has its logic), the
// submit box it opens, and the tabs under it (daytabs.ts).
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { Api, Part, Preview, Problem, UpdateInfo } from "./api";
import { CommandRef } from "./CommandBar";
import { DAY_TABS, type DayTab, type TabLabel } from "./daytabs";
import type { Strip } from "./readystrip";
import type { Item, StripAction, StripModel, Tone } from "./solvestrip";
import { clipped, fitLevel, type FitLevel } from "./stripfit";
import { About, allKeys, GatewayCard, ReadyStrip, SubmitCard } from "./views";
import "./day.css";

const toneClass: Record<Tone, string> = { ok: "ok", bad: "bad", warn: "warn", muted: "muted", ans: "ans", stale: "stale", gold: "gold", link: "", "": "" };

/** A hotkey as shown after an item: "g n" is two keys. */
export function Keys({ k }: { k: string }) {
  return <>{k.split(" ").map((x, i) => <span key={i}>{i > 0 && " "}<kbd>{x}</kbd></span>)}</>;
}

/** Text that shortens when the strip is short of room (the strip never drops an item, it shortens it). */
function Short({ text, short }: { text: string; short?: string }) {
  if (!short || short === text) return <>{text}</>;
  return <><span className="l">{text}</span><span className="s">{short}</span></>;
}

function ItemView({ it, onAction }: { it: Item; onAction: (a: StripAction) => void }) {
  const body = <>{it.stale && <span className="stale-mark" title="from a run on older code">◷ </span>}<Short text={it.text} short={it.short} /></>;
  if (it.action === "edit" && it.tone === "ans") {
    return (
      <span className="ans-edit">
        <span className="ans" title={it.title}>{body}</span>
        <button className="link-btn" title="edit the answer: the submit box" aria-label="edit the answer" onClick={() => onAction("edit")}>✎</button>
      </span>
    );
  }
  if (it.action) {
    return (
      <span className="nowrap">
        <button className={`link-btn ${toneClass[it.tone ?? ""]}`} title={it.title} onClick={() => onAction(it.action!)}>{body}</button>
        {it.key && <> <Keys k={it.key} /></>}
      </span>
    );
  }
  return <span className={toneClass[it.tone ?? ""] || undefined} title={it.title}>{body}{it.key && <> <Keys k={it.key} /></>}</span>;
}

/**
 * The solve strip: one sticky line, `day 07 │ [p1 ★] [p2 ·] p │ sent … │
 * next … │ [submit] s`. Lists that do not fit (wrong answers, problems)
 * open over the page under it, so the strip keeps its height. It fits its
 * width by measurement (stripfit.ts): the full wording, else the short one,
 * else wrong answers folded, else the button group on its own line. Text is
 * never clipped.
 */
export function SolveStrip(props: {
  m: StripModel;
  onPart: (p: number) => void;
  onAction: (a: StripAction) => void;
  onButton: () => void;
  /** The problems behind "⚠ n to fix ▾", with their fixes (readystrip.ts). */
  ready?: Strip | null; busy: boolean; onFix: (p: Problem) => void;
}) {
  const { m } = props;
  const [pop, setPop] = useState<"wrong" | "problems" | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState<FitLevel>(0);
  // Lay the strip out at each fit level in turn, before paint, and keep the
  // lowest where neither the strip nor a segment clips its content. The
  // width comes from the page, not the content, so a level never changes
  // what is measured next: no loop, no flicker.
  const measure = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    const l = fitLevel((lv) => {
      el.dataset.fit = String(lv);
      const boxes = [el, ...Array.from(el.children)].map((b) => ({ scroll: b.scrollWidth, client: b.clientWidth }));
      return !clipped(boxes);
    });
    el.dataset.fit = String(l);
    setFit(l);
  }, []);
  useLayoutEffect(measure, [m, measure]);
  // The strip's height, for what sticks under it (the open run, the tabs),
  // and a new fit when its width changes.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    let width = el.clientWidth;
    const set = () => document.documentElement.style.setProperty("--strip-h", `${el.offsetHeight}px`);
    set();
    const ro = new ResizeObserver(() => {
      if (el.clientWidth !== width) { width = el.clientWidth; measure(); }
      set();
    });
    ro.observe(el);
    return () => { ro.disconnect(); document.documentElement.style.removeProperty("--strip-h"); };
  }, [measure]);
  // A click elsewhere closes an open list.
  useEffect(() => {
    if (!pop) return;
    const close = (e: MouseEvent) => { if (!ref.current?.parentElement?.contains(e.target as Node)) setPop(null); };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [pop]);
  const act = (a: StripAction) => {
    if (a === "problems" || a === "wrong") { setPop((p) => (p === a ? null : a)); return; }
    props.onAction(a);
  };
  const b = m.button;
  const dd = <button className="link-btn dd" onClick={() => act("wrong")} aria-expanded={pop === "wrong"}>{m.wrong.length} wrong ▾</button>;
  return (
    <div className="sstrip-wrap">
      <div className="sstrip" ref={ref} data-fit={fit} role="region" aria-label={`day ${m.day} solve strip`}>
        <div className="seg"><span className="day"><Short text={m.day} short={m.dayShort} /></span></div>
        <div className="seg parts">
          {m.parts.map((p) => (
            <button key={p.part} className={`link-btn pchip${p.on ? " on" : ""}`} onClick={() => props.onPart(p.part)}
              title={p.accepted ? `part ${p.part} accepted: ${p.accepted}` : `part ${p.part}: not solved yet`}>
              [p{p.part} {p.accepted ? <span className="gold">★</span> : <span className="dimstar">·</span>}]
            </button>
          ))}
          <kbd>p</kbd>
        </div>
        <div className="seg sent">
          <span className="lbl">{m.sentLabel}</span>
          {m.wrong.length === 0
            ? m.sent.map((it, i) => <ItemView key={i} it={it} onAction={act} />)
            : m.fold ? dd : (
              <>
                <span className="wl sent-list">
                  {m.wrong.map((w, i) => <span key={i} className="sent-item"><span className="bad">{w.answer}</span> <span className="muted">{w.hint} {w.at}</span></span>)}
                </span>
                <span className="wd">{dd}</span>
              </>
            )}
          {m.marker && <span className="marker"><ItemView it={m.marker} onAction={act} /></span>}
        </div>
        <div className="seg next" title={m.next.map((it) => it.text).join(" ")}>
          <span className="lbl">next</span>
          {m.next.map((it, i) => <ItemView key={i} it={it} onAction={act} />)}
        </div>
        {m.extra.length > 0 && (
          <div className="seg extra">{m.extra.map((it, i) => <ItemView key={i} it={it} onAction={act} />)}</div>
        )}
        <div className="seg end">
          <button className={b.ack ? "primary warn-btn" : "primary"} disabled={b.disabled} title={b.why} onClick={props.onButton}>
            <Short text={b.label} short={b.short} />
          </button>
          <Keys k={b.key} />
        </div>
      </div>
      {pop === "wrong" && m.wrong.length > 0 && (
        <div className="sstrip-pop wrong-pop" role="list" aria-label="wrong answers sent">
          {m.wrong.map((w, i) => [
            <span key={i + "a"} className="bad" role="listitem">{w.answer}</span>,
            <span key={i + "h"} className="muted">{w.hint}</span>,
            <span key={i + "t"} className="muted">{w.at}</span>,
          ])}
        </div>
      )}
      {pop === "problems" && props.ready && props.ready.problems.length > 0 && (
        <div className="sstrip-pop problems-pop">
          <ReadyStrip strip={{ ...props.ready, line: null }} busy={props.busy} onGo={() => undefined} onFix={props.onFix} />
        </div>
      )}
    </div>
  );
}

/**
 * The submit box: the strip's answer, editable, with what the submit card
 * said (where it came from, warnings, hints, cooldown, wrong answers,
 * AoC's bounds). Opened by the answer's ✎; esc closes.
 */
export function SubmitBox(props: {
  part: Part; answer: string; onAnswer: (a: string) => void; onSubmit: () => void; onClose: () => void;
  busy: boolean; now: number; preview: Preview | null; pvKey: string; acked: string | null; onRunAgain?: () => void;
}) {
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label="submit" onMouseDown={(e) => { if (e.target === e.currentTarget) props.onClose(); }}>
      <div className="modal submit-box" onKeyDown={(e) => { if (e.key === "Escape") { e.preventDefault(); props.onClose(); } }}>
        <SubmitCard part={props.part} answer={props.answer} onAnswer={props.onAnswer} onSubmit={props.onSubmit} busy={props.busy} now={props.now}
          preview={props.preview} pvKey={props.pvKey} acked={props.acked} onRunAgain={props.onRunAgain} autoFocus />
        <div className="actions"><button className="ghost-btn" onClick={props.onClose}>[esc] close</button></div>
      </div>
    </div>
  );
}

/**
 * The day tabs: one row, full width. Labels carry a count in tabular digits
 * and every tab has a minimum width, so the row never shifts as counts
 * change. f / F step through them.
 */
export function DayTabs(props: { tab: DayTab; labels: Record<DayTab, TabLabel>; onTab: (t: DayTab) => void }) {
  return (
    <nav className="daytabs" role="tablist" aria-label="day">
      {DAY_TABS.map((t) => {
        const l = props.labels[t];
        return (
          <button key={t} role="tab" aria-selected={props.tab === t} className={`link-btn daytab daytab-${t}${props.tab === t ? " on" : ""}`}
            title={l.title} onClick={() => props.onTab(t)}>
            {t === "keys" ? <><kbd>?</kbd> {l.name}</> : <>{l.name}{l.count && <span className="n"> {l.count}</span>}</>}
          </button>
        );
      })}
      <span className="muted daytabs-keys"><kbd>f</kbd> <kbd>F</kbd></span>
    </nav>
  );
}

/**
 * Every key, the command reference, the gateway and about: the ? keys tab,
 * and the help overlay on the other views.
 */
export function HelpBody(props: {
  api: Api; onPick: (line: string) => void;
  info: UpdateInfo | null; busy: boolean; message: string | null;
  onCheck: () => void; onUpdate: () => void; onRestart: () => void;
}) {
  return (
    <div className="help-body">
      <div className="keygrid">
        {allKeys.map(([k, what]) => [<kbd key={k}>{k}</kbd>, <span key={what}>{what}</span>])}
      </div>
      <div onClick={(e) => e.stopPropagation()}>
        <CommandRef api={props.api} onPick={props.onPick} />
      </div>
      <div style={{ marginTop: 16 }} onClick={(e) => e.stopPropagation()}><GatewayCard api={props.api} /></div>
      <About info={props.info} busy={props.busy} message={props.message} onCheck={props.onCheck} onUpdate={props.onUpdate} onRestart={props.onRestart} />
    </div>
  );
}
