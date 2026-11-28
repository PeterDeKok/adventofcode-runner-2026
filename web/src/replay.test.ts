import { describe, expect, it } from "vitest";
import { clampPos, defaultPace, fitScale, frameAt, frameIndexes, splitFrames, step, termSize } from "./replay";

describe("replay pacing", () => {
  const at = [0, 10, 20, 30, 40, 50]; // ns apart: real time is instant
  const frames = [0, 3]; // frames start at writes 0 and 3

  it("plays frames at a steady rate when there are frames", () => {
    expect(defaultPace(2)).toEqual({ kind: "fps", fps: 10 });
    expect(step(at, frames, 0, { kind: "fps", fps: 10 })).toEqual({ pos: 3, wait: 100 });
    expect(step(at, frames, 3, { kind: "fps", fps: 10 })).toEqual({ pos: 6, wait: 100 });
    expect(step(at, frames, 6, { kind: "fps", fps: 10 })).toBeNull();
  });

  it("plays real time write by write, long pauses shortened", () => {
    expect(defaultPace(0)).toEqual({ kind: "time", speed: 1 });
    expect(step([0, 5e9], [], 1, { kind: "time", speed: 1 })).toEqual({ pos: 2, wait: 1000 });
    expect(step([0, 2e6], [], 1, { kind: "time", speed: 2 })).toEqual({ pos: 2, wait: 1 });
    expect(step(at, [], 1, { kind: "fps", fps: 10 })?.pos).toBe(2); // no frames: write by write
  });

  it("keeps the position inside a shorter list (switching to one stream)", () => {
    expect(clampPos(120, 40)).toBe(40);
    expect(clampPos(12, 40)).toBe(12);
    expect(clampPos(-1, 40)).toBe(0);
  });
});

describe("frames within writes", () => {
  const H = "\x1b[H", C = "\x1b[2J";
  it("splits a buffered write at every frame start", () => {
    const w = [{ at_ns: 5, stream: "err", data: `${H}a\n${H}b\n${H}c\n` }, { at_ns: 9, stream: "out", data: "2\n" }];
    const s = splitFrames(w);
    expect(s.map((x) => x.data)).toEqual([`${H}a\n`, `${H}b\n`, `${H}c\n`, "2\n"]);
    expect(s.map((x) => x.at_ns)).toEqual([5, 5, 5, 9]);
    expect(frameIndexes(s)).toEqual([0, 1, 2]);
  });
  it("keeps home-then-clear as one frame, and text before the first start", () => {
    const s = splitFrames([{ at_ns: 1, data: `log\n${H}${C}a${H}${C}b` }]);
    expect(s.map((x) => x.data)).toEqual(["log\n", `${H}${C}a`, `${H}${C}b`]);
    expect(frameIndexes(s)).toEqual([1, 2]);
  });
  it("leaves writes without frames alone", () => {
    const w = [{ at_ns: 1, data: "plain\n" }];
    expect(splitFrames(w)).toEqual(w);
  });
});

describe("the replay terminal's size", () => {
  const H = "\x1b[H";
  it("fits the largest frame, colours not counted, within limits", () => {
    const grid = (n: number, w: number) => H + Array.from({ length: n }, () => "\x1b[32m" + "#".repeat(w) + "\x1b[0m").join("\n") + "\n";
    const steps = [{ data: grid(10, 20) }, { data: grid(120, 300) }];
    expect(termSize(steps, [0, 1])).toEqual({ cols: 300, rows: 122 });
    expect(termSize([{ data: grid(5, 5) }], [0])).toEqual({ cols: 160, rows: 60 });
    expect(termSize([{ data: grid(2000, 1) }], [0]).rows).toBe(1000);
    expect(termSize([{ data: "x".repeat(400) }], [])).toEqual({ cols: 160, rows: 60 }); // no frames: the default
  });
});

describe("frame counter", () => {
  const frames = [2, 5, 8]; // two writes of log text, then three frames of three writes
  it("counts the frame on screen and whether it is still being drawn", () => {
    expect(frameAt([], 3, 10)).toBeNull();
    expect(frameAt(frames, 0, 11)).toEqual({ frame: 0, of: 3, drawing: false });
    expect(frameAt(frames, 2, 11)).toEqual({ frame: 0, of: 3, drawing: false }); // before the first frame's first write
    expect(frameAt(frames, 3, 11)).toEqual({ frame: 1, of: 3, drawing: true });
    expect(frameAt(frames, 5, 11)).toEqual({ frame: 1, of: 3, drawing: false }); // frame 1 complete
    expect(frameAt(frames, 9, 11)).toEqual({ frame: 3, of: 3, drawing: true });
    expect(frameAt(frames, 11, 11)).toEqual({ frame: 3, of: 3, drawing: false }); // the end
  });
});

describe("fit zoom", () => {
  it("shrinks to the tighter side and never enlarges", () => {
    expect(fitScale(8000, 8000, 800, 400)).toBe(0.05);
    expect(fitScale(8000, 1000, 800, 400)).toBe(0.1);
    expect(fitScale(400, 300, 800, 600)).toBe(1);
    expect(fitScale(0, 300, 800, 600)).toBe(1);
  });
});
