import { describe, expect, it } from "vitest";
import { asMode, loadMode, modeFlag, nextMode, runVariant, saveMode, variantTag, variantTitle } from "./runmode";

describe("run mode switch", () => {
  it("cycles auto, speed, debug, draw", () => {
    expect(nextMode("auto")).toBe("speed");
    expect(nextMode("speed")).toBe("debug");
    expect(nextMode("debug")).toBe("draw");
    expect(nextMode("draw")).toBe("auto");
  });
  it("adds a flag to r and t only for an explicit mode", () => {
    expect(modeFlag("auto")).toBe("");
    expect(modeFlag("draw")).toBe(" -mode draw");
  });
  it("keeps the choice per browser, and survives storage that throws", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
    expect(loadMode(st)).toBe("auto");
    saveMode(st, "debug");
    expect(loadMode(st)).toBe("debug");
    m.set("aoc.mode", "fast");
    expect(loadMode(st)).toBe("auto");
    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } };
    expect(loadMode(broken)).toBe("auto");
    expect(() => saveMode(broken, "draw")).not.toThrow();
    expect(loadMode(undefined)).toBe("auto");
    expect(asMode(undefined)).toBe("auto");
  });
});

describe("run variant", () => {
  it("tags only debug and draw; older runs are speed", () => {
    expect(variantTag({})).toBeNull();
    expect(variantTag({ variant: "speed" })).toBeNull();
    expect(variantTag({ variant: "debug" })).toBe("debug");
    expect(variantTag({ variant: "draw" })).toBe("draw");
    expect(runVariant({})).toBe("speed");
  });
  it("tags profile runs as profile, never as speed", () => {
    expect(variantTag({ variant: "profile" })).toBe("profile");
    expect(runVariant({ variant: "profile" })).toBe("profile");
    expect(variantTitle({ variant: "profile" })).toContain("profiled, not a benchmark");
    expect(variantTitle({ variant: "draw" })).toBe("run in draw mode: its time includes debug output and drawing");
  });
});
