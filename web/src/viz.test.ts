import { describe, expect, it } from "vitest";
import { coloured, drawCandidates, drawings, paletteEntry, paletteStyle, parseData, rowWidth, styleRow, ticks } from "./viz";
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
  it("keeps frames files, one drawing each; points files are charts", () => {
    const got = drawings([
      { name: "grid.jsonl", text: '{"frame":["#."]}\n{"frame":[".#"]}\n' },
      { name: "queue.jsonl", text: '{"x":1,"y":2}\n' },
      { name: "log.jsonl", text: '{"level":"info"}\n' },
      { name: "path.jsonl", text: '{"frame":["@"],"label":"step 1"}\n' },
    ]);
    expect(got.map((d) => [d.name, d.data.frames.length])).toEqual([["grid.jsonl", 2], ["path.jsonl", 1]]);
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
