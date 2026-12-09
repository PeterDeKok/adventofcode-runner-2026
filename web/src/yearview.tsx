// The year overview view (36): replaces the old o panel. Under the
// calendar blocks: a one-line strip about the year, then one table whose
// box plots and per-day bars share a log axis (1 ms to 10 s).
import { useEffect, useRef } from "react";
import type { BoxStats, DayTile, PartTime, Solve, UnlockRef, YearOverview } from "./api";
import { duration, pad2 } from "./format";
import { timeMark } from "./determinism";
import { boxTimingMark } from "./timingmark";
import { catchUpLabel } from "./commitflow";
import { solveCell } from "./solvetime";
import {
  aggregate, axisPos, basisText, dayList, dayRows, langTile, logAxis, shortSolve, solveBasis, stripNext, tickLabel, tileStyle,
  uncommittedDays, type Agg, type DayRow,
} from "./yearmodel";

// Validated dark categorical slots (dataviz reference palette): part 1, part 2; all in the muted grey.
const PART = ["#3987e5", "#d95926"];
const ALL = "#8a8aa0";

const pct = (x: number) => `${(x * 100).toFixed(2)}%`;

export interface YearViewProps {
  v: YearOverview;
  days: DayTile[];
  currentYear: number; // the event's current year: solve times from unlock there, from your start before
  next?: UnlockRef; // the shown year's next unlock
  now: number;
  day: number; // the highlighted day (j / k), the calendar's current block
  onOpen: (day: number) => void; // the day view of a day
  onCatchUp: () => void;
}

export function YearView(props: YearViewProps) {
  const { v } = props;
  const basis = solveBasis(v.year, props.currentYear);
  const rows = dayRows(v, props.days, basis);
  return (
    <div className="yearview">
      <YearStrip {...props} rows={rows} />
      <YearTable {...props} rows={rows} />
    </div>
  );
}

/** The year in one line: stars with the gold bar, median solve times, runtimes, what is next, what is uncommitted, [open]. */
function YearStrip(props: YearViewProps & { rows: DayRow[] }) {
  const { v, rows } = props;
  const basis = solveBasis(v.year, props.currentYear);
  const unc = uncommittedDays(rows);
  const next = stripNext({ days: props.days, next: props.next, now: props.now, uncommitted: unc });
  const s1 = aggregate(rows.map((r) => r.solve[0])), s2 = aggregate(rows.map((r) => r.solve[1]));
  const catchUp = catchUpLabel(v);
  const fill = v.stars_max ? v.stars / v.stars_max : 0;
  const uncText = `${unc.length} uncommitted`;
  return (
    <div className="ystrip" role="group" aria-label={`year ${v.year}`}>
      <span className="ys-year">{v.year}</span>
      <span className="ys-sec" title={`${v.stars} of ${v.stars_max} stars`}>
        <span className="gold">★ {v.stars}/{v.stars_max}</span>
        <span className="ys-bar" aria-hidden="true"><i style={{ width: pct(fill) }} /></span>
      </span>
      <span className="ys-sec" title={`solved in (median): ${basisText(basis)}`}>
        <span className="ys-long">solved in </span>p1 <b>{shortSolve(s1?.median ?? null)}</b> · p2 <b>{shortSolve(s2?.median ?? null)}</b>
      </span>
      <span className="ys-sec" title="runtime: total · median of every solved part's time">
        <span className="ys-long">runtime </span>{v.all ? <><b>{duration(v.all.total)}</b> · <b>{duration(v.all.median)}</b><TimingMarkSpan b={v.all} /></> : <span className="muted">no timed parts</span>}
      </span>
      <span className="ys-sec ys-next">
        next{" "}
        <span className={next.done ? "gold" : "bright"}>
          <span className="ys-long">{next.long}</span><span className="ys-short">{next.short}</span>
        </span>
        {next.time && <span className="ok" role="timer"> {next.time}</span>}
        {v.commits === null ? <span className="muted"> · no git repo</span>
          : unc.length > 0 ? (
            <>
              {" · "}
              {v.uncommitted > 0
                ? <button className="link-btn warn" onClick={props.onCatchUp} title={`aoc commit -all: ${catchUp.replace(/^\[|\]$/g, "")} (a commit per day); days changed since their commit are committed from the day (C)`}>{uncText}</button>
                : <span className="warn" title="changed since their commit: commit them from the day (C)">{uncText}</span>}
              {next.done && <span className="muted"> {dayList(unc)}</span>}
            </>
          ) : catchUp ? <> · <button className="link-btn" onClick={props.onCatchUp}>{catchUp}</button></>
          : <span className="muted"> · all committed</span>}
      </span>
      <span className="ys-act">
        <button className="primary ys-open" disabled={next.day === null} onClick={() => { if (next.day !== null) props.onOpen(next.day); }}
          title={next.day === null ? "nothing left to open: every star, every day committed" : `open day ${next.day}`}>[open]</button>
      </span>
    </div>
  );
}

function Stars({ n, locked }: { n: number; locked: boolean }) {
  return (
    <span className={locked ? "dimstar" : undefined}>
      <span className="gold">{"*".repeat(locked ? 0 : n)}</span>
      <span className="dimstar">{"*".repeat(locked ? 2 : 2 - n)}</span>
    </span>
  );
}

function Lang({ exec }: { exec: string }) {
  const t = langTile(exec);
  if (!t) return <span className="muted" title="no code for this day yet">–</span>;
  return <span className="lang" title={t.title} style={t.rgb ? tileStyle(t.rgb) : undefined}>{t.label}</span>;
}

function solveTitle(s: Solve | undefined, secs: number | null, basis: ReturnType<typeof solveBasis>): string | undefined {
  if (!s) return undefined;
  const c = solveCell(s);
  return `${c.title}${secs === null ? " · not recorded from your start for this day" : ""} · shown: ${basisText(basis)}`;
}

function TimeCell({ t }: { t?: PartTime }) {
  if (!t) return <td className="num muted">–</td>;
  if (t.ns === 0) return <td className="num muted" title="solved, but no correct run or benchmark here">no run</td>;
  const m = timeMark(t);
  return <td className="num" title={m.title}>{duration(t.ns)}{m.mark === "b≈" && <span className="warn"> ≈</span>}{m.older && <span className="muted"> °</span>}</td>;
}

/** The axis' decade lines, behind the bars and boxes of a cell. */
function Grid({ ticks, ax }: { ticks: number[]; ax: { lo: number; hi: number } }) {
  return <>{ticks.map((tk) => <span key={tk} className="yo-grid" style={{ left: pct(axisPos(tk, ax)) }} />)}</>;
}

/** ⏱ after times that are all solve times; a warning ~ when solve and process times are added together. */
function TimingMarkSpan({ b }: { b: BoxStats | null }) {
  const m = boxTimingMark(b);
  return m && <span className={m.quiet ? "muted" : "warn"} title={m.title}> {m.mark}</span>;
}

function BoxRow(props: { label: string; box: BoxStats | null; color: string; pts: PartTime[]; ax: { lo: number; hi: number; ticks: number[] }; onOpen: (d: number) => void }) {
  const { box: b, ax } = props;
  return (
    <tr className="bprow">
      <td colSpan={7} className="lbl">
        {b ? <><b>{props.label}</b> · n {b.n} · median {duration(b.median)} · total {duration(b.total)}<TimingMarkSpan b={b} /></> :<><b>{props.label}</b> <span className="muted">· no timed parts</span></>}
      </td>
      <td className="barcell">
        <div className="yo-plot">
          <Grid ticks={ax.ticks} ax={ax} />
          {b && (
            <>
              <span className="yo-whisker" style={{ left: pct(axisPos(b.min, ax)), width: pct(axisPos(b.max, ax) - axisPos(b.min, ax)), background: props.color }} />
              <span className="yo-box" style={{ left: pct(axisPos(b.q1, ax)), width: pct(axisPos(b.q3, ax) - axisPos(b.q1, ax)), borderColor: props.color, background: `${props.color}40` }} />
              <span className="yo-median" style={{ left: pct(axisPos(b.median, ax)) }} />
            </>
          )}
          {props.pts.map((t) => (
            <button key={`${t.day}-${t.part}`} className="yo-dot" aria-label={`day ${t.day} part ${t.part}: ${duration(t.ns)}`}
              title={`day ${t.day} part ${t.part}: ${duration(t.ns)} · ${timeMark(t).title} (click: open the day)`}
              style={{ left: pct(axisPos(t.ns, ax)), top: `${3 + ((t.day * 7) % 11)}px`, background: props.color }}
              onClick={() => props.onOpen(t.day)} />
          ))}
        </div>
      </td>
      <td colSpan={3} />
    </tr>
  );
}

function AggRow(props: { label: string; pick: (a: Agg) => number; s: (Agg | null)[]; t: (Agg | null)[]; runs: Agg | null; total?: boolean }) {
  const solve = (a: Agg | null) => <td className="num">{props.total || !a ? "" : shortSolve(props.pick(a))}</td>;
  const rt = (a: Agg | null) => <td className="num">{a ? duration(props.pick(a)) : "–"}</td>;
  return (
    <tr className="aggrow">
      <td colSpan={3} className="muted">{props.label}</td>
      {solve(props.s[0])}{solve(props.s[1])}{rt(props.t[0])}{rt(props.t[1])}
      <td />
      <td className="num">{props.runs ? Math.round(props.pick(props.runs)) : "–"}</td>
      <td colSpan={2} />
    </tr>
  );
}

function YearTable(props: YearViewProps & { rows: DayRow[] }) {
  const { v, rows } = props;
  const basis = solveBasis(v.year, props.currentYear);
  const ax = logAxis(v.times.map((t) => t.ns));
  const hl = useRef<HTMLTableRowElement>(null);
  const first = useRef(true);
  // j / k keep the highlighted row in view; opening the overview never scrolls.
  useEffect(() => {
    if (first.current) { first.current = false; return; }
    hl.current?.scrollIntoView({ block: "nearest" });
  }, [props.day]);
  const s = [0, 1].map((i) => aggregate(rows.map((r) => r.solve[i])));
  const t = [0, 1].map((i) => aggregate(rows.map((r) => r.time[i]?.ns || null)));
  const runs = aggregate(rows.map((r) => r.runs || null));
  const ticks = ax.ticks;
  return (
    <div className="table-wrap">
      <table className="yo">
        <thead>
          <tr className="grp">
            <th colSpan={3} />
            <th colSpan={2} className="num" title={`solved in: ${basisText(basis)}`}>solved in · from {basis === "unlock" ? "unlock" : "start"}</th>
            <th colSpan={2} className="num">runtime</th>
            <th className="barcell">
              <div className="ticks">
                {ticks.map((tk, i) => (
                  <span key={tk} className={i === 0 ? "first" : i === ticks.length - 1 ? "last" : undefined} style={{ left: pct(axisPos(tk, ax)) }}>{tickLabel(tk)}</span>
                ))}
              </div>
            </th>
            <th colSpan={3} />
          </tr>
          <tr>
            <th>day</th><th>lang</th><th>★</th>
            <th className="num">p1</th><th className="num">p2</th><th className="num">p1</th><th className="num">p2</th>
            <th className="barcell yo-legend"><i className="sw" style={{ background: PART[0] }} />part 1 <i className="sw" style={{ background: PART[1] }} />part 2</th>
            <th className="num">runs</th><th>bench</th><th>commit</th>
          </tr>
        </thead>
        <tbody>
          <BoxRow label="part 1" box={v.part1} color={PART[0]} pts={v.times.filter((x) => x.part === 1)} ax={ax} onOpen={props.onOpen} />
          <BoxRow label="part 2" box={v.part2} color={PART[1]} pts={v.times.filter((x) => x.part === 2)} ax={ax} onOpen={props.onOpen} />
          <BoxRow label="all" box={v.all} color={ALL} pts={[]} ax={ax} onOpen={props.onOpen} />
          <tr className="bpnote">
            <td colSpan={7} />
            <td className="barcell muted">box: middle half · line: median · whiskers: fastest to slowest · a dot per day</td>
            <td colSpan={3} />
          </tr>
        </tbody>
        <tbody>
          {rows.map((r) => (
            <tr key={r.day} ref={r.day === props.day ? hl : undefined} className={`dayrow${r.day === props.day ? " hl" : ""}${r.locked ? " yo-locked" : ""}`}
              onClick={() => props.onOpen(r.day)} aria-current={r.day === props.day ? "true" : undefined}>
              <td>{pad2(r.day)}</td>
              <td><Lang exec={r.lang} /></td>
              <td><Stars n={r.stars} locked={r.locked} /></td>
              {[0, 1].map((i) => (
                <td key={i} className="num" title={solveTitle(r.solves[i], r.solve[i], basis)}>{r.solves[i] ? shortSolve(r.solve[i]) : <span className="muted">–</span>}</td>
              ))}
              <TimeCell t={r.time[0]} /><TimeCell t={r.time[1]} />
              <td className="barcell">
                <div className="bars">
                  <Grid ticks={ticks} ax={ax} />
                  {[0, 1].map((i) => {
                    const x = r.time[i];
                    return x && x.ns > 0 ? <i key={i} className={`b${i + 1}`} style={{ width: `max(2px, ${pct(axisPos(x.ns, ax))})` }} /> : null;
                  })}
                </div>
              </td>
              <td className="num">{r.runs || <span className="muted">–</span>}</td>
              <td className={r.bench ? "ok" : "muted"} title={r.bench ? "a benchmark of the solved code exists" : "no benchmark yet (b on the day)"}>{r.bench ? "✓" : "–"}</td>
              <td className={r.commit === "✓" ? "ok" : r.commit === "~" ? "warn" : "muted"}
                title={r.commit === null ? "no git repo" : r.commit === "✓" ? "committed" : r.commit === "~" ? "changed since the commit" : r.stars ? "not committed" : "nothing solved"}>
                {r.commit ?? "–"}
              </td>
            </tr>
          ))}
        </tbody>
        <tbody className="agg">
          <AggRow label="min" pick={(a) => a.min} s={s} t={t} runs={runs} />
          <AggRow label="median" pick={(a) => a.median} s={s} t={t} runs={runs} />
          <AggRow label="max" pick={(a) => a.max} s={s} t={t} runs={runs} />
          <AggRow label="total" pick={(a) => a.total} s={s} t={t} runs={runs} total />
        </tbody>
      </table>
      <p className="note yo-note">
        bar: runtime of the code now (your benchmark median, ≈ gate failed, ° older method; else its fastest correct dev run; hover a time for which), log scale: each tick is 10× slower
        {" · "}solved in: {basisText(basis)}{basis === "unlock" ? " (the current year)" : " (a past year; hover for the time from unlock)"}
        {v.rank_why && <span title={v.rank_why}> · no leaderboard rank: {v.rank_why}</span>}
        {" · "}commit: ✓ committed · ~ changed since the commit · – none
        {" · "}bench: a benchmark of the solved code exists · lang: the main solution's executor
        {" · "}<kbd>j</kbd> <kbd>k</kbd> move through the days (blocks and rows together) · <kbd>enter</kbd> opens the day · <kbd>o</kbd> / <kbd>esc</kbd> back
      </p>
    </div>
  );
}
