// Error boundaries: a render that throws shows what broke instead of an
// empty page, and reports it to the daemon's log (crashreport.ts). Plain
// class components on purpose: no app state, no hooks, nothing that may be
// what broke.
import { Component, type ErrorInfo, type ReactNode } from "react";
import { buildReport, copyText, crashEnv, errorParts, report, type Crash } from "./crashreport";

type Sent = "sending" | "sent" | "failed" | "skipped";

interface Props {
  children?: ReactNode;
  /** The section this boundary guards (absent: the whole dashboard, a full-page crash screen). */
  section?: string;
  /** A change of this (the day, the tab) clears a section's crash: the next view gets a fresh try. */
  resetKey?: string;
}

export interface BoundaryState {
  error: unknown;
  crash: Crash | null;
  text: string;
  sent: Sent;
  copied: "" | "copied" | "copy failed: select the text below";
}

const CLEAR: BoundaryState = { error: null, crash: null, text: "", sent: "skipped", copied: "" };

export class ErrorBoundary extends Component<Props, BoundaryState> {
  state: BoundaryState = CLEAR;
  private mounted = false;

  static getDerivedStateFromError(error: unknown): Partial<BoundaryState> {
    return { error: error ?? "(thrown: " + String(error) + ")" };
  }

  componentDidMount() { this.mounted = true; }
  componentWillUnmount() { this.mounted = false; }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    const p = errorParts(error);
    const crash: Crash = { kind: "render", message: p.message, stack: p.stack, componentStack: info.componentStack ?? undefined, section: this.props.section };
    const r = report(crash);
    this.setState({ crash, text: r.text, sent: r.sent ? "sending" : "skipped" });
    void r.sent?.then((ok) => { if (this.mounted) this.setState({ sent: ok ? "sent" : "failed" }); });
  }

  componentDidUpdate(prev: Props) {
    if (this.state.error !== null && prev.resetKey !== this.props.resetKey) this.setState(CLEAR);
  }

  private copy = () => {
    void copyText(this.currentText()).then((ok) => {
      if (this.mounted) this.setState({ copied: ok ? "copied" : "copy failed: select the text below" });
    });
  };

  /** The report text: componentDidCatch's, else (the render before it) one built now. */
  private currentText(): string {
    if (this.state.text) return this.state.text;
    const p = errorParts(this.state.error);
    return buildReport({ kind: "render", message: p.message, stack: p.stack, section: this.props.section }, crashEnv());
  }

  render() {
    if (this.state.error === null) return this.props.children ?? null;
    const p = errorParts(this.state.error);
    const crash = this.state.crash ?? { kind: "render" as const, message: p.message, stack: p.stack };
    const view = {
      message: crash.message, componentStack: crash.componentStack, stack: crash.stack,
      version: crashEnv().version, sent: this.state.sent, copied: this.state.copied, onCopy: this.copy,
    };
    if (this.props.section) {
      return <SectionCrash {...view} section={this.props.section} onRetry={() => this.setState(CLEAR)} />;
    }
    return <CrashScreen {...view} onReload={() => location.reload()} />;
  }
}

interface ViewProps {
  message: string; componentStack?: string; stack?: string; version: string;
  sent: Sent; copied: string; onCopy: () => void;
}

const SENT_TEXT: Record<Sent, string> = {
  sending: "reporting to the daemon's log…",
  sent: "reported to the daemon's log (journalctl --user -u aoc-daemon)",
  failed: "not reported: the daemon did not take it ([copy] has everything)",
  skipped: "reported once already (journalctl --user -u aoc-daemon)",
};

function Stacks(p: { componentStack?: string; stack?: string }) {
  const cs = p.componentStack?.replace(/^\n+/, "").trimEnd();
  return (
    <>
      {cs && <><div className="muted crash-h">component stack</div><pre className="crash-pre">{cs}</pre></>}
      {p.stack && <><div className="muted crash-h">js stack</div><pre className="crash-pre">{p.stack.trimEnd()}</pre></>}
      {!cs && !p.stack && <p className="muted">no stack available</p>}
    </>
  );
}

/** The whole dashboard's crash screen. */
export function CrashScreen(p: ViewProps & { onReload: () => void }) {
  return (
    <div className="wrap crash" role="alert">
      <h1 className="crash-title">The dashboard crashed</h1>
      <p className="bad crash-msg">{p.message}</p>
      <p className="muted">{p.version} · {SENT_TEXT[p.sent]}</p>
      <div className="crash-actions">
        <button className="primary" onClick={p.onReload}>[reload]</button>
        <button className="ghost-btn" onClick={p.onCopy}>[copy]</button>
        {p.copied && <span className="muted" role="status">{p.copied}</span>}
      </div>
      <Stacks componentStack={p.componentStack} stack={p.stack} />
    </div>
  );
}

/** One section's crash: the rest of the dashboard keeps working. */
export function SectionCrash(p: ViewProps & { section: string; onRetry: () => void }) {
  return (
    <div className="crash crash-section" role="alert">
      <p><span className="bad">The {p.section} crashed:</span> {p.message}</p>
      <p className="muted">{SENT_TEXT[p.sent]} · another day or tab clears it</p>
      <div className="crash-actions">
        <button className="link-btn" onClick={p.onRetry}>[retry]</button>
        <button className="link-btn" onClick={p.onCopy}>[copy]</button>
        {p.copied && <span className="muted" role="status">{p.copied}</span>}
      </div>
      <details>
        <summary className="muted">stacks</summary>
        <Stacks componentStack={p.componentStack} stack={p.stack} />
      </details>
    </div>
  );
}
