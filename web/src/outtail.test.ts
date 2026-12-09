import { describe, expect, it } from "vitest";
import type { Chunk } from "./api";
import { capNote, cutNote, indexNotes, recordedBytes } from "./outtail";

describe("the cut note", () => {
  const ch = (stream: Chunk["stream"], data: string): Chunk => ({ at_ns: 0, stream, data });
  it("counts bytes as the recorder does", () => {
    expect(recordedBytes([ch("out", "aé€😀")])).toBe(1 + 2 + 3 + 4);
    expect(recordedBytes([ch("trim", "… 5 bytes trimmed (5 B) …")])).toBe(0);
  });
  it("names the cap the recording reached, whatever it was", () => {
    expect(cutNote([ch("out", "x")])).toBe("");
    const big = "x".repeat(1 << 20);
    const chunks = [...Array(16)].map(() => ch("err", big));
    expect(cutNote([...chunks, ch("cut", "")])).toMatch(/^recording stopped at 16 MiB /);
    expect(cutNote([ch("build", big.repeat(4)), ch("cut", "")])).toMatch(/^recording stopped at 4 MiB /);
    expect(capNote(256 << 20)).toMatch(/^recording stopped at 256 MiB /);
  });
  it("from a view's index: the cut (counting what pruning left out) and the trim", () => {
    const idx = { v: "1", pages: [1], lines: 1, bytes: 1, writes: 2 };
    expect(indexNotes({ ...idx, recorded: 5 })).toEqual([]);
    expect(indexNotes({ ...idx, recorded: 2 << 20, cut: true, trimmed: 14 << 20 })).toEqual([
      "recording stopped at 16 MiB (output_cap in Settings, or aoc run -output-cap)",
      "an older run: the middle 14.0 MiB left out (the newest 50 recordings of a year and each part's latest and latest correct run stay whole)",
    ]);
  });
});
