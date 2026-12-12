// The top of the page (36): the header with the year's stats, the year
// line with a thin gold star bar per year, and the calendar blocks
// (one row for the 12-day years, 13 + 12 for 25 days).
import type { CSSProperties } from "react";
import type { DayTile, State, YearOverview, YearRef } from "./api";
import { duration, pad2 } from "./format";
import { calendarColumns, starFill, tileSub } from "./yearmodel";
import { boxTimingMark } from "./timingmark";
import { olderTotal } from "./oldermethod";
import { staleLink } from "./stalemodel";

/** "13.11 s" -> "13.11s": the 960 px header's runtimes. */
const compact = (d: string) => d.replace(" ", "");

type Tab = "mine" | "team" | "settings";
const tabLabel: Record<Tab, string> = { mine: "Mine", team: "Team", settings: "Settings" };

/**
 * Every event year: yours (with stars) bright, the others as placeholders,
 * each over a thin gold bar that fills with its stars. [ and ] step through them.
 */
export function Years(props: { years: YearRef[]; current: number; def: number; onPick: (y: number) => void }) {
  return (
    <nav className="years" aria-label="Event years">
      {props.years.map((y) => (
        <a key={y.year} href={y.year === props.def ? "/" : `/${y.year}`}
          className={`year${y.year === props.current ? " current" : ""}${y.data ? " mine" : ""}`}
          aria-current={y.year === props.current ? "page" : undefined}
          title={y.data ? `${y.stars} of ${y.days * 2} stars` : "nothing stored for this year yet"}
          onClick={(e) => { e.preventDefault(); props.onPick(y.year); }}>
          <span>{y.year}{y.data && <span className="gold"> {y.stars}*</span>}</span>
          <span className="fill" aria-hidden="true"><i style={{ width: `${starFill(y) * 100}%` }} /></span>
        </a>
      ))}
      <span className="muted keys"><kbd>[</kbd> <kbd>]</kbd></span>
    </nav>
  );
}

/** The header: brand, views, the shown year's stars and runtimes with [overview] o, the run mode and the command bar. */
export function Header(props: {
  state: State; tab: Tab; onTab: (t: Tab) => void; onCommand: () => void;
  overview: YearOverview | null; overviewOpen: boolean; onOverview: () => void;
  onStale: () => void; // the "N not current" next to the total opens the stale re-bench's dialog
}) {
  const { state } = props;
  const execs = Object.entries(state.ready.executors).filter(([, ok]) => ok).map(([n]) => n);
  const ov = props.overview && props.overview.year === state.year ? props.overview : null;
  const allMark = boxTimingMark(ov?.all); // ⏱ all solve times; ~ solve and process times mixed
  const olderMark = olderTotal(ov?.times ?? []); // ° some parts are benchmarks of an older method
  const stale = props.tab === "mine" ? staleLink(ov) : null; // Mine only, not on the calendar strip
  // After the runtimes when the year has any, else after the stars: not inside the
  // times only, or it vanishes exactly when nothing is current (no times left).
  const staleBtn = stale && <span>{"\u00a0·\u00a0"}<button className="link-btn warn" title={stale.title} onClick={props.onStale}>{stale.label}</button></span>;
  return (
    <header className="header">
      <div className="brand">
        <span className="logo">aoc<span className="slash">/</span>runner</span>
        <span className="muted">{state.year}</span>
        {state.mode === "test" && <span className="badge-test" title="talking to a fake AoC server">TEST</span>}
      </div>
      <nav className="nav" aria-label="Views">
        {(["mine", "team", "settings"] as const).map((t) => (
          <a key={t} href={t === "mine" ? "/" : `/${t}`} className={props.tab === t ? "current" : undefined}
            aria-current={props.tab === t ? "page" : undefined} title="v switches"
            onClick={(e) => { e.preventDefault(); props.onTab(t); }}>[{tabLabel[t]}]</a>
        ))}
      </nav>
      {/* 36: the year's stats moved here from the old year strip */}
      <div className="head-year">
        <span className="stars" aria-label={`${state.stars} stars`}>★ {state.stars}/{ov?.stars_max ?? state.days.length * 2}</span>
        {ov?.all && (
          <span className="head-times" title="runtime: total · median of every solved part (the year overview has them per day)">
            <span><span className="ys-long">total <b>{duration(ov.all.total)}</b></span><b className="ys-short">{compact(duration(ov.all.total))}</b></span>
            <span className="ys-short">{"\u00a0·\u00a0"}</span>
            <span><span className="ys-long">median <b>{duration(ov.all.median)}</b></span><b className="ys-short">{compact(duration(ov.all.median))}</b></span>
            {allMark && <span className={allMark.quiet ? "muted" : "warn"} title={allMark.title}>{" "}{allMark.mark}</span>}
            {olderMark && <span className="muted" title={olderMark.title}>{" "}{olderMark.mark}</span>}
            {staleBtn}
          </span>
        )}
        {/* No current time at all (everything not current): the link still shows, after the stars. */}
        {!ov?.all && staleBtn && <span className="head-times">{staleBtn}</span>}
        {props.tab === "mine" && (
          <span>
            <button className={`link-btn${props.overviewOpen ? " on" : ""}`} aria-pressed={props.overviewOpen} onClick={props.onOverview}>[overview]</button> <kbd>o</kbd>
          </span>
        )}
      </div>
      <div className="header-right">
        <span className="muted" title={state.ready.runs}>{state.ready.runs === "native"
          ? `native · ${execs.join(" · ") || "no executor"}`
          : state.ready.runs.startsWith("dev VM unavailable") ? "dev VM unavailable" : state.ready.runs.startsWith("dev VM: warm") ? "dev VM · warm" : "dev VM"}</span>
        <button className="ghost-btn" onClick={props.onCommand}>command <kbd>:</kbd></button>
      </div>
    </header>
  );
}

function Stars({ n }: { n: number }) {
  return (
    <span>
      <span className="gold">{"*".repeat(n)}</span>
      <span className="dimstar">{"*".repeat(2 - n)}</span>
    </span>
  );
}

/** The day blocks: number and stars, then the day's runtime (both parts summed), the countdown or why there is nothing yet. */
export function Calendar(props: { days: DayTile[]; current: number; now: number; onPick: (d: number) => void }) {
  const nextLocked = props.days.find((d) => d.locked)?.day;
  return (
    <section aria-label="Calendar" className="calendar cal36" style={{ "--cols": calendarColumns(props.days.length) } as CSSProperties}>
      {props.days.map((t) => {
        let cls = "tile";
        if (t.locked) cls += t.day === nextLocked ? " next" : " future";
        if (t.day === props.current) cls += " current";
        const right = t.locked ? (t.day === nextLocked ? "locked" : "") : t.stars > 0 || t.story_parts > 0 ? <Stars n={t.stars} /> : "";
        const sub = tileSub(t, nextLocked, props.now);
        return (
          <button key={t.day} className={cls} onClick={() => props.onPick(t.day)} aria-current={t.day === props.current ? "page" : undefined}
            title={t.locked ? undefined : `day ${t.day}: ${t.stars} of 2 stars${sub.why ? ` · ${sub.why}` : ""}`}>
            <div className="row"><span>{pad2(t.day)}</span><span>{right}</span></div>
            {/* Always two lines, so every block's number sits at the same height. */}
            <div className="sub">{sub.tag && <span className="ptag">{sub.tag}</span>}{sub.text || "\u00a0"}</div>
          </button>
        );
      })}
    </section>
  );
}
