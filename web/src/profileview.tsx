// A profile run's profile tab (the first of its details): profile.json as
// facts and neutral labels, both flame graphs from the files origin, and
// the ways out: report.html, the files' paths, and go tool pprof / trace's
// web UIs started by the daemon. profilemodel.ts says what each line says.
import { useEffect, useState } from "react";
import type { Api, ProfileReport, ProfileTool, Run, RunFiles } from "./api";
import { copyText } from "./clipboard";
import { duration } from "./format";
import {
  baselineText, callsText, copyTargets, deltaText, diffHeadline, funcCells, parseProfile, pct, profileTools,
  repeatableText, samplesText, size, solveText, count,
} from "./profilemodel";
import { Covered, usePublic } from "./publicview";

export function ProfileTab(props: { api: Api; day: number; r: Run; list: RunFiles | null }) {
  const { api, day, r, list } = props;
  const names = list?.files.map((f) => f.name) ?? [];
  const hasJson = names.includes("profile.json");
  const [rep, setRep] = useState<ProfileReport | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    setRep(null);
    setErr(null);
    if (!list || !hasJson) return;
    let live = true;
    api.runFile(day, r.id, "profile.json").then((t) => {
      if (!live) return;
      const p = parseProfile(t);
      if ("error" in p) setErr(p.error); else setRep(p.report);
    }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [api, day, r.id, list, hasJson]);

  if (!list) return <div className="muted">loading the profile's files…</div>;
  return (
    <div className="profile-tab">
      <ProfileActions api={api} day={day} id={r.id} list={list} names={names} />
      {!hasJson ? (
        <div className="muted">this profile run has no profile.json: it stopped before its report (its reason and output say why)</div>
      ) : err ? <div className="bad">profile.json: {err}</div>
        : !rep ? <div className="muted">loading profile.json…</div>
          : <ProfileReportView rep={rep} base={list.base} names={names} />}
    </div>
  );
}

/** [open ↗] report.html, the files' paths to copy, and the web UIs. */
function ProfileActions(props: { api: Api; day: number; id: string; list: RunFiles; names: string[] }) {
  const { api, day, id, list, names } = props;
  const [copied, setCopied] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; text: string; url?: string } | null>(null);
  const [help, setHelp] = useState(false);
  const copy = async (name: string) => {
    const path = `${list.dir}/${name}`;
    if (await copyText(path)) {
      setCopied(name);
      setTimeout(() => setCopied((c) => (c === name ? null : c)), 1500);
    } else setMsg({ ok: false, text: `could not copy; the path: ${path}` });
  };
  const open = async (t: { tool: ProfileTool; label: string }) => {
    // Opened now, while the click counts (a popup blocker allows that), and sent on once the UI is up.
    const w = window.open("about:blank", "_blank");
    if (w) {
      w.opener = null;
      try { w.document.title = `${t.label}: starting…`; w.document.body.textContent = `starting go tool ${t.tool === "trace" ? "trace" : "pprof"} on this machine…`; } catch { /* nothing to say */ }
    }
    setMsg({ ok: true, text: `${t.label}: starting go tool on this machine…` });
    try {
      const res = await api.runTool(day, id, t.tool);
      if (w && !w.closed) w.location.href = res.url;
      setMsg({ ok: true, text: `${t.label}: ${res.reused ? "already running" : "started"} (stops after 10 minutes unused, and with the daemon)`, url: res.url });
    } catch (e) {
      w?.close();
      setMsg({ ok: false, text: `${t.label}: ${e instanceof Error ? e.message : String(e)}` });
    }
  };
  const tools = profileTools(names, list.host_go !== false);
  const sep = <span className="sep" aria-hidden="true">·</span>;
  return (
    <>
      <div className="prof-acts">
        {names.includes("report.html") && list.base && <><a className="link-btn" href={list.base + "report.html"} target="_blank" rel="noopener noreferrer" title="the whole report in one page, from the files origin (sandboxed)">[open ↗] report</a>{sep}</>}
        {list.dir && copyTargets(names).length > 0 && <span className="muted">copy path:</span>}
        {list.dir && copyTargets(names).map((n) => (
          <button key={n} className="link-btn" onClick={() => void copy(n)} title={`${list.dir}/${n}`}>[{copied === n ? "copied" : n}]</button>
        ))}
        {sep}<span className="muted">web UI:</span>
        {tools.map((t) => (
          <button key={t.tool} className={"link-btn" + (t.why ? " off" : "")} title={t.why ?? `go tool ${t.tool === "trace" ? "trace" : "pprof -http"} on ${t.file}, on this machine (loopback only), in a new tab`}
            onClick={() => (t.why ? setMsg({ ok: false, text: `${t.label}: ${t.why}` }) : void open(t))}>[{t.label} ↗]</button>
        ))}
        {sep}<button className={"link-btn" + (help ? " on" : "")} onClick={() => setHelp(!help)} title="what this tab shows">[?]</button>
      </div>
      {msg && <div className={msg.ok ? "muted" : "warn"}>{msg.text}{msg.url && <> · <a href={msg.url} target="_blank" rel="noopener noreferrer">{msg.url}</a></>}</div>}
      {help && <ProfileHelp />}
    </>
  );
}

/** The tab's in-dashboard help. */
function ProfileHelp() {
  return (
    <div className="prof-help muted">
      <p><b>aoc profile</b> ran solve in a loop with pprof on (the speed build, until about the sample target or the time limit), then wrote these facts. The time per call is <i>profiled</i>: profiling costs time, so it is not a benchmark, and a profile run never counts as a runtime or a best.</p>
      <p><b>heaviest paths</b>: call paths through your code by share of all CPU. <b>hot functions</b>: your module's functions from 2% cumulative CPU: flat (in the function itself), cum (with what it calls), per call (cum per solve call), allocations per call, and what the compiler said: not inlined (with its inline cost), values escaping to the heap, bounds checks kept. <b>patterns</b> are neutral labels for known causes, recognised from runtime functions in the profile; they describe, never prescribe. The <b>baseline</b> is the last committed code of the part, else the previous profile run of the part.</p>
      <p><b>[open ↗] report</b>: everything in one page. <b>copy path</b>: the file on disk, for <code>go tool pprof</code> in a terminal. <b>web UI</b>: the daemon starts <code>go tool pprof -http</code> (cpu, allocs) or <code>go tool trace</code> on this machine, loopback only, and opens it in a new tab; one per run and file, stopped after 10 minutes unused and with the daemon. It needs Go installed where the daemon runs.</p>
    </div>
  );
}

export function ProfileReportView(props: { rep: ProfileReport; base: string; names: string[] }) {
  const { rep } = props;
  const m = rep.meta;
  const hot = rep.hot ?? [], paths = rep.paths ?? [], patterns = rep.patterns ?? [], notes = rep.notes ?? [];
  const d = rep.diff;
  return (
    <>
      <div className="prof-kv">
        <span>calls</span><span>{callsText(m)}</span>
        <span>samples</span><span>{samplesText(rep)}</span>
        <span>repeatability</span><span className={m.repeatable === "consistent" ? "" : "warn"}>{repeatableText(m.repeatable)}</span>
        <span>solve per call</span><span>{solveText(m)}</span>
        <span>GC</span><span>{pct(rep.gc_share)} of CPU</span>
        <span>allocations</span><span>{rep.has_allocs ? `${count(rep.allocs_per_call)} per call (${size(rep.bytes_per_call)})` : m.alloc_note || "not measured"}</span>
        {m.trace_note && <><span>trace</span><span>{m.trace_note}</span></>}
      </div>

      <div className="prof-head">heaviest paths <span className="muted">(share of all CPU)</span></div>
      {paths.length === 0 ? <div className="muted">none</div> : (
        <table className="prof-table">
          <tbody>
            {paths.map((p, i) => (
              <tr key={i}>
                <td className="num">{pct(p.share)}</td>
                <td className="prof-barcell"><span className="prof-bar" style={{ width: `${Math.max(1, Math.round(p.share * 100))}%` }} /></td>
                <td className="prof-path">{p.frames.join(" → ")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <div className="prof-head">hot functions <span className="muted">(your module, from 2% cumulative CPU)</span></div>
      {hot.length === 0 ? <div className="muted">none</div> : (
        <table className="prof-table">
          <thead>
            <tr><th>function</th><th className="num">flat</th><th className="num">cum</th><th className="num">per call</th><th className="num">allocs/call</th><th>inlining</th><th className="num">escapes</th><th className="num">bounds checks</th></tr>
          </thead>
          <tbody>
            {hot.map((f) => {
              const c = funcCells(f, rep.has_allocs);
              return (
                <tr key={f.name}>
                  <td className="prof-path" title={f.name + (f.file ? ` · ${f.file}` : "")}>{f.display}</td>
                  <td className="num">{c.flat}</td><td className="num">{c.cum}</td><td className="num">{c.perCall}</td>
                  <td className="num">{c.allocs}</td><td>{c.inlined}</td><td className="num">{c.escapes}</td><td className="num">{c.bounds}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}

      <div className="prof-head">patterns <span className="muted">(labels for known causes, recognised from runtime functions in the profile)</span></div>
      {patterns.length === 0 ? <div className="muted">none above 2%</div> : (
        <ul className="prof-list">
          {patterns.map((p, i) => (
            <li key={i}><span className="prof-label">{p.label}</span>{p.func && <> in <span className="prof-path">{p.func}</span></>} <span className="num">{pct(p.share)}</span> <span className="muted">({(p.via ?? []).join(", ")})</span></li>
          ))}
        </ul>
      )}

      <div className="prof-head">baseline</div>
      <div>{baselineText(rep.baseline)}</div>
      {d && (
        <>
          <div className="prof-diff">diff: {diffHeadline(d)}</div>
          {(d.funcs ?? []).length + (d.paths ?? []).length === 0 && <div className="muted">no function or path changed by 1% of a call or more</div>}
          {(["funcs", "paths"] as const).map((k) => (d[k] ?? []).length > 0 && (
            <table key={k} className="prof-table">
              <thead><tr><th className="num">change</th><th>{k === "funcs" ? "by function (CPU per call, with what it calls)" : "by path"}</th><th>per call</th></tr></thead>
              <tbody>
                {(d[k] ?? []).map((x, i) => {
                  const t = deltaText(x);
                  return <tr key={i}><td className={"num " + (t.better ? "ok" : "warn")}>{t.change}</td><td className="prof-path">{x.name}</td><td className="muted">{t.text}</td></tr>;
                })}
              </tbody>
            </table>
          ))}
        </>
      )}

      {notes.length > 0 && (
        <>
          <div className="prof-head">notes</div>
          <ul className="prof-list muted">{notes.map((n, i) => <li key={i}>{n}</li>)}</ul>
        </>
      )}

      <Flames base={props.base} names={props.names} />
      <div className="note">times: {duration(rep.total_ns)} of CPU in {m.cpu_calls} calls, profiled (not a benchmark){m.go ? ` · ${m.go}` : ""} · harness {m.harness}</div>
    </>
  );
}

/** Both flame graphs, as images from the files origin: fit to the width, or 1:1 to scroll. */
function Flames(props: { base: string; names: string[] }) {
  const [fit, setFit] = useState(true);
  const pub = !!usePublic();
  const graphs = [
    { file: "flame-cpu.svg", what: "CPU" },
    { file: "flame-allocs.svg", what: "allocations (objects)" },
  ].filter((g) => props.names.includes(g.file));
  if (graphs.length === 0) return null;
  return (
    <>
      <div className="prof-head">flame graphs <span className="muted">(callers at the bottom; width: share; hover names: [open ↗] the graph or the report)</span>
        {" "}<button className={"link-btn" + (fit ? " on" : "")} onClick={() => setFit(true)}>[fit]</button>
        {" "}<button className={"link-btn" + (!fit ? " on" : "")} onClick={() => setFit(false)}>[1:1]</button>
      </div>
      {!props.base ? <div className="muted">no files origin to show them from</div> : graphs.map((g) => (
        <figure key={g.file} className="prof-flame">
          <figcaption className="muted">{g.what} · <a className="link-btn" href={props.base + g.file} target="_blank" rel="noopener noreferrer">[open ↗]</a></figcaption>
          <Covered on={pub} what="a flame graph of your code">
            <div className={fit ? "" : "prof-scroll"}>
              <img className={fit ? "prof-img fit" : "prof-img"} src={props.base + g.file} alt={`${g.what} flame graph`} />
            </div>
          </Covered>
        </figure>
      ))}
    </>
  );
}
