import { useState } from "react";
import type { BenchCell, BenchJob, BenchView, TeamView } from "./api";
import { duration, pad2 } from "./format";
import { benchDays, boardRows, syncLine, type Cell } from "./teamfmt";

function StarCell({ c }: { c: Cell }) {
  switch (c) {
    case "2": return <td className="tcell"><span className="gold">**</span></td>;
    case "1": return <td className="tcell"><span className="gold">*</span><span className="dimstar">*</span></td>;
    case "0": return <td className="tcell"><span className="dimstar">··</span></td>;
    case "locked": return <td className="tcell locked-day" aria-label="locked" />;
    default: return <td className="tcell muted" aria-label="unknown">?</td>;
  }
}

function verdictCls(v: string): string {
  return v === "correct" ? "ok" : v === "unverified" ? "warn" : "bad";
}

function BenchTd({ cell }: { cell?: BenchCell }) {
  if (!cell) return <td className="num muted">–</td>;
  const where = cell.canonical ? "" : ` · ${cell.bench ?? "non-canonical"}`;
  return (
    <td className="num" title={`commit ${cell.commit.slice(0, 12)}${cell.solution ? ` · solution ${cell.solution}` : ""} · ${new Date(cell.at).toLocaleString()}${where}`}>
      {cell.solution && <div className="muted">{cell.solution}</div>}
      {cell.parts.map((p) => (
        <div key={p.part} className={verdictCls(p.verdict)}
          title={`part ${p.part}: ${p.correct}/${p.inputs} inputs correct` + (p.runs ? ` · ${p.runs} runs · range ${duration(p.min_ns)}–${duration(p.max_ns)} (without the single fastest and slowest)` : "")}>
          <span className="muted">p{p.part}</span> {p.verdict === "correct" ? duration(p.median_ns) : p.verdict.replace("_", " ")}
          {!cell.canonical && <span className="warn" aria-label="non-canonical"> ≈</span>}
          {p.inputs > 1 && <span className="muted"> {p.correct}/{p.inputs}</span>}
        </div>
      ))}
    </td>
  );
}

function jobLine(j: BenchJob): string {
  const who = j.members?.length ? j.members.join(", ") : "all members";
  const days = j.days?.length ? `days ${j.days.join(",")}` : "all days";
  return `${j.trigger} · ${who} · ${days}${j.force ? " · forced" : ""}`;
}

function jobResult(j: BenchJob): string {
  if (j.error) return j.error;
  const s = j.summary;
  if (!s) return "";
  const v = Object.entries(s.verdicts ?? {}).map(([k, n]) => `${n} ${k.replace("_", " ")}`).join(", ");
  return `${s.ran} ran, ${s.cached} had results${v ? ` (${v})` : ""}${s.pushed ? " · pushed" : s.commit ? " · committed locally" : ""}${s.broken?.length ? ` · ✗ ${s.broken.join(" · ")}` : ""}`;
}

/** Benchmark jobs: queue one, follow the queue, cancel queued ones. */
export function BenchPanel(props: {
  view: TeamView; bench: BenchView | null;
  onQueue: (members: string[], days: number[], force: boolean) => Promise<string | null>;
  onCancel: (id: string) => void;
}) {
  const b = props.bench;
  const [open, setOpen] = useState(false);
  const [members, setMembers] = useState<string[]>([]);
  const [days, setDays] = useState("");
  const [force, setForce] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  if (!b) return null;
  const withRepo = props.view.members.filter((m) => m.repo);
  const queue = async () => {
    const ds = days.split(",").map((d) => d.trim()).filter(Boolean).map(Number);
    if (ds.some((d) => !Number.isInteger(d) || d < 1)) { setErr("days: comma-separated numbers, or empty for all"); return; }
    const e = await props.onQueue(members, ds, force);
    setErr(e);
    if (!e) setOpen(false);
  };
  return (
    <section className="bench-panel">
      <div className="sec-head">
        <span>-- benchmark jobs --</span>
        <span className="keys">machine {b.machine} · {b.gate_ok ? <span className="ok">gate passes</span> : <span className="warn" title={b.gate}>gate fails: scheduled jobs wait, manual ones are marked ≈</span>}</span>
      </div>
      {b.vm && <div className="warn" style={{ marginBottom: 8 }}>{b.vm}</div>}
      {b.note && <div className="muted" style={{ marginBottom: 8 }}>{b.note}</div>}
      <div className="list">
        {[...b.running.map((j) => ({ j, st: "running" })), ...b.queued.map((j, i) => ({ j, st: `queued #${i + 1}` }))].map(({ j, st }) => (
          <div className="line" key={j.id}>
            <span className={st === "running" ? "warn" : "muted"}>[{st}]</span>
            <span>{jobLine(j)}</span>
            {j.deferred && <span className="muted" title={j.deferred}>waiting: {j.deferred.split(":")[0]}</span>}
            {st !== "running" && <button className="link-btn" onClick={() => props.onCancel(j.id)}>[cancel]</button>}
          </div>
        ))}
        {b.done.slice().reverse().slice(0, 5).map((j) => (
          <div className="line" key={j.id}>
            <span className={j.error ? "bad" : "ok"}>[{j.error === "cancelled" ? "cancelled" : j.error ? "failed" : "done"}]</span>
            <span>{jobLine(j)}</span>
            <span className="muted">{jobResult(j)}</span>
          </div>
        ))}
        {b.running.length + b.queued.length + b.done.length === 0 && <div className="empty">no jobs yet</div>}
      </div>
      {b.worker && b.log.length > 0 && <pre className="snippet bench-log">{b.log.slice(-8).join("\n")}</pre>}
      <div style={{ marginTop: 10 }}>
        {!open ? (
          <button className="ghost-btn" disabled={!!b.vm || withRepo.length === 0} onClick={() => { setOpen(true); setErr(null); }}>[queue a benchmark]</button>
        ) : (
          <form className="add-sample" onSubmit={(e) => { e.preventDefault(); void queue(); }}>
            <div className="field-label">members (none ticked: all with a repo)</div>
            <div className="line">
              {withRepo.map((m) => (
                <label key={m.handle}>
                  <input type="checkbox" checked={members.includes(m.handle)}
                    onChange={(e) => setMembers((xs) => e.target.checked ? [...xs, m.handle] : xs.filter((x) => x !== m.handle))} /> {m.name}
                </label>
              ))}
            </div>
            <div className="field">
              <input aria-label="days" placeholder="days, e.g. 1,2 (empty: every unlocked day)" value={days} onChange={(e) => setDays(e.target.value)} />
              <label className="muted"><input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} /> re-run existing</label>
              <button className="primary">[queue]</button>
              <button type="button" className="ghost-btn" onClick={() => setOpen(false)}>[close]</button>
            </div>
            <div className="hint">runs in VMs: 1 qualifying run, then 10 measured runs per entry, each in a fresh VM after 2 warmup calls there; results are pushed to the stats repo{err && <span className="bad"> · {err}</span>}</div>
          </form>
        )}
      </div>
    </section>
  );
}

/** The Team view: leaderboard snapshot and benchmark results, gaps explicit. */
export function Team(props: {
  view: TeamView | null; now: number; error: string | null; onSync: () => void;
  bench: BenchView | null;
  onQueue: (members: string[], days: number[], force: boolean) => Promise<string | null>;
  onCancel: (id: string) => void;
}) {
  const [showOthers, setShowOthers] = useState(false);
  const v = props.view;
  if (!v) return <p className={props.error ? "bad" : "muted"}>{props.error ?? "loading team data…"}</p>;
  if (!v.configured) {
    return (
      <section className="card team-empty">
        <div className="title">-- team --</div>
        <p>No team configured. A team shares one stats repo (git) holding <code>team.toml</code>, leaderboard snapshots and benchmark results.</p>
        <p className="muted">Add it to <code>~/.config/aoc/profile.toml</code>, then sync:</p>
        <pre className="snippet">{`[team]\nrepo = "git@github.com:<org>/<stats-repo>.git"`}</pre>
        <p className="muted"><kbd>:</kbd> <code>team sync</code> — git uses your own credentials; nothing is sent anywhere else.</p>
      </section>
    );
  }
  const sync = syncLine(v, props.now);
  const allRows = boardRows(v);
  const others = allRows.filter((r) => r.other).length;
  const rows = showOthers ? allRows : allRows.filter((r) => !r.other);
  const days = Array.from({ length: v.days }, (_, i) => i + 1);
  const bdays = benchDays(v);
  const firstOther = rows.findIndex((r) => r.other);
  return (
    <div className="columns">
      <main className="main">
        {v.need_update && (
          <div className="banner bad">This team's files need {v.need_update}; you have an older aoc. <code>aoc update</code> installs the latest release.</div>
        )}
        {v.stale && (
          <div className="banner warn">{"Showing the last synced data.\n" + (v.sync.error ?? "")}</div>
        )}
        {!v.has_data ? (
          <section className="card team-empty">
            <div className="title">-- team --</div>
            <p className={sync.cls}>{sync.text}</p>
            {v.sync.error && <pre className="snippet">{v.sync.error}</pre>}
            <p className="muted">
              {v.sync.state === "no_access"
                ? "git could not read the stats repo with your credentials. Ask a maintainer for access, or check the URL in [team] repo."
                : v.sync.state === "offline" ? "The stats repo could not be reached; it is tried again automatically."
                : "Team data appears after the first sync."}
              {" "}Your own days (Mine) are unaffected.
            </p>
          </section>
        ) : (
          <>
            <section>
              <div className="sec-head">
                <span>-- leaderboard {v.year} --</span>
                <span className="keys">{v.board ? `snapshot ${new Date(v.board.fetched_at).toLocaleString()} · board ${v.board.id}` : ""}</span>
              </div>
              {!v.board && (
                <div className="empty" style={{ marginBottom: 10 }}>No leaderboard snapshot for {v.year} yet: a maintainer's daemon polls it (<code>[team] poll</code>), or <code>aoc team poll</code> once.</div>
              )}
              <div className="table-wrap">
                <table className="runs team-board">
                  <thead>
                    <tr>
                      <th>member</th><th className="num">stars</th>
                      {days.map((d) => <th key={d} className="tcell">{pad2(d)}</th>)}
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r, i) => [
                      i === firstOther && (
                        <tr key="others" className="divider"><td colSpan={days.length + 2}>on the leaderboard, not in team.toml</td></tr>
                      ),
                      <tr key={r.key} className={r.other ? "other" : undefined}>
                        <td className="who">{r.name}{r.gap && <span className="muted"> · {r.gap}</span>}</td>
                        <td className="num">{r.stars === null ? <span className="muted">–</span> : <span className="gold">{r.stars}*</span>}</td>
                        {r.cells.map((c, j) => <StarCell key={j} c={c} />)}
                      </tr>,
                    ])}
                  </tbody>
                </table>
              </div>
              <div className="note">
                ** both parts · *· part 1 · ·· not yet · ? unknown · blank: locked
                {others > 0 && <> · <button className="link-btn" onClick={() => setShowOthers((x) => !x)}>{showOthers ? "[hide people not in team.toml]" : `[show ${others} not in team.toml]`}</button></>}
              </div>
            </section>
            <section>
              <div className="sec-head"><span>-- benchmarks {v.year} --</span><span className="keys">{v.bench ? `machine ${v.bench.machine}` : ""}</span></div>
              {!v.bench ? (
                <div className="empty">No benchmark results for {v.year} yet. Queue a job below (or <code>aoc bench run</code>) to run teammates' code in VMs on this machine.</div>
              ) : (
                <div className="table-wrap">
                  <table className="runs">
                    <thead><tr><th>member</th>{bdays.map((d) => <th key={d} className="num">day {pad2(d)}</th>)}</tr></thead>
                    <tbody>
                      {v.members.map((m) => (
                        <tr key={m.handle}>
                          <td className="who">{m.name}</td>
                          {bdays.map((d) => <BenchTd key={d} cell={m.bench?.find((c) => c.day === d)} />)}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <BenchPanel view={v} bench={props.bench} onQueue={props.onQueue} onCancel={props.onCancel} />
              <div className="note">median wall time of correct runs (hover: range without outliers) · benchmark machine only · ≈ the benchmark gate failed (not comparable) · nothing self-reported</div>
            </section>
          </>
        )}
        {v.problems && v.problems.length > 0 && (
          <section>
            <div className="sec-head"><span>-- skipped files --</span></div>
            <div className="list">{v.problems.map((p) => <div key={p} className="warn">{p}</div>)}</div>
          </section>
        )}
      </main>
      <aside className="aside">
        <section className="card">
          <div className="title"><span>-- {v.name || "team"} --</span><kbd>r</kbd></div>
          <div className="kv">
            <div><span>sync</span><span className={sync.cls}>{sync.text}</span></div>
            {v.has_data && <div><span>members</span><span>{v.members.length}</span></div>}
            {v.has_data && v.time_limit_ns ? <div><span>time limit</span><span>{duration(v.time_limit_ns)}</span></div> : null}
            {v.has_data && <div><span>attested answers</span><span>{v.attested ? "count" : "don't count"}</span></div>}
            <div><span>auto-sync</span><span>{v.interval_ns > 0 ? `every ${Math.round(v.interval_ns / 6e10)} min` : "off"}</span></div>
          </div>
          <div className="repo-url muted" title={v.url}>{v.url}</div>
          <div className="actions" style={{ marginTop: 14 }}>
            <button className="ghost-btn" disabled={v.syncing} onClick={props.onSync}>[sync now]</button>
          </div>
        </section>
        <section className="card plain">
          <div className="title"><span>-- keys --</span><span><kbd>?</kbd> all</span></div>
          <div className="keygrid">
            <span><kbd>v</kbd></span><span>Mine / Team</span>
            <span><kbd>r</kbd></span><span>sync the stats repo</span>
            <span><kbd>:</kbd></span><span>command bar</span>
          </div>
        </section>
      </aside>
    </div>
  );
}
