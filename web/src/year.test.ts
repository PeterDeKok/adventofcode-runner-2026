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
