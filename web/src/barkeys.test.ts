import { describe, expect, it } from "vitest";
import type { Completion } from "./api";
import { barDone, barItems, barKey, barType, current, initBar, listShown, viewerKey, type BarKey, type BarState } from "./barkeys";

const k = (key: string, mods: Partial<BarKey> = {}): BarKey => ({ key, ...mods });
const typed = (line: string, items: Completion[] = [], hist: string[] = []) => barItems(barType(initBar("", hist), line), items, line);
/** Keys in order; the last result. */
function keys(st: BarState, ...ks: (string | BarKey)[]) {
  let r = { st, handled: false } as ReturnType<typeof barKey>;
  for (const x of ks) r = barKey(r.st, typeof x === "string" ? k(x) : x);
  return r;
}

const profile: Completion = { text: "profile ", help: "", complete: true };
const cookie: Completion = { text: "cookie ", help: "", complete: false };
const two = [{ text: "run ", help: "", complete: true }, { text: "runs ", help: "", complete: true }];

describe("enter and suggestions (decision 1)", () => {
  it("nothing is highlighted until ↑/↓ moves into the list: enter runs what is typed", () => {
    const st = typed("prof", [profile]);
    expect(st.sel).toBeNull();
    expect(keys(st, "Enter").action).toEqual({ kind: "run", line: "prof" });
  });
  it("enter runs a highlighted complete command", () => {
    expect(keys(typed("prof", [profile]), "ArrowDown", "Enter").action).toEqual({ kind: "run", line: "profile" });
  });
  it("a highlighted item that is no complete command runs what is typed", () => {
    expect(keys(typed("coo", [cookie]), "ArrowDown", "Enter").action).toEqual({ kind: "run", line: "coo" });
  });
  it("typing again clears the highlight", () => {
    const st = keys(typed("ru", two), "ArrowDown").st;
    expect(st.sel).toBe(0);
    expect(barType(st, "run").sel).toBeNull();
  });
  it("an empty line runs nothing", () => {
    expect(keys(typed("  "), "Enter").action).toBeUndefined();
  });
  it("a refresh of the same line's list keeps the highlight, pulled in when shorter; a new line's starts with none", () => {
    const st = keys(typed("ru", two), "ArrowDown", "ArrowDown").st;
    expect(barItems(st, two, "ru").sel).toBe(1);
    expect(barItems(st, two.slice(0, 1), "ru").sel).toBe(0);
    const next = barType(st, "run");
    expect(barItems(next, two, "run").sel).toBeNull();
  });
});

describe("tab and stale lists", () => {
  it("tab completes from the current line's list (the first, or the highlighted one)", () => {
    expect(keys(typed("prof", [profile]), "Tab").st.line).toBe("profile ");
    expect(keys(typed("ru", two), "ArrowDown", "ArrowDown", "Tab").st.line).toBe("runs ");
  });
  it("tab right after typing never completes from the previous line's list", () => {
    let st = typed("r", two); // the list for "r"
    st = barType(st, "rx");   // typed on; its list has not come yet
    expect(current(st)).toEqual([]);
    expect(listShown(st)).toBe(false);
    expect(keys(st, "Tab").st.line).toBe("rx");
    expect(keys(st, "Enter").action).toEqual({ kind: "run", line: "rx" });
  });
  it("a list that arrives for a line no longer typed is dropped", () => {
    const st = barType(initBar("", []), "prof");
    expect(barItems(st, two, "pro")).toBe(st);
  });
  it("after tab, a second tab waits for the completed line's list", () => {
    const st = keys(typed("pro", [profile]), "Tab").st;
    expect(keys(st, "Tab").st.line).toBe("profile ");
    expect(keys(barItems(st, [{ text: "profile 5 ", help: "", complete: true }], "profile "), "Tab").st.line).toBe("profile 5 ");
  });
  it("tab stays in the input even with nothing to complete", () => {
    expect(keys(typed("zz"), "Tab").handled).toBe(true);
    expect(keys(typed("zz"), k("Tab", { shift: true })).handled).toBe(true);
  });
});

describe("history (decision 3)", () => {
  const hist = ["fetch 1", "run 1", "submit 1"];
  it("↑ opens history only on an empty line, newest first; ↓ steps forward again", () => {
    const st = typed("", [], hist);
    expect(keys(st, "ArrowUp").st.line).toBe("submit 1");
    expect(keys(st, "ArrowUp", "ArrowUp").st.line).toBe("run 1");
    expect(keys(st, "ArrowUp", "ArrowUp", "ArrowUp", "ArrowUp").st.line).toBe("fetch 1");
    expect(keys(st, "ArrowUp", "ArrowUp", "ArrowDown").st.line).toBe("submit 1");
    expect(keys(st, "ArrowUp", "ArrowDown").st.line).toBe("");
  });
  it("on a typed line ↑/↓ move through the suggestions, never into history", () => {
    const st = typed("ru", two, hist);
    expect(keys(st, "ArrowUp").st).toMatchObject({ line: "ru", sel: 1 });
    expect(keys(st, "ArrowDown").st).toMatchObject({ line: "ru", sel: 0 });
  });
  it("ctrl-p / ctrl-n step through history at any time, and ↓ comes back to the half-typed line", () => {
    const st = typed("ben", [], hist);
    const p = k("p", { ctrl: true }), n = k("n", { ctrl: true });
    expect(keys(st, p).st.line).toBe("submit 1");
    expect(keys(st, p, p).st.line).toBe("run 1");
    expect(keys(st, p, p, n).st.line).toBe("submit 1");
    expect(keys(st, p, p, n, n).st.line).toBe("ben");
    expect(keys(st, p, p, "ArrowDown", "ArrowDown").st.line).toBe("ben");
    expect(keys(st, p).handled).toBe(true); // not the browser's print
  });
  it("typing leaves history: the recalled line is kept, ↑ no longer steps back", () => {
    const st = barType(keys(typed("", [], hist), "ArrowUp").st, "submit 12");
    expect(st.hpos).toBeNull();
    expect(keys(st, "ArrowUp").st.line).toBe("submit 12");
  });
  it("running adds the line to history once (not twice in a row)", () => {
    const r = keys(typed("run 1", [], hist), "Enter");
    expect(r.st.hist).toEqual([...hist, "run 1"]);
    expect(keys(typed("submit 1", [], hist), "Enter").st.hist).toBe(hist);
  });
  it("with one suggestion ↓ highlights it and ↑ goes back to the typed line, not into history", () => {
    const st = typed("prof", [profile], hist);
    const down = keys(st, "ArrowDown").st;
    expect(down.sel).toBe(0);
    expect(keys(down, "ArrowDown").st.sel).toBe(0);
    expect(keys(down, "ArrowUp").st).toMatchObject({ sel: null, line: "prof", hpos: null });
  });
  it("on an empty line with no history ↑ moves into the suggestions", () => {
    expect(keys(typed("", two), "ArrowUp").st.sel).toBe(1);
  });
});

describe("esc (decision 4)", () => {
  it("first hides the suggestions, then closes the bar", () => {
    const st = keys(typed("ru", two), "ArrowDown").st;
    const once = keys(st, "Escape");
    expect(once.action).toBeUndefined();
    expect(listShown(once.st)).toBe(false);
    expect(once.st.sel).toBeNull();
    expect(keys(once.st, "Escape").action).toEqual({ kind: "close" });
  });
  it("closes at once when no list is shown", () => {
    expect(keys(typed("zz"), "Escape").action).toEqual({ kind: "close" });
  });
  it("typing or ↓ shows the list again", () => {
    const hid = keys(typed("ru", two), "Escape").st;
    expect(keys(hid, "ArrowDown").st).toMatchObject({ hidden: false, sel: 0 });
    expect(barType(hid, "run").hidden).toBe(false);
  });
  it("during a run hides the bar at once (the run goes on)", () => {
    const st = keys(typed("run 1", two), "Enter").st;
    expect(st.busy).toBe(true);
    expect(keys(st, "Escape").action).toEqual({ kind: "close" });
  });
});

describe("with the page's confirm dialog up", () => {
  it("enter and esc in the input do nothing: no answer (the page never sees them), no run, no close", () => {
    const st = typed("run 2", two);
    for (const key of ["Enter", "Escape"]) {
      const r = barKey(st, k(key), { viewer: false, confirming: true });
      expect(r.handled).toBe(true); // stopped at the bar
      expect(r.action).toBeUndefined();
    }
  });
});

describe("while a command runs", () => {
  const busy = keys(typed("run 1"), "Enter").st;
  it("enter is blocked, typing is not", () => {
    const r = keys(busy, "Enter");
    expect(r.handled).toBe(true);
    expect(r.action).toBeUndefined();
    expect(barType(busy, "run 2").line).toBe("run 2");
  });
  it("a typed x is text: typing \"fix\" does not cancel; ctrl-c is the page's (it cancels)", () => {
    let st = busy;
    for (const c of "fix") {
      const r = barKey(st, k(c));
      expect(r.handled).toBe(false);
      expect(r.action).toBeUndefined();
      st = barType(st, st.line + c);
    }
    expect(keys(busy, k("c", { ctrl: true })).handled).toBe(false);
  });
  it("when it ends: a success clears the line it ran, unless it was changed meanwhile; a failure keeps it", () => {
    expect(barDone(busy, true)).toMatchObject({ line: "", busy: false });
    expect(barDone(busy, false)).toMatchObject({ line: "run 1", busy: false });
    expect(barDone(barType(busy, "run 2"), true)).toMatchObject({ line: "run 2", busy: false });
  });
});

describe("output viewer keys (decision 5; no printable key is a hotkey in the input)", () => {
  const view = { viewer: true };
  it("printable keys are text, plain or with shift, even on an empty line with output shown", () => {
    for (const key of ["g", "G", "/", "n", "N", "x", "X", "?", ":"]) {
      expect(barKey(typed(""), k(key, { shift: key !== key.toLowerCase() }), view).handled).toBe(false);
    }
  });
  it("goto typed after output appears goes into the line", () => {
    let st = typed("");
    for (const c of "goto") {
      expect(barKey(st, k(c), view).handled).toBe(false);
      st = barType(st, st.line + c);
    }
    expect(st.line).toBe("goto");
  });
  it("ctrl-f opens the viewer's search and PgUp / PgDn scroll it, whatever the line holds", () => {
    for (const line of ["", "run 1"]) {
      expect(barKey(typed(line), k("f", { ctrl: true }), view)).toMatchObject({ handled: true, action: { kind: "viewer", op: "search" } });
      expect(barKey(typed(line), k("PageUp"), view).action).toEqual({ kind: "viewer", op: "pageUp" });
      expect(barKey(typed(line), k("PageDown"), view).action).toEqual({ kind: "viewer", op: "pageDown" });
    }
  });
  it("Home / End: the viewer's start / end on an empty line, the caret on a typed one", () => {
    expect(barKey(typed(""), k("Home"), view).action).toEqual({ kind: "viewer", op: "start" });
    expect(barKey(typed(""), k("End"), view).action).toEqual({ kind: "viewer", op: "end" });
    expect(barKey(typed("run"), k("Home"), view).handled).toBe(false);
    expect(barKey(typed("run"), k("End"), view).handled).toBe(false);
  });
  it("without output these keys are the input's (ctrl-f too)", () => {
    expect(barKey(typed(""), k("f", { ctrl: true })).handled).toBe(false);
    expect(barKey(typed(""), k("Home")).handled).toBe(false);
  });
  it("with the viewer itself focused: g / G, /, n / N (with a query), and the same keys as from the input", () => {
    expect(viewerKey(k("g"), false)).toBe("start");
    expect(viewerKey(k("G"), false)).toBe("end");
    expect(viewerKey(k("/"), false)).toBe("search");
    expect(viewerKey(k("n"), false)).toBeUndefined();
    expect(viewerKey(k("n"), true)).toBe("next");
    expect(viewerKey(k("N"), true)).toBe("prev");
    expect(viewerKey(k("f", { ctrl: true }), false)).toBe("search");
    expect(viewerKey(k("Home"), false)).toBe("start");
    expect(viewerKey(k("PageDown"), false)).toBe("pageDown");
    expect(viewerKey(k("g", { ctrl: true }), false)).toBeUndefined();
    expect(viewerKey(k("x"), true)).toBeUndefined();
  });
});
