import { describe, expect, it } from "vitest";
import { RETRY_MS, STALE_STREAM_MS, followEvents, type Source } from "./eventstream";

// A fake clock with timers and a fake EventSource the test drives.
function rig() {
  let t = 0;
  let seq = 0;
  const timers = new Map<number, { at: number; every?: number; f: () => void }>();
  const sources: (Source & { closed: boolean })[] = [];
  const changes: string[] = [];
  const logs: string[] = [];
  let visible: (() => void) | null = null;
  const stop = followEvents((day, kind) => changes.push(`${kind}:${day}`), {
    open: () => { const s = { onopen: null, onerror: null, onmessage: null, readyState: 0, closed: false, close() { this.closed = true; this.readyState = 2; } }; sources.push(s); return s; },
    now: () => t,
    setInterval: (f, ms) => { timers.set(++seq, { at: t + ms, every: ms, f }); return seq; },
    clearInterval: (id) => { timers.delete(id as number); },
    setTimeout: (f, ms) => { timers.set(++seq, { at: t + ms, f }); return seq; },
    clearTimeout: (id) => { timers.delete(id as number); },
    log: (m) => logs.push(m),
    onVisible: (f) => { visible = f; return () => { visible = null; }; },
  });
  const advance = (ms: number) => {
    const end = t + ms;
    for (;;) {
      const due = [...timers.entries()].filter(([, x]) => x.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!due) break;
      const [id, x] = due;
      t = x.at;
      if (x.every) x.at += x.every; else timers.delete(id);
      x.f();
    }
    t = end;
  };
  const cur = () => sources[sources.length - 1];
  const msg = (data: string) => cur().onmessage!({ data } as MessageEvent);
  const open = () => { cur().readyState = 1; cur().onopen!(new Event("open")); };
  return { advance, cur, msg, open, sources, changes, logs, stop, visible: () => visible?.() };
}

describe("followEvents", () => {
  it("passes events on, but not heartbeats", () => {
    const r = rig();
    r.open();
    r.msg(`{"kind":"watch","day":4}`);
    r.msg(`{"kind":"ping","day":0}`);
    expect(r.changes).toEqual(["watch:4"]);
  });

  it("keeps a stream that gets heartbeats", () => {
    const r = rig();
    r.open();
    for (let i = 0; i < 10; i++) { r.advance(25_000); r.msg(`{"kind":"ping","day":0}`); }
    expect(r.sources).toHaveLength(1);
  });

  it("replaces a silent stream and reloads once the new one opens", () => {
    const r = rig();
    r.open();
    r.advance(STALE_STREAM_MS + 10_000);
    expect(r.sources).toHaveLength(2);
    expect(r.sources[0].closed).toBe(true);
    expect(r.changes).toEqual([]);
    r.open();
    expect(r.changes).toEqual(["reconnect:0"]);
    expect(r.logs.join("\n")).toMatch(/silent for/);
  });

  it("replaces a stream the browser closed for good", () => {
    const r = rig();
    r.open();
    r.cur().readyState = 2;
    r.cur().onerror!(new Event("error"));
    r.advance(RETRY_MS);
    expect(r.sources).toHaveLength(2);
    r.open();
    expect(r.changes).toEqual(["reconnect:0"]);
  });

  it("lets the browser retry a stream that is still reconnecting", () => {
    const r = rig();
    r.open();
    r.cur().readyState = 0;
    r.cur().onerror!(new Event("error"));
    r.advance(RETRY_MS);
    expect(r.sources).toHaveLength(1);
    r.open(); // the browser's own retry
    expect(r.changes).toEqual(["reconnect:0"]);
  });

  it("reloads when the tab becomes visible, and stops cleanly", () => {
    const r = rig();
    r.open();
    r.visible();
    expect(r.changes).toEqual(["reconnect:0"]);
    r.stop();
    r.advance(STALE_STREAM_MS * 3);
    expect(r.sources).toHaveLength(1);
    expect(r.cur().closed).toBe(true);
  });
});
