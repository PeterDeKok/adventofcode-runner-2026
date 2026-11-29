import { describe, expect, it } from "vitest";
import { TOP, pick, resolveSel } from "./runsel";
import { RUNS_PAGE } from "./watchfold";

const runs = (...ids: string[]) => ids.map((id) => ({ id }));
const list = (n: number, from = 0) => Array.from({ length: n }, (_, i) => ({ id: `r${from + i}` }));

describe("the run list's selection", () => {
  it("stays on its run when a new one arrives above", () => {
    const before = runs("c", "b", "a");
    const sel = pick(before, 1); // b, details open
    expect(resolveSel(before, sel, true, RUNS_PAGE)).toMatchObject({ index: 1, row: "b", open: true });
    expect(resolveSel(runs("d", "c", "b", "a"), sel, true, RUNS_PAGE)).toEqual({ index: 2, id: "b", row: "b", open: true, limit: RUNS_PAGE });
    // Closed, the cursor follows its run too.
    expect(resolveSel(runs("d", "c", "b", "a"), sel, false, RUNS_PAGE)).toMatchObject({ index: 2, row: "b", open: false });
  });

  it("stays on its run when two arrive at once (a watch save: sample, then input)", () => {
    const sel = pick(runs("c", "b", "a"), 1);
    expect(resolveSel(runs("input", "sample", "c", "b", "a"), sel, true, RUNS_PAGE)).toMatchObject({ index: 3, id: "b", row: "b", open: true });
  });

  it("grows the page to keep its run shown when arrivals push it past the page", () => {
    const first = list(RUNS_PAGE, 10);
    const sel = pick(first, RUNS_PAGE - 1); // the last row of the page, open
    const after = [...list(2, 0), ...first];
    expect(resolveSel(after, sel, true, RUNS_PAGE)).toEqual({ index: RUNS_PAGE + 1, id: sel.id, row: sel.id, open: true, limit: 2 * RUNS_PAGE });
    // A page already showing it stays as it is.
    expect(resolveSel(after, sel, true, 3 * RUNS_PAGE).limit).toBe(3 * RUNS_PAGE);
  });

  it("closes the details of a run that is gone, rather than open another in its place", () => {
    const sel = pick(runs("c", "b", "a"), 1);
    expect(resolveSel(runs("c", "a"), sel, true, RUNS_PAGE)).toEqual({ index: 1, id: "a", row: "a", open: false, limit: RUNS_PAGE });
    // The last row gone: the cursor moves up to what is left.
    expect(resolveSel(runs("c"), pick(runs("c", "b"), 1), true, RUNS_PAGE)).toMatchObject({ index: 0, row: "c", open: false });
    expect(resolveSel([], sel, true, RUNS_PAGE)).toEqual({ index: 0, id: null, row: null, open: false, limit: RUNS_PAGE });
  });

  it("follows the top until a run is picked, and keeps the run once its details open", () => {
    expect(resolveSel(runs("b", "a"), TOP, false, RUNS_PAGE)).toMatchObject({ index: 0, id: null, row: "b" });
    expect(resolveSel(runs("c", "b", "a"), TOP, false, RUNS_PAGE)).toMatchObject({ index: 0, id: null, row: "c" });
    // Opened on the top row: its run is kept from then on.
    expect(resolveSel(runs("b", "a"), TOP, true, RUNS_PAGE)).toMatchObject({ index: 0, id: "b", open: true });
  });

  it("picks rows within the list", () => {
    expect(pick(runs("c", "b", "a"), 5)).toEqual({ id: "a", index: 2 });
    expect(pick(runs("c", "b", "a"), -1)).toEqual({ id: "c", index: 0 });
    expect(pick([], 1)).toEqual({ id: null, index: 0 });
  });
});
