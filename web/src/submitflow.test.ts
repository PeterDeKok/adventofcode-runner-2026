import { describe, expect, it } from "vitest";
import type { Part, Preview } from "./api";
import { ackKey, answerRun, previewKey, submitButton, submitLine, submitStep } from "./submitflow";

function pv(p: Partial<Preview>): Preview {
  return { year: 2026, day: 3, part: 1, answer: "42", cooldown_until: "0001-01-01T00:00:00Z", wrong: null, ...p };
}
const part: Part = { part: 1, wrong_count: 0, default_answer: "42", from_run: 7, from_run_id: "abc123" };
const warned = pv({ warnings: [{ code: "code_changed", text: "from run #7: the code changed since" }] });

describe("submit box source", () => {
  it("is the run while the box holds its answer, typed otherwise", () => {
    expect(answerRun(part, "42")).toBe("abc123");
    expect(answerRun(part, "43")).toBeUndefined();
    expect(answerRun({ ...part, from_run_id: undefined }, "42")).toBeUndefined();
    expect(answerRun(undefined, "42")).toBeUndefined();
  });
});

describe("submit presses", () => {
  const key = previewKey(1, "42", "abc123");
  it("without warnings: today's flow at once", () => {
    expect(submitStep(key, pv({}), null)).toBe("submit");
    expect(submitStep(key, pv({ hints: [{ code: "zero", text: "the answer is 0" }] }), null)).toBe("submit"); // hints ask nothing
    expect(submitButton(key, pv({}), null)).toEqual({ label: "[Submit]", ack: false, note: "asks to confirm" });
  });
  it("waits for a preview it does not have", () => {
    expect(submitStep(key, null, null)).toBe("wait");
  });
  it("with warnings: one acknowledging press, then today's flow", () => {
    expect(submitStep(key, warned, null)).toBe("ack");
    expect(submitButton(key, warned, null).label).toBe("⚠ submit anyway");
    const acked = ackKey(key, warned);
    expect(submitStep(key, warned, acked)).toBe("submit");
    expect(submitButton(key, warned, acked)).toEqual({ label: "[Submit]", ack: false, note: "warnings acknowledged · asks to confirm" });
  });
  it("forgets the acknowledgement when the answer or the warnings change", () => {
    const acked = ackKey(key, warned);
    expect(submitStep(previewKey(1, "43", undefined), warned, acked)).toBe("ack");
    const more = pv({ warnings: [...warned.warnings!, { code: "unclean_run", text: "run #7 is not clean: it failed" }] });
    expect(submitStep(key, more, acked)).toBe("ack");
  });
  it("leaves a refusal to the command", () => {
    expect(submitStep(key, pv({ refusal: "no answer", warnings: warned.warnings }), null)).toBe("submit");
  });
});

describe("submit command", () => {
  it("names the source run and the acknowledged warnings", () => {
    expect(submitLine(3, 1, "42", "abc123", warned)).toBe("submit 3 -p 1 -run abc123 -ack code_changed 42");
    expect(submitLine(3, 2, " a b ", undefined, pv({}))).toBe("submit 3 -p 2 'a b'");
    expect(submitLine(3, 2, "7", undefined, null)).toBe("submit 3 -p 2 7");
    expect(submitLine(3, 2, "-12", undefined, null)).toBe("submit 3 -p 2 -- -12");
  });
});
