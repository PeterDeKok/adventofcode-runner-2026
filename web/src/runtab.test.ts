import { describe, expect, it } from "vitest";
import { drawSpace, fileLabels, fileTab, fileView, newerHint, shownTab, tabFile } from "./runtab";

describe("run details tabs", () => {
  it("name files without their extension, unless two would clash", () => {
    expect(fileLabels(["plate.jsonl", "front.jsonl", "water.jsonl"]).map((f) => f.label)).toEqual(["plate", "front", "water"]);
    expect(fileLabels(["plate.jsonl", "plate.png", "a/b.txt", "notes"]).map((f) => f.label)).toEqual(["plate.jsonl", "plate.png", "a/b", "notes"]);
  });
  it("keep the picked tab on a run that has it, else show the output", () => {
    const avail = ["output", "stdout", "stderr", fileTab("plate.jsonl"), fileTab("front.jsonl")];
    expect(shownTab(fileTab("plate.jsonl"), avail)).toBe("file:plate.jsonl");
    expect(shownTab(fileTab("water.jsonl"), avail)).toBe("output");
    expect(shownTab("stderr", avail)).toBe("stderr");
    expect(tabFile("file:a/b.txt")).toBe("a/b.txt");
    expect(tabFile("stdout")).toBeNull();
  });
  it("pick a viewer by the file's name", () => {
    expect(fileView("plate.jsonl")).toBe("data");
    expect(fileView("map.png")).toBe("image");
    expect(fileView("report.html")).toBe("page");
    expect(fileView("trace.log")).toBe("text");
    expect(fileView("README")).toBe("text");
    expect(fileView("dump.bin")).toBe("none");
  });
});

describe("the open run", () => {
  const runs = [
    { id: "c", seq: 15, label: "sample 1", verdict: "correct" },
    { id: "b", seq: 14, label: "input", verdict: "timed_out" },
    { id: "a", seq: 13, label: "input", verdict: "unverified" },
  ];
  it("says when newer runs arrived above it", () => {
    expect(newerHint(runs, "a")).toBe("▲ 2 newer runs: #15 · sample 1 · correct");
    expect(newerHint(runs, "b")).toBe("▲ 1 newer run: #15 · sample 1 · correct");
    expect(newerHint(runs, "c")).toBeNull();
    expect(newerHint(runs, null)).toBeNull();
  });
  it("sizes drawings to the room under the sticky parts, leaving margin to scroll", () => {
    expect(drawSpace(768, 84)).toBe(564);
    expect(drawSpace(400, 84)).toBe(200);
  });
});
