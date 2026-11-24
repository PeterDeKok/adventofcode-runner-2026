// One live-updates stream per browser, shared by every dashboard tab.
//
// Each tab holding its own /api/events stream used up the browser's 6
// connections per host: from the 6th tab on, a new tab's fetches queued
// behind the streams and the page hung while loading. So one tab, the
// leader, holds the stream and relays every message (heartbeats included) to
// the others over a BroadcastChannel; leadership is a Web Lock, so when the
// leader tab closes the browser hands the lock to the next tab, which opens a
// new stream.
//
// A frozen leader (a background tab the browser froze, a tab paused in the
// debugger) keeps the lock but sends nothing. Followers therefore keep their
// own watchdog on what the leader relays: with nothing (not even a relayed
// heartbeat, or the leader's note that it is replacing its stream) for
// LEADER_SILENT_MS plus a per-tab jitter, a follower steals the lock and
// becomes the leader. The old leader learns it lost the lock when it runs
// again (the new leader's hello, or its lock request failing) and steps down;
// whatever it relays meanwhile is ignored, as followers only listen to the
// leader that said hello last.
//
// Every tab reloads everything (onChange(0, "reconnect")) when a stream opens
// after an earlier one (a takeover, a replaced stream, a browser retry), as
// events in between are lost, and when it becomes visible again.
//
// Without Web Locks or BroadcastChannel, or if a lock request fails, a tab
// keeps a stream of its own, as before.

import { STALE_STREAM_MS, parseEvent, runStream, type StreamDeps } from "./eventstream";

/** Nothing relayed for this long (+ jitter): the leader is frozen or gone. */
export const LEADER_SILENT_MS = STALE_STREAM_MS + 20_000;
/** Spreads the followers' takeovers so one tab steals, not all of them. */
export const TAKEOVER_JITTER_MS = 10_000;
/** A stream that opens this soon after the tab started needs no reload. */
export const FRESH_MS = 5_000;
/** A follower's own checks (every 5 s) further apart than this: it was frozen or throttled. */
export const OWN_GAP_MS = 15_000;
/** After its own freeze, a follower waits this long for the leader before taking over. */
export const REJOIN_MS = 30_000;
/** The hub outlives its last subscriber this long (React re-subscribes). */
export const LINGER_MS = 2_000;

/** navigator.locks, as far as used here. */
export interface Locks {
  request(name: string, opts: { signal?: AbortSignal; steal?: boolean }, cb: () => Promise<void>): Promise<unknown>;
}

/** A BroadcastChannel, as far as used here. */
export interface Chan {
  post(m: unknown): void;
  close(): void;
}

export interface ShareDeps extends StreamDeps {
  name: string; // the lock and channel name (per session token)
  locks: Locks | null;
  channel: ((name: string, onMessage: (m: unknown) => void) => Chan) | null;
  random: () => number;
}

type Relay = { leader: string; t: "hello" | "msg" | "open" | "replacing"; data?: string };
type OnChange = (day: number, kind: string) => void;

export interface EventHub {
  subscribe(onChange: OnChange): () => void;
}

/**
 * Live updates for every subscriber in this tab. Unsubscribing and
 * subscribing again (as a React effect does) keeps the same stream or
 * leadership.
 */
export function eventHub(d: ShareDeps): EventHub {
  const subs = new Set<OnChange>();
  let stop: (() => void) | null = null;
  let linger: unknown = null;
  const emit: OnChange = (day, kind) => { for (const f of [...subs]) f(day, kind); };
  return {
    subscribe(onChange) {
      subs.add(onChange);
      if (linger !== null) { d.clearTimeout(linger); linger = null; }
      if (stop === null) stop = start(emit, d);
      let done = false;
      return () => {
        if (done) return;
        done = true;
        subs.delete(onChange);
        if (subs.size > 0 || linger !== null) return;
        linger = d.setTimeout(() => { linger = null; stop?.(); stop = null; }, LINGER_MS);
      };
    },
  };
}

function start(emit: OnChange, d: ShareDeps): () => void {
  const reloadAll = (why: string) => {
    d.log(`aoc: live updates ${why}; reloading`);
    emit(0, "reconnect");
  };
  const deliver = (data: unknown) => {
    const m = typeof data === "string" ? parseEvent(data) : null;
    if (m) emit(m.day, m.kind);
  };
  // Reload when a stream opens, unless it is this tab's first one (its data
  // was just loaded).
  let fresh = true;
  const freshTimer = d.setTimeout(() => { fresh = false; }, FRESH_MS);
  const seenOpen = () => {
    if (!fresh) reloadAll("reconnected");
    fresh = false;
  };

  const locks = d.locks;
  if (!locks || !d.channel) {
    d.log("aoc: live updates: this browser cannot share a stream between tabs; this tab opens its own");
    const stopStream = runStream(d, { message: deliver, opened: seenOpen });
    const unVisible = d.onVisible?.(() => reloadAll("tab visible again"));
    return () => { d.clearTimeout(freshTimer); unVisible?.(); stopStream(); };
  }

  const me = Math.floor(d.random() * 2 ** 32).toString(36) + Math.floor(d.random() * 2 ** 32).toString(36);
  const jitter = d.random() * TAKEOVER_JITTER_MS;
  // waiting: following a leader (or none yet) and queued for the lock;
  // taking: stealing the lock; solo: a stream of its own (no sharing).
  let role: "waiting" | "taking" | "leader" | "solo" | "stopped" = "waiting";
  let leader: string | null = null; // whom this tab listens to
  let heard = d.now(); // last relay from that leader
  let queued: AbortController | null = null;
  type Req = { granted: boolean };
  let held: Req | null = null;
  let release: (() => void) | null = null;
  let stopStream: (() => void) | null = null;

  const post = (m: Relay) => { try { ch.post(m); } catch { /* closing */ } };
  const endStream = () => {
    stopStream?.(); stopStream = null;
    release?.(); release = null;
    held = null;
  };

  const lead = (req: Req, how: string) => new Promise<void>((resolve) => {
    if (role === "stopped" || role === "solo") { resolve(); return; }
    req.granted = true;
    held = req;
    release = resolve;
    if (how) d.log(`aoc: live updates ${how}; this tab now holds the stream`);
    role = "leader";
    leader = me;
    post({ leader: me, t: "hello" });
    stopStream = runStream(d, {
      message: (data) => { post({ leader: me, t: "msg", data }); deliver(data); },
      opened: () => { post({ leader: me, t: "open" }); seenOpen(); },
      replacing: (why) => post({ leader: me, t: "replacing", data: why }),
    });
  });

  const request = (steal: boolean) => {
    const req: Req = { granted: false };
    const ac = steal ? null : new AbortController();
    if (ac) queued = ac;
    const how = () => steal ? "" : leader !== null && leader !== me ? "leader tab closed" : "";
    let p: Promise<unknown>;
    try {
      p = locks.request(d.name, steal ? { steal: true } : { signal: ac!.signal }, () => {
        if (queued === ac) queued = null;
        return lead(req, how());
      });
    } catch (e) {
      solo(`could not take the stream lock (${String(e)})`);
      return;
    }
    p.then(() => undefined, (e) => {
      if (role === "stopped" || ac?.signal.aborted) return;
      if (req.granted) { // stolen from us
        if (held === req) stepDown("taken over by another tab");
        return;
      }
      solo(`could not take the stream lock (${String(e)})`);
    });
  };

  const stepDown = (why: string) => {
    if (role !== "leader") return;
    d.log(`aoc: live updates ${why}; following that tab's stream`);
    endStream();
    role = "waiting";
    heard = d.now();
    request(false);
  };

  const solo = (why: string) => {
    if (role === "stopped" || role === "solo") return;
    d.log(`aoc: live updates ${why}; this tab opens its own stream`);
    queued?.abort(); queued = null;
    endStream();
    role = "solo";
    stopStream = runStream(d, { message: deliver, opened: seenOpen });
  };

  const onRelay = (raw: unknown) => {
    const m = raw as Relay;
    if (!m || typeof m.leader !== "string" || m.leader === me || role === "stopped" || role === "solo") return;
    if (m.t === "hello") {
      if (role === "leader") stepDown("taken over by another tab");
      leader = m.leader;
    } else if (leader === null) {
      leader = m.leader;
    }
    if (m.leader !== leader || role === "leader") return; // an old leader still talking
    heard = d.now();
    if (m.t === "msg") { fresh = false; deliver(m.data); }
    else if (m.t === "open") seenOpen();
  };
  const ch = d.channel(d.name, onRelay);

  // A follower that was frozen or throttled itself (a background tab) wakes
  // with an old `heard`: that silence was its own, not the leader's. It then
  // gives the leader REJOIN_MS to be heard (a heartbeat comes every 25 s)
  // before taking over, instead of stealing from a healthy leader at once.
  let lastCheck = d.now();
  const rejoin = () => { heard = Math.max(heard, d.now() - (LEADER_SILENT_MS - REJOIN_MS)); };
  const check = () => {
    const now = d.now();
    if (now - lastCheck > OWN_GAP_MS) rejoin();
    lastCheck = now;
    if (role !== "waiting") return;
    const silent = now - heard;
    if (silent <= LEADER_SILENT_MS + jitter) return;
    d.log(`aoc: live updates silent for ${Math.round(silent / 1000)} s (the tab holding the stream may be frozen); taking over the stream`);
    queued?.abort(); queued = null;
    role = "taking";
    fresh = false; // the new stream reloads everything
    request(true);
  };
  const watchdog = d.setInterval(check, 5_000);
  const unVisible = d.onVisible?.(() => { reloadAll("tab visible again"); rejoin(); check(); });

  request(false);
  return () => {
    role = "stopped";
    d.clearInterval(watchdog);
    d.clearTimeout(freshTimer);
    unVisible?.();
    queued?.abort(); queued = null;
    endStream();
    ch.close();
  };
}
