import { describe, expect, it } from "vitest";
import { boxHeight, clampHeight, HEIGHT_STEP, loadHeight, saveHeight, stepHeight } from "./boxheight";

describe("drawing box height", () => {
  it("clamps to the view's minimum and the room the window has, the room winning", () => {
    expect(clampHeight(500, 160, 800)).toBe(500);
    expect(clampHeight(40, 160, 800)).toBe(160);
    expect(clampHeight(2000, 160, 800)).toBe(800);
    expect(clampHeight(300.4, 160, 800)).toBe(300);
    // A window too small for the minimum: never taller than it has room for.
    expect(clampHeight(500, 160, 120)).toBe(120);
  });

  it("is automatic until a height is chosen, and a chosen one is clamped", () => {
    expect(boxHeight(47, null, 41, 800)).toBe(47);
    expect(boxHeight(47, 600, 41, 800)).toBe(600);
    expect(boxHeight(47, 1200, 41, 800)).toBe(800); // the window shrank since
    expect(boxHeight(47, 10, 41, 800)).toBe(41);
    // Automatic stays as the view works it out.
    expect(boxHeight(30, null, 41, 800)).toBe(30);
  });

  it("steps with the arrow keys, within bounds", () => {
    expect(stepHeight(300, "ArrowDown", false, 160, 800)).toBe(300 + HEIGHT_STEP);
    expect(stepHeight(300, "ArrowUp", false, 160, 800)).toBe(300 - HEIGHT_STEP);
    expect(stepHeight(300, "ArrowDown", true, 160, 800)).toBe(300 + 4 * HEIGHT_STEP);
    expect(stepHeight(790, "ArrowDown", false, 160, 800)).toBe(800);
    expect(stepHeight(170, "ArrowUp", true, 160, 800)).toBe(160);
    expect(stepHeight(300, "ArrowLeft", false, 160, 800)).toBeNull();
  });

  it("remembers a height per drawing name, forgets it, survives blocked storage", () => {
    const g = globalThis as { localStorage?: unknown };
    const had = Object.getOwnPropertyDescriptor(g, "localStorage");
    const store = new Map<string, string>();
    Object.defineProperty(g, "localStorage", {
      configurable: true,
      value: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v), removeItem: (k: string) => void store.delete(k) },
    });
    try {
      expect(loadHeight("grid.jsonl")).toBeNull();
      saveHeight("grid.jsonl", 412.6);
      expect(loadHeight("grid.jsonl")).toBe(413);
      expect(loadHeight("other.jsonl")).toBeNull();
      saveHeight("grid.jsonl", null);
      expect(loadHeight("grid.jsonl")).toBeNull();
      store.set("aoc.draw.height.bad.jsonl", "tall");
      expect(loadHeight("bad.jsonl")).toBeNull();
      store.set("aoc.draw.height.neg.jsonl", "-5");
      expect(loadHeight("neg.jsonl")).toBeNull();
      Object.defineProperty(g, "localStorage", { configurable: true, get: () => { throw new Error("blocked"); } });
      expect(loadHeight("grid.jsonl")).toBeNull();
      expect(() => saveHeight("grid.jsonl", 300)).not.toThrow();
      expect(() => saveHeight("grid.jsonl", null)).not.toThrow();
    } finally {
      if (had) Object.defineProperty(g, "localStorage", had);
      else delete g.localStorage;
    }
  });
});
