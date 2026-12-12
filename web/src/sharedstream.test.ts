import { describe, expect, it } from "vitest";
import { PERF_TIMEOUT_MS } from "./expectfast";
import { STALE_STREAM_MS, type Source } from "./eventstream";
import { LEADER_SILENT_MS, REJOIN_MS, LINGER_MS, TAKEOVER_JITTER_MS, eventHub, type Locks, type EventHub } from "./sharedstream";

type FakeSource = Source & { closed: boolean };

interface Tab {
  n: number;
  frozen: boolean;
  dead: boolean;
  buffered: (() => void)[];
  sources: FakeSource[];
  changes: string[];
  logs: string[];
  visible: (() => void) | null;
  hub: EventHub;
  unsub: () => void;
  run(f: () => void): void;
}

const abortError = () => Object.assign(new Error("aborted"), { name: "AbortError" });

// A browser: a fake clock with per-tab timers (a frozen tab's don't fire),
// a Web Lock manager with queueing, abort and steal, and a BroadcastChannel
// that delivers asynchronously (and buffers for a frozen tab).
function browser() {
  let t = 0;
  let seq = 0;
  let rnd = 0;
  const timers = new Map<number, { at: number; every?: number; f: () => void; tab: Tab }>();
  const tabs: Tab[] = [];
  const bus = new Set<{ tab: Tab; f: (m: unknown) => void }>();
  let requests = 0;

  type Req = { tab: Tab; cb: () => Promise<void>; resolve: (v: unknown) => void; reject: (e: unknown) => void };
  let holder: Req | null = null;
  let queue: Req[] = [];
  const grant = (r: Req) => {
    holder = r;
    r.tab.run(() => {
      void r.cb().then(() => {
        if (holder === r) { holder = null; next(); }
        r.resolve(undefined);
      });
    });
  };
  const next = () => {
    const r = queue.shift();
    if (r) grant(r);
  };
  const locksFor = (tab: Tab): Locks => ({
    request(_name, opts, cb) {
      requests++;
      return new Promise((resolve, reject) => {
        const r: Req = { tab, cb, resolve, reject };
        if (opts.steal) {
          const old = holder;
          holder = null;
          if (old) old.tab.run(() => old.reject(abortError()));
          grant(r);
          return;
        }
        opts.signal?.addEventListener("abort", () => {
          if (!queue.includes(r)) return;
          queue = queue.filter((x) => x !== r);
          reject(abortError());
        });
        if (holder === null) grant(r); else queue.push(r);
      });
    },
  });

  const flush = () => new Promise((r) => setTimeout(r, 0));

  function tab(opts: { noLocks?: boolean; noChannel?: boolean } = {}): Tab {
    const tb = {
      n: tabs.length, frozen: false, dead: false, buffered: [], sources: [], changes: [], logs: [], visible: null,
      run(f: () => void) { if (tb.dead) return; if (tb.frozen) tb.buffered.push(f); else f(); },
    } as unknown as Tab;
    tabs.push(tb);
    tb.hub = eventHub({
      name: "aoc-events tok",
      open: () => {
        const s: FakeSource = { onopen: null, onerror: null, onmessage: null, readyState: 0, closed: false, close() { this.closed = true; this.readyState = 2; } };
        tb.sources.push(s);
        return s;
      },
      now: () => t,
      setInterval: (f, ms) => { timers.set(++seq, { at: t + ms, every: ms, f, tab: tb }); return seq; },
      clearInterval: (id) => { timers.delete(id as number); },
      setTimeout: (f, ms) => { timers.set(++seq, { at: t + ms, f, tab: tb }); return seq; },
      clearTimeout: (id) => { timers.delete(id as number); },
      log: (m) => tb.logs.push(m),
      onVisible: (f) => { tb.visible = f; return () => { tb.visible = null; }; },
      locks: opts.noLocks ? null : locksFor(tb),
      channel: opts.noChannel ? null : (_name, f) => {
        const e = { tab: tb, f };
        bus.add(e);
        return {
          post: (m) => {
            for (const o of bus) {
              if (o !== e) queueMicrotask(() => { if (bus.has(o)) o.tab.run(() => o.f(structuredClone(m))); });
            }
          },
          close: () => { bus.delete(e); },
        };
      },
      random: () => { rnd = (rnd + 0.377) % 1; return rnd; },
    });
    tb.unsub = tb.hub.subscribe((day, kind) => tb.changes.push(`${kind}:${day}`));
    return tb;
  }

  const advance = async (ms: number) => {
    const end = t + ms;
    await flush();
    for (;;) {
      const due = [...timers.entries()]
        .filter(([, x]) => x.at <= end && !x.tab.frozen && !x.tab.dead)
        .sort((a, b) => a[1].at - b[1].at)[0];
      if (!due) break;
      const [id, x] = due;
      t = Math.max(t, x.at);
      if (x.every) x.at += x.every; else timers.delete(id);
      x.f();
      await flush();
    }
    t = end;
    await flush();
  };

  const live = () => tabs.flatMap((tb) => tb.sources.filter((s) => !s.closed));
  const stream = () => {
    const l = live();
    expect(l).toHaveLength(1);
    return l[0];
  };
  const owner = (s: FakeSource) => tabs.find((tb) => tb.sources.includes(s))!;
  // The server opens or sends on every live stream (not to frozen tabs).
  const open = async () => {
    for (const s of live()) owner(s).run(() => { s.readyState = 1; s.onopen!(new Event("open")); });
    await flush();
  };
  const send = async (data: string) => {
    for (const s of live()) owner(s).run(() => s.onmessage!({ data } as MessageEvent));
    await flush();
  };
  // 25 s heartbeats for a while.
  const beat = async (ms: number) => {
    for (let i = 0; i < ms / 25_000; i++) { await advance(25_000); await send(`{"kind":"ping","day":0}`); }
  };
  const freeze = (tb: Tab) => { tb.frozen = true; };
  // drop: the browser discarded what was sent to the frozen tab (it may),
  // so it wakes with only its overdue timers.
  const thaw = async (tb: Tab, drop = false) => {
    tb.frozen = false;
    const b = tb.buffered.splice(0);
    if (!drop) for (const f of b) f();
    await advance(0);
  };
  // The tab is closed: the browser drops its lock, channel and streams
  // without running any more of its code.
  const close = async (tb: Tab) => {
    tb.dead = true;
    for (const e of [...bus]) if (e.tab === tb) bus.delete(e);
    for (const s of tb.sources) s.close();
    if (holder?.tab === tb) { holder = null; next(); }
    queue = queue.filter((r) => r.tab !== tb);
    await flush();
  };
  return { tab, tabs, advance, flush, live, stream, owner, open, send, beat, freeze, thaw, close, requests: () => requests };
}

async function started(n: number) {
  const b = browser();
  for (let i = 0; i < n; i++) b.tab();
  await b.flush();
  await b.open();
  return b;
}

describe("eventHub", () => {
  it("keeps one stream for all tabs and relays every event, but not heartbeats", async () => {
    const b = await started(8);
    expect(b.tabs[0].sources).toHaveLength(1); // the first tab leads
    await b.send(`{"kind":"watch","day":4}`);
    await b.send(`{"kind":"ping","day":0}`);
    for (const tb of b.tabs) expect(tb.changes).toEqual(["watch:4"]);
    await b.beat(10 * 60_000);
    expect(b.tabs.reduce((n, tb) => n + tb.sources.length, 0)).toBe(1);
    for (const tb of b.tabs) expect(tb.changes).toEqual(["watch:4"]);
  }, PERF_TIMEOUT_MS); // no timed bound, but ten simulated minutes of eight tabs is heavy

  it("hands the stream on when the leader tab closes, and every tab reloads", async () => {
    const b = await started(4);
    await b.beat(60_000);
    await b.close(b.tabs[0]);
    const s = b.stream();
    expect(b.owner(s)).toBe(b.tabs[1]);
    await b.open();
    for (const tb of b.tabs.slice(1)) expect(tb.changes).toEqual(["reconnect:0"]);
    expect(b.tabs[1].logs.join("\n")).toMatch(/leader tab closed; this tab now holds the stream/);
    await b.send(`{"kind":"bench","day":2}`);
    for (const tb of b.tabs.slice(1)) expect(tb.changes).toEqual(["reconnect:0", "bench:2"]);
  });

  it("takes over from a frozen leader that keeps the lock, and the leader steps down when it thaws", async () => {
    const b = await started(4);
    await b.beat(60_000);
    const [lead, ...rest] = b.tabs;
    b.freeze(lead); // the server still sends, the tab runs nothing
    await b.beat(LEADER_SILENT_MS + TAKEOVER_JITTER_MS + 10_000);
    const fresh = b.live().filter((s) => b.owner(s) !== lead);
    expect(fresh).toHaveLength(1); // exactly one follower took over
    const taker = b.owner(fresh[0]);
    expect(taker.logs.join("\n")).toMatch(/silent for \d+ s .*taking over the stream/);
    await b.open();
    for (const tb of rest) expect(tb.changes).toEqual(["reconnect:0"]);

    await b.thaw(lead);
    expect(lead.logs.join("\n")).toMatch(/taken over by another tab; following that tab's stream/);
    expect(b.stream()).toBe(fresh[0]);
    await b.send(`{"kind":"watch","day":7}`);
    for (const tb of b.tabs) expect(tb.changes.at(-1)).toBe("watch:7");
    await b.beat(5 * 60_000);
    expect(b.stream()).toBe(fresh[0]); // no more churn
  });

  it("does not take over from a healthy leader when a frozen follower wakes up", async () => {
    const b = await started(3);
    await b.beat(60_000);
    const [lead, follower] = b.tabs;
    const s = b.stream();
    b.freeze(follower); // a background tab: its timers wait, what was relayed to it is lost
    await b.beat(5 * 60_000);
    await b.thaw(follower, true);
    await b.beat(60_000);
    expect(b.stream()).toBe(s);
    expect(b.owner(s)).toBe(lead);
    expect(follower.sources).toHaveLength(0);
    expect(follower.logs.join("\n")).not.toMatch(/taking over/);

    b.freeze(follower);
    await b.beat(5 * 60_000);
    await b.thaw(follower, true);
    follower.visible!(); // and the person comes back to it
    await b.beat(60_000);
    expect(b.stream()).toBe(s);
    expect(follower.sources).toHaveLength(0);
  });

  it("still takes over from a frozen leader after a follower woke up itself", async () => {
    const b = await started(2);
    await b.beat(60_000);
    const [lead, follower] = b.tabs;
    b.freeze(follower);
    await b.beat(5 * 60_000);
    b.freeze(lead);
    await b.thaw(follower, true);
    follower.visible!();
    await b.advance(REJOIN_MS + TAKEOVER_JITTER_MS + 10_000);
    expect(b.live().some((x) => b.owner(x) === follower)).toBe(true);
  });

  it("lets the leader replace a silent stream without followers taking over", async () => {
    const b = await started(3);
    await b.advance(STALE_STREAM_MS + 10_000); // the server says nothing
    const s = b.stream();
    expect(b.owner(s)).toBe(b.tabs[0]);
    expect(b.tabs[0].sources).toHaveLength(2);
    await b.open();
    for (const tb of b.tabs) expect(tb.changes).toEqual(["reconnect:0"]);
    await b.beat(5 * 60_000);
    expect(b.stream()).toBe(s);
  });

  it("does not open streams or churn leadership when a tab re-subscribes", async () => {
    const b = await started(3);
    const before = b.requests();
    for (const tb of b.tabs) {
      tb.unsub();
      tb.unsub = tb.hub.subscribe((day, kind) => tb.changes.push(`${kind}:${day}`));
    }
    await b.advance(LINGER_MS * 2);
    expect(b.requests()).toBe(before);
    expect(b.tabs.reduce((n, tb) => n + tb.sources.length, 0)).toBe(1);
    await b.send(`{"kind":"team","day":0}`);
    for (const tb of b.tabs) expect(tb.changes).toEqual(["team:0"]);
  });

  it("releases the stream once a tab's last subscriber is gone", async () => {
    const b = await started(2);
    b.tabs[0].unsub();
    await b.advance(LINGER_MS);
    expect(b.tabs[0].sources[0].closed).toBe(true);
    expect(b.owner(b.stream())).toBe(b.tabs[1]);
  });

  it("falls back to a stream per tab without Web Locks or BroadcastChannel", async () => {
    const b = browser();
    b.tab({ noLocks: true });
    b.tab({ noChannel: true });
    b.tab({ noLocks: true, noChannel: true });
    await b.open();
    expect(b.live()).toHaveLength(3);
    await b.send(`{"kind":"watch","day":1}`);
    await b.send(`{"kind":"ping","day":0}`);
    for (const tb of b.tabs) {
      expect(tb.changes).toEqual(["watch:1"]);
      expect(tb.logs.join("\n")).toMatch(/cannot share a stream between tabs/);
    }
    // and each still replaces a silent stream
    await b.advance(STALE_STREAM_MS + 10_000);
    expect(b.live()).toHaveLength(3);
    await b.open();
    for (const tb of b.tabs) expect(tb.changes).toEqual(["watch:1", "reconnect:0"]);
  });

  it("reloads a tab that becomes visible again", async () => {
    const b = await started(2);
    b.tabs[1].visible!();
    expect(b.tabs[1].changes).toEqual(["reconnect:0"]);
    expect(b.tabs[0].changes).toEqual([]);
  });
});
