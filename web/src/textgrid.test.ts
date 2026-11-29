import { describe, expect, it } from "vitest";
import { plainRow, rowOf, type Shown } from "./framemodel";
import { frameGrid, inkOf, overviewRgba, runsOf, screenGrid } from "./textgrid";

const shown = (rows: string[], palette?: Shown["palette"]): Shown => ({ index: 0, gap: 0, rows: rows.map(rowOf), width: 0, painted: false, palette });

describe("text grid", () => {
  it("styles a frame's cells by its escapes, the palette where they leave it plain", () => {
    const red = { fg: "#f00" };
    const g = frameGrid(shown(["#.\x1b[32m#\x1b[0m#"], { "#": red }));
    const l = g.line(0)!;
    expect(l.length).toBe(4);
    expect(l.style(0)).toBe(red);
    expect(l.style(1)).toBeUndefined();
    expect(l.style(2)?.fg).not.toBe("#f00"); // the escape's green
    expect(l.style(3)).toBe(red);
    expect(g.line(1)).toBeUndefined();
    // the same row, the same line: the overview skips it
    expect(frameGrid(shown(["x"])).line(0)!.id).not.toBe(frameGrid(shown(["x"])).line(0)!.id);
    const f = { ...shown([]), rows: [plainRow("ab")] };
    expect(frameGrid(f).line(0)).toBe(frameGrid(f).line(0));
  });

  it("splits a line into runs of one style, wide characters alone", () => {
    const a = {}, b = { bold: true };
    const cells = [..."ab", ..."cd", "界", "e"].map((ch, i) => ({ ch, style: i < 2 ? a : b }));
    const runs = runsOf(screenGrid([cells]).line(0)!, 1, 99);
    expect(runs.map((r) => [r.c0, r.c1, r.text, r.single])).toEqual([[1, 2, "b", false], [2, 4, "cd", false], [4, 5, "界", true], [5, 6, "e", false]]);
    expect(screenGrid([cells, []]).text()).toBe("abcd界e\n");
  });

  it("colours an overview cell by its ink, over its background", () => {
    expect(overviewRgba(1, [255, 0, 0, 255], null, false)).toEqual([255, 0, 0, 255]);
    expect(overviewRgba(0.5, [255, 0, 0, 255], null, true)).toEqual([255, 0, 0, 77]);
    expect(overviewRgba(0.5, [255, 255, 255, 255], [0, 0, 0, 255], false)).toEqual([128, 128, 128, 255]);
    expect(inkOf(0.7)).toBe(1);
    expect(inkOf(0.035)).toBeCloseTo(0.1);
  });
});
