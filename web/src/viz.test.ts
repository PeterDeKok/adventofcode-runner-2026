import { describe, expect, it } from "vitest";
import { coloured, drawCandidates, drawings, nearestX, paletteEntry, paletteStyle, parseData, rowWidth, sortedSeries, styleRow, thinLine, ticks } from "./viz";
import { color256 } from "./ansi";

describe("parseData", () => {
  it("reads points per series", () => {
    const d = parseData('{"x":1,"y":5,"series":"queue"}\n{"x":2,"y":7,"series":"queue"}\n{"x":1,"y":1}\nnoise\n');
    expect(d).toEqual({ kind: "points", series: [{ name: "queue", points: [[1, 5], [2, 7]] }, { name: "", points: [[1, 1]] }], skipped: 1 });
  });
  it("reads frames", () => {
    const d = parseData('{"frame":["#.",".#"],"label":"step 1"}\n{"frame":[".#","#."]}\n');
    expect(d).toEqual({ kind: "frames", frames: [{ label: "step 1", rows: ["#.", ".#"] }, { rows: [".#", "#."] }], skipped: 0, chars: ["#", "."], width: 2, height: 2 });
  });
  it("reads compact frames: n, deltas, the end line; a chart's end line is not skipped", () => {
    const d = parseData('{"frame":["...."],"n":1}\n{"delta":[[0,1,"#",[2,"O"]]],"h":1,"n":3,"label":"x"}\n{"end":{"frames":3,"written":2,"dropped":1}}\n');
    expect(d).toEqual({
      kind: "frames", skipped: 0, chars: [".", "#", "O"], width: 4, height: 1, end: { frames: 3, written: 2, dropped: 1 },
      frames: [{ rows: ["...."], n: 1 }, { delta: [[0, 1, "#", [2, "O"]]], h: 1, n: 3, label: "x" }],
    });
    const c = parseData('{"x":1,"y":2}\n{"end":{}}\n');
    expect(c).toEqual({ kind: "points", series: [{ name: "", points: [[1, 2]] }], skipped: 0 });
  });
  it("skips malformed deltas", () => {
    for (const bad of ['[[0]]', '[[0,-2,"#"]]', '[[0,0,[1]]]', '[[0,0,3]]', '"x"']) {
      const d = parseData(`{"frame":["."]}\n{"delta":${bad},"h":1}\n`);
      expect(d?.kind === "frames" && d.skipped).toBe(1);
    }
  });
  it("is null for anything else", () => {
    expect(parseData('{"level":"info"}\n')).toBeNull();
  });
});

describe("ticks", () => {
  it("picks round steps", () => {
    expect(ticks(0, 97)).toEqual([0, 20, 40, 60, 80, 100]);
    expect(ticks(3, 76)).toEqual([0, 20, 40, 60, 80]);
    expect(ticks(0.1, 0.5)).toEqual([0.1, 0.2, 0.3, 0.4, 0.5]);
  });
});

describe("drawings", () => {
  it("loads the run's data files, small enough, in name order", () => {
    expect(drawCandidates([
      { name: "b.jsonl", size: 10 }, { name: "a.ndjson", size: 10 }, { name: "pic.png", size: 10 }, { name: "huge.jsonl", size: 64 << 20 }, { name: "thinned.jsonl", size: 32 << 20 },
    ])).toEqual(["a.ndjson", "b.jsonl", "thinned.jsonl"]);
  });
  const frameA = { name: "grid.jsonl", text: '{"frame":["#."]}\n{"frame":[".#"]}\n' };
  const frameB = { name: "path.jsonl", text: '{"frame":["@"],"label":"step 1"}\n' };
  const chartA = { name: "queue.jsonl", text: '{"x":1,"y":2}\n{"x":2,"y":3,"series":"b"}\n' };
  const chartB = { name: "cost.jsonl", text: '{"x":1,"y":5}\n' };
  const other = { name: "log.jsonl", text: '{"level":"info"}\n' };
  const empty = { name: "empty.jsonl", text: "" };
  const shape = (got: ReturnType<typeof drawings>) => got.map((d) => [d.name, d.data.kind]);
  it("frames only: one player each, in the order given", () => {
    expect(shape(drawings([frameA, other, frameB]))).toEqual([["grid.jsonl", "frames"], ["path.jsonl", "frames"]]);
  });
  it("charts only: one chart each, so the run still gets a draw tab", () => {
    const got = drawings([other, chartA, chartB]);
    expect(shape(got)).toEqual([["queue.jsonl", "points"], ["cost.jsonl", "points"]]);
    const q = got[0].data;
    expect(q.kind === "points" && q.series.map((s) => [s.name, s.points.length])).toEqual([["", 1], ["b", 1]]);
  });
  it("mixed: frames players first, then charts", () => {
    expect(shape(drawings([chartA, frameA, other, chartB, frameB]))).toEqual([
      ["grid.jsonl", "frames"], ["path.jsonl", "frames"], ["queue.jsonl", "points"], ["cost.jsonl", "points"],
    ]);
  });
  it("none: no data in a known shape, or no files", () => {
    expect(drawings([other, empty])).toEqual([]);
    expect(drawings([])).toEqual([]);
  });
});

describe("big charts", () => {
  it("sorts a series and finds its bounds without spreading it (no stack limit)", () => {
    const pts: [number, number][] = [];
    for (let i = 300000; i > 0; i--) pts.push([i, i % 7 === 0 ? -i : i]);
    const s = sortedSeries(pts);
    expect([s.pts[0][0], s.pts[s.pts.length - 1][0], s.x0, s.x1, s.y0, s.y1]).toEqual([1, 300000, 1, 300000, -299999, 300000]);
  });
  it("thins to first, lowest, highest and last per column, keeping peaks; short series as they are", () => {
    const short: [number, number][] = [[0, 1], [1, 2]];
    expect(thinLine(short, 0, 1, 10)).toBe(short);
    const pts: [number, number][] = [];
    for (let i = 0; i < 10000; i++) pts.push([i, i === 4321 ? 1e6 : i === 8765 ? -1e6 : i % 10]);
    const got = thinLine(pts, 0, 9999, 100);
    expect(got.length).toBeLessThanOrEqual(400);
    expect(got[0]).toEqual([0, 0]);
    expect(got[got.length - 1]).toEqual([9999, 9]);
    expect(got).toContainEqual([4321, 1e6]);
    expect(got).toContainEqual([8765, -1e6]);
    expect(got.every((p, i) => i === 0 || p[0] > got[i - 1][0])).toBe(true);
  });
  it("finds the nearest x by binary search, the lower one on a tie", () => {
    const pts: [number, number][] = [[0, 10], [2, 20], [5, 50]];
    expect([-3, 0, 0.9, 1, 1.1, 3.4, 3.6, 9].map((x) => nearestX(pts, x)[1])).toEqual([10, 10, 10, 10, 20, 20, 50, 50]);
  });
});

describe("coloured frames", () => {
  it("applies a palette to the frames after it, until the next one; palette lines are not skipped", () => {
    const d = parseData([
      '{"frame":["#."]}',
      '{"palette":{"#":"green","O":"#e06c75",".":"dim","xx":"red","?":"not a colour!"}}',
      '{"frame":["#O"]}',
      '{"frame":[".#"]}',
      '{"palette":{}}',
      '{"frame":["##"]}',
    ].join("\n"));
    expect(d?.kind).toBe("frames");
    if (d?.kind !== "frames") return;
    expect(d.skipped).toBe(0);
    expect(d.frames.map((f) => f.palette)).toEqual([
      undefined,
      { "#": { fg: color256(2) }, O: { fg: "#e06c75" }, ".": { dim: true } },
      { "#": { fg: color256(2) }, O: { fg: "#e06c75" }, ".": { dim: true } },
      undefined,
    ]);
    expect(d.frames.map(coloured)).toEqual([false, true, true, false]);
  });
  it("knows the 16 ANSI names, CSS names and hex, dim and bold", () => {
    expect(paletteStyle("red")).toEqual({ fg: color256(1) });
    expect(paletteStyle("bright_red")).toEqual({ fg: color256(9) });
    expect(paletteStyle("Bright Black")).toEqual({ fg: color256(8) });
    expect(paletteStyle("brightWhite")).toEqual({ fg: color256(15) });
    expect(paletteStyle("rebeccapurple")).toEqual({ fg: "rebeccapurple" });
    expect(paletteStyle("#abc")).toEqual({ fg: "#abc" });
    expect(paletteStyle("bold")).toEqual({ bold: true });
    expect(paletteStyle("#12")).toBeNull();
    expect(paletteStyle(3)).toBeNull();
  });
  it("splits a glyph off a palette value", () => {
    expect(paletteEntry("red arrow-up")).toEqual({ style: { fg: color256(1) }, glyph: "arrow-up" });
    expect(paletteEntry("bright red Block")).toEqual({ style: { fg: color256(9) }, glyph: "block" });
    expect(paletteEntry("ring")).toEqual({ style: {}, glyph: "ring" });
    expect(paletteEntry("#abc")).toEqual({ style: { fg: "#abc" } });
    expect(paletteEntry("red spiral")).toBeNull();
  });
  it("lets a row's own ANSI codes win over the palette for their cells", () => {
    const pal = { "#": { fg: "green" }, ".": { dim: true } };
    const runs = styleRow("#.\x1b[31m#.\x1b[0m#", pal);
    expect(runs).toEqual([
      { text: "#", style: { fg: "green" } },
      { text: ".", style: { dim: true } },
      { text: "#.", style: { fg: color256(1) } },
      { text: "#", style: { fg: "green" } },
    ]);
  });
  it("measures rows without their escapes", () => {
    expect(rowWidth("\x1b[31m##\x1b[0m.")).toBe(3);
    expect(rowWidth("é#")).toBe(2);
  });
  it("leaves frames without colour as they were", () => {
    const d = parseData('{"frame":["#.",".#"],"label":"step 1"}\n');
    expect(d).toEqual({ kind: "frames", frames: [{ label: "step 1", rows: ["#.", ".#"] }], skipped: 0, chars: ["#", "."], width: 2, height: 2 });
    if (d?.kind === "frames") expect(coloured(d.frames[0])).toBe(false);
  });
});
