import { describe, expect, it } from "vitest";
import type { Part, PartTime, Run } from "./api";
import { benchUnreliable, differsLabel, differsSummary, foldDiffers, runAgainLine, timeMark } from "./determinism";
import { foldWatch } from "./watchfold";

let seq = 100;
function run(p: Partial<Run>): Run {
  seq--;
  return {
    id: `r${seq}`, at: "2026-12-01T13:02:00Z", year: 2026, day: 1, part: 1, input: "mine", input_kind: "input", personal: true,
    verdict: "unverified", answer: "42", mode: "native", metrics: { wall_ns: 1_300_000 }, measurement_version: 1,
    seq, label: "personal", trigger: "watch", code: "a", ...p,
  };
}

describe("same code, different answers", () => {
  it("marks a run only when its code disagreed", () => {
    expect(differsLabel(run({ differs: "#4 7291 · #6 7290" }))).toBe("⚠ same code, different answers: #4 7291 · #6 7290");
    expect(differsLabel(run({}))).toBeNull();
  });

  it("marks a folded watch row when any run in it disagreed", () => {
    // Same outcome across two code versions: one fold; the older version disagreed elsewhere.
    const folds = foldWatch([run({ code: "b" }), run({ code: "a", differs: "#3 42 · #9 41" })]);
    expect(folds).toHaveLength(1);
    expect(foldDiffers(folds[0])).toBe("⚠ same code, different answers: #3 42 · #9 41");
    expect(foldDiffers(foldWatch([run({}), run({})])[0])).toBeNull();
  });
});

describe("benchmarks", () => {
  it("call a nondeterministic benchmark's times unreliable, and say nothing otherwise", () => {
    expect(benchUnreliable({ nondeterministic: true, differs: "7291 ×8 · 7290 ×5" }))
      .toBe("nondeterministic: its runs printed different answers (7291 ×8 · 7290 ×5); the times are unreliable (the code did different work between runs)");
    expect(benchUnreliable({})).toBeNull();
  });

  it("mark the year overview's bench times", () => {
    const t: PartTime = { day: 1, part: 1, ns: 5, source: "bench", canonical: true };
    expect(timeMark(t)).toEqual({ mark: "b", title: "benchmark median" });
    expect(timeMark({ ...t, canonical: false, nondeterministic: true }))
      .toEqual({ mark: "b≈!", title: "benchmark median (gate failed: not comparable) · unreliable: its runs printed different answers" });
    expect(timeMark({ ...t, source: "run", nondeterministic: true }).mark).toBe("r");
  });
});

describe("[run again]", () => {
  const from = run({ id: "src", trigger: undefined, answer: "7291" });
  const part: Part = { part: 2, default_answer: "7291", from_run: 4, from_run_id: "src", wrong_count: 0 };

  it("runs the code the answer came from again, through the normal run", () => {
    expect(runAgainLine(3, part, "7291", [from])).toBe("run 3 -p 2");
    expect(runAgainLine(3, part, "7291", [{ ...from, solution: "fast" }])).toBe("run 3 -p 2 -s fast");
    expect(runAgainLine(3, part, "7291", [{ ...from, solution: "main" }])).toBe("run 3 -p 2");
  });

  it("is not offered for a typed answer, code that changed since, or no run", () => {
    expect(runAgainLine(3, part, "7290", [from])).toBeNull(); // typed
    expect(runAgainLine(3, { ...part, stale: true }, "7291", [from])).toBeNull();
    expect(runAgainLine(3, { ...part, from_run_id: undefined }, "7291", [from])).toBeNull();
    expect(runAgainLine(3, part, "7291", [])).toBeNull();
    expect(runAgainLine(3, undefined, "7291", [from])).toBeNull();
  });
});

describe("the disagreement summary", () => {
  it("lists each disagreement once, with the input it was on", () => {
    const runs = [
      { label: "personal", differs: "#4 #6 8305 · #8 8306" },
      { label: "personal", differs: "#4 #6 8305 · #8 8306" },
      { label: "sample 1", differs: "#3 15 · #5 14" },
      { label: "personal" },
    ];
    expect(differsSummary(runs)).toEqual([
      { label: "personal", differs: "#4 #6 8305 · #8 8306" },
      { label: "sample 1", differs: "#3 15 · #5 14" },
    ]);
  });
});
