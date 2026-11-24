import { describe, expect, it } from "vitest";
import { clampPos, defaultPace, step } from "./replay";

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
