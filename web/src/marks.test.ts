import { describe, expect, it } from "vitest";
import { exportSteps, LOOKBACK, marksBounds, Timeline } from "./marks";
import { parseData, type Frame, type Frames, type Mark } from "./viz";

const frames = (text: string): Frame[] => (parseData(text) as Frames).frames;
const mark = (y: number, x: number): Mark[] => [{ kind: "cells", pts: [y, x], color: "red" }];

describe("Timeline", () => {
  it("plays a file without holds one frame per tick", () => {
    const tl = new Timeline(frames('{"frame":["a"]}\n{"frame":["b"]}\n{"delta":[],"h":1}\n'), 10);
    expect(tl.tick).toBe(100);
    expect([...tl.start]).toEqual([0, 100, 200, 300]);
    expect(tl.fades).toBe(false);
    expect([0, 99, 100, 250, 1e9].map((t) => tl.indexAt(t))).toEqual([0, 0, 1, 2, 2]);
  });
  it("adds up holds in ticks and in ms, the defaults line's for frames without their own", () => {
    const text = [
      '{"frame":["a"],"hold":3}', // 3 ticks
      '{"defaults":{"hold_ms":250}}',
      '{"delta":[],"h":1}', // the defaults: 250 ms
      '{"delta":[],"h":1,"hold":2}', // its own: 2 ticks
      '{"defaults":{}}',
      '{"delta":[],"h":1}', // reset: 1 tick
    ].join("\n");
    const tl = new Timeline(frames(text), 20); // a tick is 50 ms
    expect([...tl.start]).toEqual([0, 150, 400, 500, 550]);
    expect(tl.dur(1)).toBe(250);
    // The fps changes ticks, not ms.
    expect([...new Timeline(frames(text), 10).start]).toEqual([0, 300, 550, 750, 850]);
  });
  it("passes over a frame that lasts nothing", () => {
    const tl = new Timeline(frames('{"frame":["a"]}\n{"frame":["b"],"hold":0}\n{"frame":["c"]}\n'), 10);
    expect([...tl.start]).toEqual([0, 100, 100, 200]);
    expect(tl.indexAt(100)).toBe(2);
  });
});

describe("Timeline.layers", () => {
  // Frame 0 marked, fading over 4 ticks; frames 1 to 5 plain; a tick is 100 ms.
  const fs: Frame[] = [{ rows: ["."], marks: mark(0, 0), fade: { ticks: 4 } }, ...Array.from({ length: 5 }, () => ({ delta: [], h: 1 }) as Frame)];
  const tl = new Timeline(fs, 10);
  it("draws a frame's own marks at full strength while it shows", () => {
    expect(tl.layers(0, 0)).toEqual([{ marks: fs[0].marks, alpha: 1 }]);
    expect(tl.layers(0, 50)).toEqual([{ marks: fs[0].marks, alpha: 1 }]);
  });
  it("fades them linearly after the frame ends, paused at a frame's start", () => {
    const alpha = (i: number, t = tl.start[i]) => tl.layers(i, t).map((l) => l.alpha);
    expect(alpha(1)).toEqual([1]); // it has just ended
    expect(alpha(2)).toEqual([0.75]);
    expect(alpha(3)).toEqual([0.5]);
    expect(alpha(3, 350)).toEqual([0.375]); // playing: between frames
    expect(alpha(5)).toEqual([]); // gone after 4 ticks
  });
  it("draws older marks under newer ones; without a fade they go with their frame", () => {
    const own = mark(1, 1), other = mark(2, 2);
    const g = new Timeline([fs[0], { delta: [], h: 1, marks: other }, { delta: [], h: 1, marks: own }], 10);
    expect(g.layers(2, 200)).toEqual([{ marks: fs[0].marks, alpha: 0.75 }, { marks: own, alpha: 1 }]);
  });
  it("fades in ms whatever the fps", () => {
    const g = new Timeline([{ rows: ["."], marks: mark(0, 0), fade: { ms: 1000 } }, { delta: [], h: 1, hold: { ms: 500 } }, { delta: [], h: 1 }], 50);
    expect(g.layers(2, g.start[2]).map((l) => l.alpha)).toEqual([0.5]);
  });
  it("looks back LOOKBACK frames at most", () => {
    const n = LOOKBACK + 10;
    const g: Frame[] = [{ rows: ["."], marks: mark(0, 0), fade: { ms: 1e9 } }];
    for (let k = 1; k < n; k++) g.push({ delta: [], h: 1 });
    const line = new Timeline(g, 10);
    expect(line.layers(LOOKBACK, line.start[LOOKBACK])).toHaveLength(1);
    expect(line.layers(LOOKBACK + 1, line.start[LOOKBACK + 1])).toEqual([]);
  });
  it("is empty without marks, and out of range", () => {
    expect(tl.layers(5, 500)).toEqual([]); // frame 0 faded out at 500
    expect(tl.layers(-1, 0)).toEqual([]);
    expect(tl.layers(99, 0)).toEqual([]);
  });
});

describe("exportSteps", () => {
  it("is one step per frame a tick apart without holds and fades (as before)", () => {
    const tl = new Timeline(frames('{"frame":["a"]}\n{"frame":["b"]}\n{"frame":["c"]}\n'), 10);
    expect(exportSteps(tl)).toEqual({ frame: [0, 1, 2], times: [0, 100, 200], last: 100 });
  });
  it("follows holds, the last frame shown for its own", () => {
    const tl = new Timeline(frames('{"frame":["a"],"hold":3}\n{"frame":["b"],"hold_ms":250}\n'), 10);
    expect(exportSteps(tl)).toEqual({ frame: [0, 1], times: [0, 300], last: 250 });
  });
  it("adds stills a tick apart while marks fade, and one to show them gone", () => {
    // Frame 0 (marked, fades 250 ms) then frame 1 held 6 ticks: fading until 350.
    const tl = new Timeline([{ rows: ["."], marks: mark(0, 0), fade: { ms: 250 } }, { delta: [], h: 1, hold: { ticks: 6 } }, { delta: [], h: 1 }], 10);
    expect(exportSteps(tl)).toEqual({ frame: [0, 1, 1, 1, 1, 2], times: [0, 100, 200, 300, 400, 700], last: 100 });
  });
  it("adds none while frames are a tick long anyway", () => {
    const tl = new Timeline([{ rows: ["."], marks: mark(0, 0), fade: { ticks: 2 } }, { delta: [], h: 1 }, { delta: [], h: 1 }], 10);
    expect(exportSteps(tl).times).toEqual([0, 100, 200]);
  });
});

describe("marksBounds", () => {
  it("covers highlighted cells within the grid and poly vertices clamped to it", () => {
    const content = { w: 10, h: 5 };
    expect(marksBounds([], content)).toBeNull();
    expect(marksBounds([{ marks: [{ kind: "cells", pts: [1, 2, 3, 4, 9, 9], color: null }], alpha: 1 }], content)).toEqual({ c0: 2, r0: 1, c1: 5, r1: 4 });
    expect(marksBounds([{ marks: [{ kind: "poly", pts: [-3, 1, 2, 20], color: null }], alpha: 0.5 }], content)).toEqual({ c0: 1, r0: 0, c1: 10, r1: 3 });
  });
});
