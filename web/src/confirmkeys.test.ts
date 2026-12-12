import { describe, expect, it } from "vitest";
import { CONFIRM_ARM_MS, confirmKey, restoreTarget } from "./confirmkeys";

const armed = CONFIRM_ARM_MS + 1;

describe("confirmKey", () => {
  it("keys typed in a text field (the command bar's input) never answer, enter included", () => {
    for (const k of ["Enter", "Escape", "y", "n"]) expect(confirmKey(k, { typing: true, sinceOpen: armed })).toBeUndefined();
  });
  it("on the focused dialog y / enter say yes, n / esc say no", () => {
    expect(confirmKey("y", { typing: false, sinceOpen: armed })).toBe("yes");
    expect(confirmKey("Enter", { typing: false, sinceOpen: armed })).toBe("yes");
    expect(confirmKey("n", { typing: false, sinceOpen: armed })).toBe("no");
    expect(confirmKey("Escape", { typing: false, sinceOpen: armed })).toBe("no");
  });
  it("right after it appears its keys are swallowed: an enter already on its way does not answer", () => {
    expect(confirmKey("Enter", { typing: false, sinceOpen: 30 })).toBe("ignore");
    expect(confirmKey("y", { typing: false, sinceOpen: CONFIRM_ARM_MS - 1 })).toBe("ignore");
    expect(confirmKey(" ", { typing: false, sinceOpen: 30 })).toBe("ignore"); // would click the focused button
  });
  it("other keys and modified keys are not its", () => {
    expect(confirmKey("x", { typing: false, sinceOpen: armed })).toBeUndefined();
    expect(confirmKey("y", { typing: false, sinceOpen: armed, mods: true })).toBeUndefined();
  });
});

describe("restoreTarget", () => {
  it("gives the focus back where it was, else to the bar's input, else nowhere", () => {
    expect(restoreTarget("input", true, "bar")).toBe("input");
    expect(restoreTarget("gone", false, "bar")).toBe("bar");
    expect(restoreTarget(null, false, "bar")).toBe("bar");
    expect(restoreTarget(null, false, null)).toBeNull();
  });
});
