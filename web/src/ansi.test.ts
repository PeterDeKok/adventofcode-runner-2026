import { describe, expect, it } from "vitest";
import { color256, parseAnsi, parseLogLine } from "./ansi";

describe("parseAnsi", () => {
  it("turns SGR into styles and drops other escapes", () => {
    const { segments } = parseAnsi("plain \x1b[1;31mbold red\x1b[0m \x1b[2J\x1b[Hafter");
    expect(segments).toEqual([
      { text: "plain ", style: {} },
      { text: "bold red", style: { bold: true, fg: "#e06c75" } },
      { text: " after", style: {} },
    ]);
  });
  it("handles 256 colours and truecolor", () => {
    const { segments } = parseAnsi("\x1b[38;5;196mA\x1b[48;2;1;2;3mB");
    expect(segments[0].style.fg).toBe(color256(196));
    expect(segments[1].style).toEqual({ fg: color256(196), bg: "rgb(1,2,3)" });
  });
  it("carries the style over to the next chunk", () => {
    const a = parseAnsi("\x1b[32mgreen");
    const b = parseAnsi(" still", a.style);
    expect(b.segments[0].style.fg).toBe("#98c379");
  });
  it("shows a progress line in its last state", () => {
    const text = parseAnsi("start\n10%\r50%\r100%\ndone\r\n").segments.map((s) => s.text).join("");
    expect(text).toBe("start\n100%\ndone\n");
  });
});

describe("parseLogLine", () => {
  it("reads slog-style JSON lines", () => {
    const l = parseLogLine('{"time":"2026-12-01T05:00:00Z","level":"INFO","msg":"queue","size":12,"pos":[1,2]}');
    expect(l).toEqual({ level: "info", msg: "queue", time: "2026-12-01T05:00:00Z", fields: [["size", "12"], ["pos", "[1,2]"]], raw: expect.any(String) });
  });
  it("ignores everything else", () => {
    expect(parseLogLine("step 1")).toBeNull();
    expect(parseLogLine("[1,2]")).toBeNull();
    expect(parseLogLine("{not json}")).toBeNull();
    expect(parseLogLine('{"aoc_timing_ns": 12}')).toBeNull();
  });
});
