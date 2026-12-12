// The command bar's keys, kept pure so they can be tested (like keys.ts):
// a state and a key give the next state and what the bar should do.
// CommandBar.tsx only feeds it keys, typing and suggestion lists.

import type { Completion } from "./api";

export interface BarState {
  line: string;
  /** The suggestions, and the line they were made for: a list for another
   * line is stale (it arrives a moment after typing) and is never used. */
  items: Completion[];
  itemsFor: string | null;
  /** The highlighted suggestion; null: none (the typed line is what runs). */
  sel: number | null;
  /** esc hid the list; typing or ↑/↓ shows it again. */
  hidden: boolean;
  hist: string[];
  /** Where in hist ↑/↓ or ctrl-p/ctrl-n are; null: not in history. */
  hpos: number | null;
  /** The line as it was before stepping into history (↓ comes back to it). */
  draft: string;
  /** A command runs: enter is blocked, esc hides the bar, x cancels. */
  busy: boolean;
  /** The line a run was started from (cleared after it succeeds, unless the line was changed meanwhile). */
  ranFrom: string | null;
}

/** What the bar shows besides the input, for the output viewer's keys. */
export interface BarView {
  viewer: boolean;      // the output viewer is shown
  viewerQuery: boolean; // it has a search query (n / N)
}

export type ViewerOp = "start" | "end" | "search" | "next" | "prev";

export type BarAction =
  | { kind: "run"; line: string }
  | { kind: "close" }
  | { kind: "cancel" }
  | { kind: "viewer"; op: ViewerOp };

export interface BarKey { key: string; ctrl?: boolean; shift?: boolean; alt?: boolean; meta?: boolean }

/** handled: the key was the bar's (the browser's default and the page's keys must not see it). */
export interface BarResult { st: BarState; action?: BarAction; handled: boolean }

export function initBar(line: string, hist: string[]): BarState {
  return { line, items: [], itemsFor: null, sel: null, hidden: false, hist, hpos: null, draft: "", busy: false, ranFrom: null };
}

/** The suggestions for the current line, when they are for it. */
export function current(st: BarState): Completion[] {
  return st.itemsFor === st.line ? st.items : [];
}

/** Whether the suggestion list is drawn. */
export function listShown(st: BarState): boolean {
  return !st.hidden && current(st).length > 0;
}

/** Typing: the new line; no highlight, out of history, the list back. */
export function barType(st: BarState, line: string): BarState {
  return { ...st, line, sel: null, hidden: false, hpos: null };
}

/**
 * A suggestion list arrived for line. A list for a line that is no longer
 * typed is dropped. A refresh for the same line (the dashboard reloaded)
 * keeps the highlight, pulled in if the list got shorter; a new line's list
 * starts with nothing highlighted.
 */
export function barItems(st: BarState, items: Completion[], forLine: string): BarState {
  if (forLine !== st.line) return st;
  const same = st.itemsFor === forLine;
  const sel = same && st.sel !== null && items.length > 0 ? Math.min(st.sel, items.length - 1) : null;
  return { ...st, items, itemsFor: forLine, sel };
}

/** A run ended: unblocked; a run that succeeded clears the line it started from. */
export function barDone(st: BarState, ok: boolean): BarState {
  const clear = ok && st.ranFrom !== null && st.line === st.ranFrom;
  return { ...(clear ? barType(st, "") : st), busy: false, ranFrom: null };
}

const pushHist = (hist: string[], l: string) => (hist[hist.length - 1] === l ? hist : [...hist, l].slice(-100));

function run(st: BarState, l: string): BarResult {
  l = l.trim();
  if (!l) return { st, handled: true };
  return { st: { ...st, hist: pushHist(st.hist, l), hpos: null, draft: "", sel: null, busy: true, ranFrom: st.line }, action: { kind: "run", line: l }, handled: true };
}

function histTo(st: BarState, pos: number | null): BarState {
  if (pos === null) return { ...st, hpos: null, line: st.draft, sel: null };
  return { ...st, hpos: pos, line: st.hist[pos], sel: null };
}

/** ctrl-p / ↑ in history: one older; from outside history, the newest, keeping the line as the draft. */
function histBack(st: BarState): BarState {
  if (!st.hist.length) return st;
  if (st.hpos === null) return histTo({ ...st, draft: st.line }, st.hist.length - 1);
  return histTo(st, Math.max(0, st.hpos - 1));
}

/** ctrl-n / ↓ in history: one newer; past the newest, the draft again. */
function histForward(st: BarState): BarState {
  if (st.hpos === null) return st;
  return histTo(st, st.hpos + 1 < st.hist.length ? st.hpos + 1 : null);
}

/**
 * The output viewer's keys: g / G start / end, / search, n / N next /
 * previous match (only with a search query: without one n types). Used
 * on an empty line, and when the viewer itself has the focus.
 */
export function viewerKey(k: BarKey, query: boolean): ViewerOp | undefined {
  if (k.ctrl || k.alt || k.meta) return undefined;
  switch (k.key) {
    case "g": return "start";
    case "G": return "end";
    case "/": return "search";
    case "n": return query ? "next" : undefined;
    case "N": return query ? "prev" : undefined;
  }
  return undefined;
}

/** A key in the bar's input. */
export function barKey(st: BarState, k: BarKey, view: BarView = { viewer: false, viewerQuery: false }): BarResult {
  const plain = !k.ctrl && !k.alt && !k.meta;
  if (k.ctrl && !k.alt && !k.meta) {
    if (k.key === "p") return { st: histBack(st), handled: true };
    if (k.key === "n") return { st: histForward(st), handled: true };
    return { st, handled: false }; // ctrl-c: the page cancels a run
  }
  if (!plain) return { st, handled: false };
  const items = current(st);
  switch (k.key) {
    case "Escape":
      if (st.busy) return { st: { ...st, sel: null }, action: { kind: "close" }, handled: true };
      if (listShown(st)) return { st: { ...st, hidden: true, sel: null }, handled: true };
      return { st, action: { kind: "close" }, handled: true };
    case "Enter": {
      if (st.busy) return { st, handled: true };
      const it = st.sel !== null && !st.hidden ? items[st.sel] : undefined;
      return run(st, it?.complete ? it.text : st.line);
    }
    case "Tab": {
      if (k.shift || !items.length) return { st, handled: true }; // tab stays in the input
      const it = items[st.sel ?? 0];
      return { st: { ...barType(st, it.text) }, handled: true };
    }
    case "ArrowUp":
      if (st.hpos !== null) return { st: histBack(st), handled: true };
      if (st.line === "" && st.hist.length) return { st: histBack(st), handled: true };
      if (!items.length) return { st, handled: true };
      return { st: { ...st, hidden: false, sel: st.sel === null ? items.length - 1 : st.sel === 0 ? null : st.sel - 1 }, handled: true };
    case "ArrowDown":
      if (st.hpos !== null) return { st: histForward(st), handled: true };
      if (!items.length) return { st, handled: true };
      return { st: { ...st, hidden: false, sel: st.sel === null ? 0 : Math.min(st.sel + 1, items.length - 1) }, handled: true };
    case "x":
      if (st.busy) return { st, action: { kind: "cancel" }, handled: true };
      break;
  }
  if (st.line === "" && view.viewer) {
    const op = viewerKey(k, view.viewerQuery);
    if (op) return { st, action: { kind: "viewer", op }, handled: true };
  }
  return { st, handled: false };
}
