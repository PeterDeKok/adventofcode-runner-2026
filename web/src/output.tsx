import { useEffect, useMemo, useState, type CSSProperties } from "react";
import type { Chunk } from "./api";
import { parseAnsi, parseLogLine, type LogLine, type Style } from "./ansi";

function css(s: Style): CSSProperties | undefined {
  if (!s.fg && !s.bg && !s.bold && !s.dim && !s.italic && !s.underline) return undefined;
  return {
    color: s.fg, background: s.bg, fontWeight: s.bold ? 700 : undefined, opacity: s.dim ? 0.6 : undefined,
    fontStyle: s.italic ? "italic" : undefined, textDecoration: s.underline ? "underline" : undefined,
  };
}

/** Text with ANSI colours rendered (other escape sequences dropped). */
export function AnsiText(props: { text: string; className?: string }) {
  const { segments } = useMemo(() => parseAnsi(props.text), [props.text]);
  return (
    <>
      {segments.map((s, i) => {
        const st = css(s.style);
        return st ? <span key={i} style={st} className={props.className}>{s.text}</span> : <span key={i} className={props.className}>{s.text}</span>;
      })}
    </>
  );
}

type Tab = "all" | "err" | "out" | "logs";

const levelClass = (l: string) => (/err|fatal|panic|crit/.test(l) ? "bad" : /warn/.test(l) ? "warn" : /debug|trace/.test(l) ? "muted" : "");

/** What a run printed: everything, one stream, or the structured log lines. */
export function RunOutput(props: { id: string; load: (id: string) => Promise<Chunk[]> }) {
  const [chunks, setChunks] = useState<Chunk[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("all");
  const [level, setLevel] = useState("");
  const { id, load } = props;
  useEffect(() => {
    let live = true;
    setChunks(null);
    load(id).then((c) => { if (live) setChunks(c); }, (e) => { if (live) setErr(String(e instanceof Error ? e.message : e)); });
    return () => { live = false; };
  }, [id, load]);

  const build = useMemo(() => (chunks ?? []).filter((c) => c.stream === "build").map((c) => c.data).join(""), [chunks]);
  const cut = (chunks ?? []).some((c) => c.stream === "cut");
  const logs = useMemo(() => {
    const out: LogLine[] = [];
    const text = (chunks ?? []).filter((c) => c.stream === "err" || c.stream === "out").map((c) => c.data).join("");
    for (const l of text.split("\n")) {
      const r = parseLogLine(l);
      if (r) out.push(r);
    }
    return out;
  }, [chunks]);
  const levels = useMemo(() => [...new Set(logs.map((l) => l.level).filter(Boolean))], [logs]);

  if (err) return <div className="bad">output: {err}</div>;
  if (!chunks) return <div className="muted">loading output…</div>;
  if (chunks.length === 0) return <div className="muted">nothing was printed</div>;
  const text = (s: Tab) => chunks.filter((c) => (s === "all" ? c.stream === "err" || c.stream === "out" : c.stream === s)).map((c) => c.data).join("");
  return (
    <div className="run-output">
      <div className="tabs">
        {(["all", "err", "out"] as Tab[]).map((t) => (
          <button key={t} className={"link-btn" + (tab === t ? " on" : "")} onClick={() => setTab(t)}>
            [{t === "all" ? "output" : t === "err" ? "stderr" : "stdout"}]
          </button>
        ))}
        {logs.length > 0 && <button className={"link-btn" + (tab === "logs" ? " on" : "")} onClick={() => setTab("logs")}>[logs: {logs.length}]</button>}
        {cut && <span className="warn">recording stopped at 4 MiB</span>}
      </div>
      {build && (
        <details className="build-out"><summary className="muted">build output</summary><pre className="snippet"><AnsiText text={build} /></pre></details>
      )}
      {tab !== "logs" ? (
        <pre className="snippet out-text"><AnsiText text={text(tab) || "(empty)"} /></pre>
      ) : (
        <div className="logs">
          {levels.length > 1 && (
            <div className="tabs">
              <button className={"link-btn" + (level === "" ? " on" : "")} onClick={() => setLevel("")}>[all]</button>
              {levels.map((l) => <button key={l} className={"link-btn" + (level === l ? " on" : "")} onClick={() => setLevel(l)}>[{l}]</button>)}
            </div>
          )}
          <table className="log-table">
            <tbody>
              {logs.filter((l) => !level || l.level === level).map((l, i) => (
                <tr key={i}>
                  {l.time !== undefined && <td className="muted">{l.time}</td>}
                  <td className={levelClass(l.level)}>{l.level || "–"}</td>
                  <td>{l.msg}</td>
                  <td className="fields">{l.fields.map(([k, v]) => <span key={k}><span className="muted">{k}=</span>{v} </span>)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
