import { describe, expect, it } from "vitest";
import { coloured, isHeatFile, nearestX, paletteEntry, paletteStyle, parseData, rowWidth, sortedSeries, styleRow, thinLine, ticks, type Frames } from "./viz";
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
  it("reads marks and timing per frame, never inherited by a delta", () => {
    const d = parseData([
      '{"frame":["...."],"marks":[{"cells":[[0,1],[0,2]],"style":"red"},{"poly":[[0,0],[5,9],[0,3]],"style":"#0f0"}],"hold":3,"fade_ms":500}',
      '{"delta":[],"h":1,"hold_ms":40,"fade":2}',
      '{"delta":[[0,0,"#"]],"h":1}',
    ].join("\n")) as Frames;
    expect(d.skipped).toBe(0);
    expect(d.frames[0].marks).toEqual([{ kind: "cells", pts: [0, 1, 0, 2], color: color256(1) }, { kind: "poly", pts: [0, 0, 5, 9, 0, 3], color: "#0f0" }]);
    expect(d.frames[0].hold).toEqual({ ticks: 3 });
    expect(d.frames[0].fade).toEqual({ ms: 500 });
    expect(d.frames[1]).toEqual({ delta: [], h: 1, hold: { ms: 40 }, fade: { ticks: 2 } });
    expect(d.frames[2]).toEqual({ delta: [[0, 0, "#"]], h: 1 });
    expect(d.width).toBe(4); // marks outside the grid do not grow it
  });
  it("drops malformed marks and points, keeps unknown colours for the viewer's accent", () => {
    const d = parseData('{"frame":["."],"marks":[{"cells":[[0,0],[1],["a",2],[0.5,1]],"style":"nocolour1"},{"poly":[]},{"other":[[0,0]]},7,{"cells":[[2,3]],"style":"bold"}]}\n') as Frames;
    expect(d.frames[0].marks).toEqual([{ kind: "cells", pts: [0, 0], color: null }, { kind: "cells", pts: [2, 3], color: null }]);
    expect((parseData('{"frame":["."],"marks":"x"}\n') as Frames).frames[0].marks).toBeUndefined();
  });
  it("takes ms over ticks, ignores bad timing, and applies defaults until the next defaults line", () => {
    const d = parseData([
      '{"defaults":{"hold":2,"fade_ms":300,"marks":[]}}',
      '{"frame":["."],"hold":1,"hold_ms":70}',
      '{"delta":[],"h":1,"hold":-1,"fade":"x"}',
      '{"defaults":{"fade":1}}',
      '{"delta":[],"h":1}',
      '{"defaults":{}}',
      '{"delta":[],"h":1}',
    ].join("\n")) as Frames;
    expect(d.skipped).toBe(0); // defaults lines are not skipped
    expect(d.frames.map((f) => [f.hold, f.fade])).toEqual([
      [{ ms: 70 }, { ms: 300 }],
      [{ ticks: 2 }, { ms: 300 }],
      [undefined, { ticks: 1 }],
      [undefined, undefined],
    ]);
  });
  it("ignores unknown fields, and marks and defaults in heat files", () => {
    const d = parseData('{"frame":["ab"],"future":{"x":1},"glow":true}\n{"delta":[],"h":1,"later":[1]}\n') as Frames;
    expect(d.skipped).toBe(0);
    expect(d.frames).toEqual([{ rows: ["ab"] }, { delta: [], h: 1 }]);
    const h = parseData('{"heat":{"scale":"gyr"}}\n{"defaults":{"hold":2}}\n{"frame":["A"],"enc":"u1","marks":[{"cells":[[0,0]]}],"hold":3}\n') as Frames;
    expect(h.skipped).toBe(0);
    expect(h.frames[0].marks).toBeUndefined();
    expect(h.frames[0].hold).toBeUndefined();
  });
  it("reads labels per frame, text and heat, never inherited by a delta", () => {
    const d = parseData([
      '{"frame":["...."],"labels":[{"cells":[[0,1,"12"],[3,9,"far"]],"style":"red"},{"cells":[[0,1,"B2"]]}]}',
      '{"delta":[],"h":1,"labels":[{"cells":[[0,0,"x"]],"style":"#0f0"}]}',
      '{"delta":[[0,0,"#"]],"h":1}',
    ].join("\n")) as Frames;
    expect(d.skipped).toBe(0);
    expect(d.frames[0].labels).toEqual([{ pts: [0, 1, 3, 9], texts: ["12", "far"], color: color256(1) }, { pts: [0, 1], texts: ["B2"], color: null }]);
    expect(d.frames[1]).toEqual({ delta: [], h: 1, labels: [{ pts: [0, 0], texts: ["x"], color: "#0f0" }] });
    expect(d.frames[2]).toEqual({ delta: [[0, 0, "#"]], h: 1 });
    expect(d.width).toBe(4); // labels outside the grid do not grow it
    // A heat line keeps its labels (and only them: marks and timing stay ignored there).
    const h = parseData([
      '{"heat":{"scale":"gyr"}}',
      '{"frame":["AB"],"enc":"u1","labels":[{"cells":[[0,1,"hi"]],"style":"cyan"}],"marks":[{"cells":[[0,0]]}],"hold":2}',
      '{"delta":[[0,0,"C"]],"h":1,"labels":[{"cells":[[0,0,"lo"]]}]}',
      '{"delta":[],"h":1}',
    ].join("\n")) as Frames;
    expect(h.skipped).toBe(0);
    expect(h.frames[0].labels).toEqual([{ pts: [0, 1], texts: ["hi"], color: color256(6) }]);
    expect(h.frames[0].marks).toBeUndefined();
    expect(h.frames[0].hold).toBeUndefined();
    expect(h.frames[1].labels).toEqual([{ pts: [0, 0], texts: ["lo"], color: null }]);
    expect(h.frames[2].labels).toBeUndefined();
  });
  it("drops malformed label groups and entries one by one", () => {
    const d = parseData('{"frame":["."],"labels":[{"cells":[[0,0,"ok"],[0,0],[1,2,3],[0.5,1,"a"],["a",1,"b"],[1,1,""],[2,2,"x","y"],[4,5,"ü€"]],"style":"nocolour1"},{"cells":[]},{"cells":[[0,0]]},{"poly":[[0,0,"a"]]},7,{"cells":[[2,3,"b"]],"style":"bold"}]}\n') as Frames;
    expect(d.skipped).toBe(0);
    expect(d.frames[0].labels).toEqual([{ pts: [0, 0, 4, 5], texts: ["ok", "ü€"], color: null }, { pts: [2, 3], texts: ["b"], color: null }]);
    for (const bad of ['"x"', "{}", "[[0,0,\"a\"]]", "null"]) expect((parseData(`{"frame":["."],"labels":${bad}}\n`) as Frames).frames[0].labels).toBeUndefined();
  });
  it("is null for anything else", () => {
    expect(parseData('{"level":"info"}\n')).toBeNull();
  });
  it("tells a heat file with no frames from an unknown shape", () => {
    const empty = '\n{"heat":{"scale":"gray"}}\n{"end":{"frames":0,"written":0,"dropped":0}}\n';
    expect(parseData(empty)).toBeNull();
    expect(isHeatFile(empty)).toBe(true);
    expect(isHeatFile('{"level":"info"}\n')).toBe(false);
    expect(isHeatFile('{"heat":[]}\n')).toBe(false);
    expect(isHeatFile("noise\n" + empty)).toBe(false);
    expect(isHeatFile("")).toBe(false);
  });
});

describe("ticks", () => {
  it("picks round steps", () => {
    expect(ticks(0, 97)).toEqual([0, 20, 40, 60, 80, 100]);
    expect(ticks(3, 76)).toEqual([0, 20, 40, 60, 80]);
    expect(ticks(0.1, 0.5)).toEqual([0.1, 0.2, 0.3, 0.4, 0.5]);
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
