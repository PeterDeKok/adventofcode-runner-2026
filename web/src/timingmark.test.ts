import { describe, expect, it } from "vitest";
import { benchTimingMark, bestText, boxTimingMark, runTimingMark } from "./timingmark";

describe("timing marks", () => {
  it("say a speed run fell back, with the reason", () => {
    const note = "timing harness: the VM's guest agent (from an older aoc) does not report solve times; timed as a process";
    expect(runTimingMark({ timing: "process", timing_note: note, variant: "speed" })).toEqual({ mark: "~", title: note, quiet: false });
    expect(runTimingMark({ timing: "process", timing_note: note })?.quiet).toBe(false); // older runs: speed
  });
  it("mark debug and draw runs quietly", () => {
    const m = runTimingMark({ timing: "process", timing_note: "debug mode: timed as a process (the timing harness times speed runs only)", variant: "debug" });
    expect(m).toEqual({ mark: "p", title: "debug run: timed as a process (the timing harness times speed runs only)", quiet: true });
    expect(runTimingMark({ timing: "process", variant: "draw" })?.quiet).toBe(true);
  });
  it("leave harness and plain process runs alone", () => {
    expect(runTimingMark({ timing: "harness", variant: "speed" })).toBeNull();
    expect(runTimingMark({ variant: "speed" })).toBeNull();
  });
  it("mark benchmarks that fell back", () => {
    expect(benchTimingMark({ timing: "process", timing_note: "timing harness: it did not build; timed as a process" }))
      .toEqual({ mark: "~", title: "timing harness: it did not build; timed as a process", quiet: false });
    expect(benchTimingMark({ timing: "harness" })).toBeNull();
    expect(benchTimingMark({})).toBeNull();
  });
  it("mark totals that mix solve and process times", () => {
    expect(boxTimingMark({ timing: "mixed" })?.mark).toBe("~");
    expect(boxTimingMark({ timing: "mixed" })?.quiet).toBe(false);
    expect(boxTimingMark({ timing: "harness" })?.mark).toBe("⏱");
    expect(boxTimingMark({})).toBeNull();
    expect(boxTimingMark(null)).toBeNull();
  });
});

describe("the part line's best time", () => {
  it("labels a harness benchmark median", () => {
    const b = bestText({ ns: 23_000, timing: "harness", source: "bench" });
    expect(b.text).toBe("23 µs ⏱ bench");
    expect(b.title).toMatch(/^benchmark median · the solve call alone/);
  });
  it("labels a harness run", () => {
    expect(bestText({ ns: 5_500, timing: "harness", source: "run" }).text).toBe("5.5 µs ⏱");
  });
  it("labels a process time as one", () => {
    const b = bestText({ ns: 2_200_000, timing: "process", source: "run" });
    expect(b.text).toBe("2.2 ms");
    expect(b.title).toBe("fastest correct speed run · process time, start to exit (no solve time from aoc's timing harness)");
  });
  it("has nothing without a time", () => {
    expect(bestText({}).text).toBe("–");
  });
});
