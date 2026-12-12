import { describe, expect, it } from "vitest";
import { CONFIRM_ARM_MS, armIn, armed as isArmed, confirmKey, restoreTarget } from "./confirmkeys";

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

describe("armed", () => {
  it("is false before CONFIRM_ARM_MS and true at and after it", () => {
    expect(CONFIRM_ARM_MS).toBe(500); // owner: keep 500, never shorter
    expect(isArmed(0)).toBe(false);
    expect(isArmed(CONFIRM_ARM_MS - 0.001)).toBe(false);
    expect(isArmed(CONFIRM_ARM_MS)).toBe(true);
    expect(isArmed(CONFIRM_ARM_MS + 1000)).toBe(true);
  });
  it("the keys answer exactly when the buttons show armed (one function decides both)", () => {
    for (const t of [0, 1, 250, 499, 499.999, 500, 500.001, 501, 2000]) {
      expect(confirmKey("y", { typing: false, sinceOpen: t }) !== "ignore").toBe(isArmed(t));
      expect(confirmKey("Escape", { typing: false, sinceOpen: t }) !== "ignore").toBe(isArmed(t));
      expect(confirmKey(" ", { typing: false, sinceOpen: t }) === "ignore").toBe(!isArmed(t));
    }
  });
  it("armIn says when to re-render: armed() holds once that much more time has passed", () => {
    for (const t of [0, 100, 499, 500, 900]) {
      expect(isArmed(t + armIn(t))).toBe(true);
      if (armIn(t) > 0) expect(isArmed(t)).toBe(false);
    }
    expect(armIn(0)).toBe(CONFIRM_ARM_MS);
    expect(armIn(800)).toBe(0);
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
