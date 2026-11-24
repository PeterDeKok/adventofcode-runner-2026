import { describe, expect, it } from "vitest";
import { dropPrompt, editAction, editHint, sampleConfirmLine, sampleRejectLine } from "./sampleedit";

const s = { part: 2, short: "1a2b3c4d", index: 3, expected: "48", provenance: "confirmed" as const };

describe("sample commands", () => {
  it("confirms as is without -answer", () => {
    expect(sampleConfirmLine(7, s)).toBe("samples confirm -day 7 -part 2 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "  ")).toBe("samples confirm -day 7 -part 2 1a2b3c4d");
  });
  it("quotes a corrected answer for the command line", () => {
    expect(sampleConfirmLine(7, s, " 49 ")).toBe("samples confirm -day 7 -part 2 -answer=49 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "a b")).toBe("samples confirm -day 7 -part 2 -answer='a b' 1a2b3c4d");
    expect(sampleConfirmLine(7, s, "it's")).toBe(`samples confirm -day 7 -part 2 -answer='it'\\''s' 1a2b3c4d`);
    expect(sampleConfirmLine(7, s, "-5")).toBe("samples confirm -day 7 -part 2 -answer=-5 1a2b3c4d");
  });
  it("drops a part's answer", () => {
    expect(sampleRejectLine(7, s)).toBe("samples reject -day 7 -part 2 1a2b3c4d");
    expect(dropPrompt(s)).toBe("Drop sample 3's part 2 answer (48)? Without one the sample is no longer run.");
  });
});

describe("sample edit box", () => {
  it("saves a changed answer, confirms an unchanged suggestion, skips the rest", () => {
    expect(editAction(s, "49")).toBe("save");
    expect(editAction(s, " 48 ")).toBeNull();
    expect(editAction(s, "")).toBeNull();
    expect(editAction({ ...s, provenance: "suggested" }, "48")).toBe("confirm");
  });
  it("says saving a suggestion confirms it", () => {
    expect(editHint(s)).toBe("enter saves · esc cancels");
    expect(editHint({ provenance: "suggested" })).toContain("also confirms");
  });
});
