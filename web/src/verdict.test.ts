import { describe, expect, it } from "vitest";
import { counted, verdictClass, verdictText } from "./verdict";

describe("verdictText", () => {
  it("says why a cancelled run was cancelled", () => {
    expect(verdictText({ verdict: "cancelled", reason: "cancel button" })).toBe("cancelled · cancel button");
    expect(verdictText({ verdict: "cancelled", reason: "client gone" })).toBe("cancelled · client gone");
    expect(verdictText({ verdict: "cancelled" })).toBe("cancelled");
  });
  it("shows other verdicts as words, without their reason", () => {
    expect(verdictText({ verdict: "timed_out", reason: "time limit 10m0s" })).toBe("timed out");
    expect(verdictText({ verdict: "failed", reason: "exit status 1" })).toBe("failed");
    expect(verdictText({ verdict: "correct" })).toBe("correct");
  });
});

describe("verdictClass", () => {
  it("is quiet for a cancelled run, not a failure", () => {
    expect(verdictClass("cancelled")).toBe("muted cancelled");
    expect(verdictClass("failed")).toBe("bad");
    expect(verdictClass("timed_out")).toBe("bad");
    expect(verdictClass("correct")).toBe("ok");
    expect(verdictClass("unverified")).toBe("warn");
    expect(verdictClass(undefined)).toBe("muted");
  });
});

describe("counted", () => {
  it("leaves cancelled runs out", () => {
    const runs = [{ id: "a", verdict: "correct" }, { id: "b", verdict: "cancelled" }, { id: "c", verdict: "failed" }];
    expect(counted(runs).map((r) => r.id)).toEqual(["a", "c"]);
  });
});
