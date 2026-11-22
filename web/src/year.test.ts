import { describe, expect, it } from "vitest";
import { withYear } from "./App";

describe("withYear", () => {
  it("adds -year only for another year than the default", () => {
    expect(withYear("run 3 -p 1", null, 2026)).toBe("run 3 -p 1");
    expect(withYear("run 3 -p 1", 2026, 2026)).toBe("run 3 -p 1");
    expect(withYear("run 3 -p 1", 2024, 2026)).toBe("run 3 -p 1 -year 2024");
    expect(withYear("runs 3 -year 2023", 2024, 2026)).toBe("runs 3 -year 2023"); // typed explicitly
    expect(withYear("samples confirm -day 3 abc", 2024, 2026)).toBe("samples confirm -day 3 abc -year 2024");
  });
});

import { toastFor } from "./App";
describe("toastFor", () => {
  const base = { args: ["samples", "confirm"], took_ns: 1, changed: true };
  it("summarises a result in one line", () => {
    expect(toastFor({ ...base, code: 0, stdout: "confirmed sample abc part 1\n", stderr: "" })).toEqual({ ok: true, text: "confirmed sample abc part 1", more: false });
    expect(toastFor({ ...base, code: 1, stdout: "", stderr: "aoc samples confirm: no suggested answer for part 1; pass one\n" }))
      .toEqual({ ok: false, text: "no suggested answer for part 1; pass one", more: false });
    expect(toastFor({ ...base, code: 0, stdout: "sample x: correct\nday 3 part 1: 42  [correct]\n", stderr: "" }).text).toBe("day 3 part 1: 42  [correct]");
  });
});
