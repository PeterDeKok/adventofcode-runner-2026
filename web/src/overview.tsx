import { useState } from "react";
import type { BoxStats, PartTime, Solve, YearOverview } from "./api";
import { solveCell } from "./solvetime";
import { duration } from "./format";
import { timeMark } from "./determinism";
import { catchUpLabel, commitMark } from "./commitflow";

// Validated dark categorical slots (dataviz reference palette): part 1, part 2.
const PART = ["#3987e5", "#d95926"];
const ALL = "#8a8aa0";

/** One line above the calendar: stars, total, median, slowest; opens the overview. */
export function YearStrip(props: { v: YearOverview; open: boolean; onToggle: () => void; onCatchUp: () => void }) {
  const { v } = props;
  const catchUp = catchUpLabel(v);
  const all = v.all;
  return (
    <div className="year-strip">
      <span><span className="star">★ {v.stars}</span><span className="muted">/{v.stars_max}</span></span>
      {all ? (
        <>
          <span>total <b>{duration(all.total)}</b></span>
          <span>median <b>{duration(all.median)}</b></span>
          {v.slowest && <span>slowest <b>d{String(v.slowest.day).padStart(2, "0")}p{v.slowest.part}</b> {duration(v.slowest.ns)}</span>}
          <span className="muted">{v.benchmarked}/{v.times.length} benchmarked{v.untimed.length ? ` · ${v.untimed.length} solved without a run` : ""}</span>
        </>
      ) : (
        <span className="muted">{v.stars ? "no correct runs yet" : "no stars yet"}</span>
      )}
      <button className="link-btn" onClick={props.onToggle}>[{props.open ? "hide overview" : "overview"}]</button> <kbd>o</kbd>
      {catchUp && <button className="link-btn" title="aoc commit -all: a commit per day for every solved part without a solution commit" onClick={props.onCatchUp}>{catchUp}</button>}
    </div>
  );
}

const decades = (lo: number, hi: number) => {
  const out: number[] = [];
  for (let e = Math.floor(Math.log10(lo)); e <= Math.ceil(Math.log10(hi)); e++) out.push(10 ** e);
  return out;
};

/** Box plots per part on a log axis, every part a dot; then a table per day with solve times and runtimes. */
export function YearOverviewPanel(props: { v: YearOverview; onPick: (day: number) => void }) {
  const { v } = props;
  const solves = v.solves ?? [];
  if (!v.all && solves.length === 0) return <div className="year-panel empty">No timed parts yet: runs of solved parts (or benchmarks) appear here.</div>;
  const byDay = new Map<number, { p1?: PartTime; p2?: PartTime; s1?: Solve; s2?: Solve }>();
  const entry = (d: number) => { const e = byDay.get(d) ?? {}; byDay.set(d, e); return e; };
  for (const t of [...v.times, ...v.untimed]) {
    const e = entry(t.day);
    if (t.part === 1) e.p1 = t; else e.p2 = t;
  }
  for (const s of solves) {
    const e = entry(s.day);
    if (s.part === 1) e.s1 = s; else e.s2 = s;
  }
  const cell = (t?: PartTime) => !t ? <td className="num muted">–</td>
    : t.ns === 0 ? <td className="num muted" title="solved, but no correct run or benchmark here">solved, no run</td>
    : <td className="num nowrap">{duration(t.ns)} <span className={t.nondeterministic ? "warn" : "muted"} title={timeMark(t).title}>{timeMark(t).mark}</span></td>;
  const solveTd = (s?: Solve) => {
    if (!s) return <td className="num muted">–</td>;
    const c = solveCell(s);
    return <td className="num nowrap" title={c.title}>{c.official} <span className="muted">· {c.yours}</span>{c.rank && <span className="muted"> {c.rank}</span>}</td>;
  };
  return (
    <div className="year-panel">
      {v.all ? <RuntimeChart v={v} onPick={props.onPick} /> : <div className="chart muted">No timed parts yet: runs of solved parts (or benchmarks) appear here.</div>}
      <div className="table-wrap year-days">
        <table className="runs">
          <thead>
            <tr><th></th><th className="num" colSpan={2}>solve time · yours</th><th className="num" colSpan={2}>runtime</th>{v.commits && <th colSpan={2}>commit</th>}</tr>
            <tr><th>day</th><th className="num">part 1</th><th className="num">part 2</th><th className="num">part 1</th><th className="num">part 2</th>{v.commits && <><th>p1</th><th>p2</th></>}</tr>
          </thead>
          <tbody>
            {[...byDay.entries()].sort((a, b) => a[0] - b[0]).map(([d, e]) => (
              <tr key={d} onClick={() => props.onPick(d)} style={{ cursor: "pointer" }}>
                <td>{String(d).padStart(2, "0")}</td>{solveTd(e.s1)}{solveTd(e.s2)}{cell(e.p1)}{cell(e.p2)}
                {v.commits && [1, 2].map((p) => {
                  const s = v.commits![d - 1];
                  const m = commitMark(s, p);
                  return <td key={p} className={m === "~" ? "warn" : m === "–" ? "muted" : undefined} title={s?.parts[p - 1] || "not committed"}>{m}</td>;
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="note">
        solve time: unlock to star · yours: from when you started the day (— not recorded){solves.some((s) => s.rank) ? " · #: your place on the private leaderboard" : ""}
        {v.rank_why && <span title={v.rank_why}> · no leaderboard rank: {v.rank_why}</span>}
        {v.commits && <><br />commit: ✓ a solution commit in git · ~ the day's code changed since · – not committed</>}
        <br />b: your benchmark median (≈: gate failed, not comparable{v.times.some((t) => t.nondeterministic) ? "; !: unreliable, its runs printed different answers" : ""}) · r: fastest correct run · main solution, your input
      </div>
    </div>
  );
}

/** The runtime box plots (log axis); hover a dot for its day, click to open it. */
function RuntimeChart(props: { v: YearOverview; onPick: (day: number) => void }) {
  const { v } = props;
  const [hover, setHover] = useState<PartTime | null>(null);
  const all = v.all!;
  const rows: { label: string; box: BoxStats | null; color: string; pts: PartTime[] }[] = [
    { label: "part 1", box: v.part1, color: PART[0], pts: v.times.filter((t) => t.part === 1) },
    { label: "part 2", box: v.part2, color: PART[1], pts: v.times.filter((t) => t.part === 2) },
    { label: "all", box: all, color: ALL, pts: [] },
  ];
  const ticks = decades(all.min, all.max);
  const lo = Math.log10(ticks[0]), hi = Math.log10(ticks[ticks.length - 1]) || lo + 1;
  const W = 760, L = 64, R = 16, RH = 44, T = 8, H = T + rows.length * RH + 24;
  const sx = (ns: number) => L + ((Math.log10(Math.max(ns, 1)) - lo) / (hi - lo || 1)) * (W - L - R);
  return (
    <div className="chart">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`runtime distribution per part, ${v.year}`}>
        {ticks.map((tk) => (
          <g key={tk}>
            <line x1={sx(tk)} x2={sx(tk)} y1={T} y2={H - 22} className="grid" />
            <text x={sx(tk)} y={H - 8} textAnchor="middle" className="axis">{duration(tk)}</text>
          </g>
        ))}
        {rows.map((row, i) => {
          const y = T + i * RH + RH / 2;
          const b = row.box;
          return (
            <g key={row.label}>
              <text x={L - 8} y={y + 4} textAnchor="end" className="label">{row.label}</text>
              {b && (
                <g>
                  <line x1={sx(b.min)} x2={sx(b.max)} y1={y} y2={y} stroke={row.color} strokeWidth={2} />
                  <rect x={sx(b.q1)} y={y - 9} width={Math.max(2, sx(b.q3) - sx(b.q1))} height={18} rx={3}
                    fill={row.color} fillOpacity={0.25} stroke={row.color} strokeWidth={2} />
                  <line x1={sx(b.median)} x2={sx(b.median)} y1={y - 9} y2={y + 9} stroke="var(--bright)" strokeWidth={2} />
                </g>
              )}
              {row.pts.map((t) => (
                <circle key={`${t.day}-${t.part}`} cx={sx(t.ns)} cy={y + ((t.day * 7) % 13) - 6} r={hover === t ? 6 : 4}
                  fill={row.color} stroke="var(--panel)" strokeWidth={2} style={{ cursor: "pointer" }}
                  onMouseEnter={() => setHover(t)} onMouseLeave={() => setHover(null)} onClick={() => props.onPick(t.day)} />
              ))}
            </g>
          );
        })}
      </svg>
      <div className="tip">
        {hover
          ? <>day {hover.day} part {hover.part}: <b>{duration(hover.ns)}</b> · {timeMark(hover).title} (click to open the day)</>
          : <span className="muted">box: middle half · line: median · whiskers: fastest to slowest · log scale · hover a dot for its day</span>}
      </div>
      <div className="kv year-kv">
        {rows.filter((r) => r.box).map((r) => (
          <div key={r.label}><span>{r.label}</span><span>n {r.box!.n} · median {duration(r.box!.median)} · total {duration(r.box!.total)} · {duration(r.box!.min)}–{duration(r.box!.max)}</span></div>
        ))}
      </div>
    </div>
  );
}
