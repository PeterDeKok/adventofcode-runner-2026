import { describe, expect, it } from "vitest";
import { sameItems, scrollToShow } from "./cmdlist";

describe("sameItems", () => {
  const a = [{ text: "run ", help: "run a day" }, { text: "submit ", help: "submit" }];
  it("matches equal lists that are different arrays", () => {
    expect(sameItems(a, a.map((x) => ({ ...x })))).toBe(true);
  });
  it("tells changed lists apart", () => {
    expect(sameItems(a, a.slice(1))).toBe(false);
    expect(sameItems(a, [a[0], { text: "submit ", help: "other" }])).toBe(false);
  });
});

describe("scrollToShow", () => {
  // A 100px list, 20px items.
  it("leaves a visible item where it is", () => {
    expect(scrollToShow(40, 20, 0, 100)).toBe(0);
    expect(scrollToShow(80, 20, 0, 100)).toBe(0);
  });
  it("scrolls up to an item above the view, putting it at the top", () => {
    expect(scrollToShow(20, 20, 60, 100)).toBe(20);
  });
  it("scrolls down to an item below the view, putting it at the bottom", () => {
    expect(scrollToShow(120, 20, 0, 100)).toBe(40);
  });
  it("shows the top of an item taller than the view", () => {
    expect(scrollToShow(200, 150, 0, 100)).toBe(200);
  });
});
