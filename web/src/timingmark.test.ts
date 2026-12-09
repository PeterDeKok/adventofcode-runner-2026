import { describe, expect, it } from "vitest";
import { benchModeMark, benchTimingMark, bestText, boxTimingMark, runTimingMark, shownTime } from "./timingmark";

describe("timing marks", () => {
  it("mark runs made while benchmark mode was on", () => {
    expect(benchModeMark({ bench: "turbo off (bench mode)" })?.mark).toBe("t");
    expect(benchModeMark({ bench: "dev: warm VM, not a benchmark; turbo off (bench mode)" })?.quiet).toBe(false);
    expect(benchModeMark({ bench: "dev: warm VM, not a benchmark" })).toBeNull();
    expect(benchModeMark({})).toBeNull();
  });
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
  it("mark profile runs quietly, with the loop's median call as their time", () => {
    const r = { variant: "profile" as const, timing: "process" as const, metrics: { wall_ns: 12e9 }, profile: { calls: 900, median_ns: 4_600_000 } };
    expect(runTimingMark(r)).toEqual({ mark: "prof", title: expect.stringContaining("profiled, not a benchmark"), quiet: true });
    expect(shownTime(r)).toEqual({ ns: 4_600_000, solve: false });
    expect(shownTime({ metrics: { wall_ns: 5, solve_ns: 3 } })).toEqual({ ns: 3, solve: true });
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
    const b = bestText({ ns: 23_000, timing: "harness", source: "bench", canonical: true });
    expect(b.text).toBe("23 µs ⏱ bench");
    expect(b.title).toMatch(/^benchmark median of the code now · the solve call alone/);
  });
  it("labels a harness run as a dev run", () => {
    expect(bestText({ ns: 5_500, timing: "harness", source: "run" }).text).toBe("5.5 µs ⏱ dev");
  });
  it("labels a process time as one", () => {
    const b = bestText({ ns: 2_200_000, timing: "process", source: "run" });
    expect(b.text).toBe("2.2 ms dev");
    expect(b.title).toBe("no benchmark of the code now: its fastest correct dev run (not a benchmark) · process time, start to exit (no solve time from aoc's timing harness)");
  });
  it("marks a benchmark that failed the gate", () => {
    const b = bestText({ ns: 23_000, timing: "harness", source: "bench", canonical: false });
    expect(b.text).toBe("23 µs ⏱ bench ≈");
    expect(b.title).toMatch(/^benchmark median of the code now \(gate failed: not comparable\) · /);
    expect(bestText({ ns: 23_000, timing: "harness", source: "bench", canonical: true }).text).toBe("23 µs ⏱ bench");
  });
  it("marks a benchmark of an older method with °", () => {
    const b = bestText({ ns: 23_000, timing: "harness", source: "bench", canonical: true, older_method: true });
    expect(b.text).toBe("23 µs ⏱ bench °");
    expect(b.title).toMatch(/ · older method: measured before warmups ran in the measuring VM/);
  });
  it("has nothing without a time", () => {
    expect(bestText({}).text).toBe("–");
  });
});
