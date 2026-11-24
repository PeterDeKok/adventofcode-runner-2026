import { describe, expect, it } from "vitest";
import type { Run, WatchResult } from "./api";
import { RUNS_PAGE, limitFor, nextAnswer, recentInputs, resultText, statusText, watchToast } from "./watchfold";

let seq = 100;
function run(p: Partial<Run>): Run {
  seq--;
  return {
    id: `r${seq}`, at: "2026-12-01T13:02:00Z", year: 2026, day: 1, part: 1, input: "mine", input_kind: "input", personal: true,
    verdict: "unverified", answer: "42", mode: "native", metrics: { wall_ns: 1_300_000 }, measurement_version: 1,
    seq, label: "personal", trigger: "watch", code: "a", ...p,
  };
}

describe("watch runs", () => {
  it("pin the newest three input runs, whatever started them", () => {
    const runs = [run({ input: "s1", label: "sample 1", input_kind: "sample" }), run({}), run({ trigger: undefined }), run({ input_kind: "sample", input: "s2" }), run({}), run({})];
    expect(recentInputs(runs).map((r) => r.id)).toEqual([runs[1].id, runs[2].id, runs[4].id]);
    expect(recentInputs([run({ input_kind: "sample", input: "s1" })])).toEqual([]);
  });

  const ok = (answer: string, at = "t1"): WatchResult => ({ at, part: 1, samples: 2, passed: 2, input: { id: "x", verdict: "unverified", answer, wall_ns: 1_300_000 } });
  const bad = (at = "t2"): WatchResult => ({ at, part: 1, samples: 2, passed: 1, blocked: true, sample_note: "sample abc: got 7, want 5" });

  it("say where the watcher is", () => {
    expect(resultText(ok("42"))).toBe("✓ samples · ✓ input 42 (1.3 ms)");
    expect(resultText(bad())).toBe("✗ samples 1/2 (sample abc: got 7, want 5) · input not run");
    expect(resultText({ at: "t", part: 1, samples: 0, passed: 0, error: "personal input not fetched yet" })).toBe("✗ personal input not fetched yet");
    const st = { year: 2026, day: 1, part: 1, repo: "/r", state: "samples" as const, started: "", runs: 0, dashboard: true, clients: 0, how: "inotify", idle_ns: 0 };
    expect(statusText(st)).toBe("running samples…");
    expect(statusText({ ...st, state: "idle", last: ok("42") })).toBe("✓ samples · ✓ input 42 (1.3 ms)");
    // Idle because nothing changed: why, instead of looking stuck.
    expect(statusText({ ...st, state: "idle", unchanged: { code: "a", template: true } })).toBe("watching · template unchanged");
    expect(statusText({ ...st, state: "idle", last: ok("42"), unchanged: { code: "a", run: 12 } })).toBe("watching · no change since run #12");
    expect(statusText({ ...st, state: "samples", unchanged: { code: "a", run: 12 } })).toBe("running samples…");
  });

  it("toast only when the result changes", () => {
    expect(watchToast(undefined, ok("42"))).toBeNull();
    expect(watchToast(ok("42", "t1"), ok("42", "t2"))).toBeNull();
    expect(watchToast(bad("t1"), bad("t2"))).toBeNull();
    expect(watchToast(ok("42"), bad())).toMatchObject({ ok: false });
    expect(watchToast(bad(), ok("42", "t3"))).toMatchObject({ ok: true, text: expect.stringContaining("passes now") });
    expect(watchToast(ok("42", "t1"), ok("43", "t2"))).toEqual({ ok: true, text: "watch: new answer 43 (was 42)" });
  });

  it("never replace a typed answer", () => {
    expect(nextAnswer("", "", "42")).toBe("42");
    expect(nextAnswer("42", "42", "43")).toBe("43");
    expect(nextAnswer("99", "42", "43")).toBe("99");
  });
});

describe("keys", () => {
  it("w toggles watch", async () => {
    const { handleKey } = await import("./keys");
    expect(handleKey({ pending: null }, "w", 25).action).toEqual({ kind: "watch" });
  });
});

describe("run list pages", () => {
  it("grows by whole pages to show a selected run", () => {
    expect(limitFor(0, RUNS_PAGE)).toBe(20);
    expect(limitFor(19, 20)).toBe(20);
    expect(limitFor(20, 20)).toBe(40);
    expect(limitFor(5, 40)).toBe(40); // never shrinks
  });
});
