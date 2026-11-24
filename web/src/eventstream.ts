// The dashboard's live updates (/api/events), kept apart so it can be tested
// with a fake EventSource and fake timers.
//
// The stream must not die quietly: the page would look fine and simply stop
// following saves, runs and benchmarks until a refresh. So:
//   - the daemon sends a heartbeat ({"kind":"ping"}) every 25 s; with nothing
//     at all for STALE_STREAM_MS, the stream is replaced;
//   - a stream the browser gave up on (readyState CLOSED: no more retries) is
//     replaced after RETRY_MS;
//   - the tab becoming visible again reloads (a frozen or throttled
//     background tab may have missed events).
// Every replacement and reconnect reloads everything (onChange(0,
// "reconnect")), since events sent meanwhile are lost, and says so in the
// console.

/** No message (a heartbeat comes every 25 s) for this long: a new stream. */
export const STALE_STREAM_MS = 70_000;
/** A stream the browser closed for good is replaced after this long. */
export const RETRY_MS = 3_000;

export interface Source {
  onopen: ((e: Event) => void) | null;
  onerror: ((e: Event) => void) | null;
  onmessage: ((e: MessageEvent) => void) | null;
  readyState: number;
  close(): void;
}

export interface StreamDeps {
  open: () => Source;
  now: () => number;
  setInterval: (f: () => void, ms: number) => unknown;
  clearInterval: (t: unknown) => void;
  setTimeout: (f: () => void, ms: number) => unknown;
  clearTimeout: (t: unknown) => void;
  log: (msg: string) => void;
  onVisible?: (f: () => void) => () => void; // subscribe; returns unsubscribe
}

const CLOSED = 2;

export function followEvents(onChange: (day: number, kind: string) => void, d: StreamDeps): () => void {
  let es: Source | null = null;
  let last = d.now();
  let lost = false;
  let retry: unknown = null;
  let stopped = false;

  const reloadAll = (why: string) => {
    d.log(`aoc: live updates ${why}; reloading`);
    onChange(0, "reconnect");
  };
  const connect = () => {
    es = d.open();
    last = d.now();
    const mine = es;
    es.onopen = () => {
      last = d.now();
      if (lost) { lost = false; reloadAll("reconnected"); }
    };
    es.onerror = () => {
      lost = true;
      if (mine.readyState === CLOSED && retry === null && !stopped) {
        retry = d.setTimeout(() => { retry = null; replace("closed by the browser"); }, RETRY_MS);
      }
    };
    es.onmessage = (e) => {
      last = d.now();
      try {
        const m = JSON.parse(e.data) as { day: number; kind: string };
        if (m.kind !== "ping") onChange(m.day, m.kind);
      } catch { /* ignore */ }
    };
  };
  const replace = (why: string) => {
    if (stopped) return;
    es?.close();
    d.log(`aoc: live updates ${why}; opening a new stream`);
    lost = true; // its onopen reloads everything
    connect();
  };

  connect();
  const watchdog = d.setInterval(() => {
    if (d.now() - last > STALE_STREAM_MS) replace(`silent for ${Math.round((d.now() - last) / 1000)} s`);
  }, 10_000);
  const unVisible = d.onVisible?.(() => reloadAll("tab visible again"));
  return () => {
    stopped = true;
    d.clearInterval(watchdog);
    if (retry !== null) d.clearTimeout(retry);
    unVisible?.();
    es?.close();
  };
}
