import { describe, expect, it } from "vitest";
import { runTab } from "./runtab";

describe("run details tab", () => {
  it("opens on draw when the run has drawings (frames, charts or both)", () => {
    expect(runTab("all", true, false)).toBe("draw");
  });
  it("opens on the output without drawings", () => {
    expect(runTab("all", false, false)).toBe("all");
  });
  it("switches to draw when the drawings arrive after the output, unless a tab was picked", () => {
    expect(runTab("all", true, false)).toBe("draw");
    expect(runTab("err", true, true)).toBe("err");
    expect(runTab("logs", true, true)).toBe("logs");
  });
  it("never shows draw without drawings", () => {
    expect(runTab("draw", false, false)).toBe("all");
    expect(runTab("draw", false, true)).toBe("all");
    expect(runTab("draw", true, true)).toBe("draw");
  });
});
