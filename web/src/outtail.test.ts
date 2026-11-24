import { describe, expect, it } from "vitest";
import type { Chunk } from "./api";
import { cutNote, hiddenNote, recordedBytes, tail } from "./outtail";

describe("text views of big recordings", () => {
  it("draw all of a small text", () => {
    expect(tail("a\nb\n", 10)).toEqual({ text: "a\nb\n", hidden: 0 });
  });
  it("draw the end of a big one, from a line start", () => {
    expect(tail("line 1\nline 2\nline 3\n", 10)).toEqual({ text: "line 3\n", hidden: 14 });
    expect(tail("0123456789abcdef", 4)).toEqual({ text: "cdef", hidden: 12 }); // one long line: cut in it
  });
  it("say how much they leave out", () => {
    expect(hiddenNote(0)).toBe("");
    expect(hiddenNote(60 << 20)).toBe("showing the last 4 MiB; 60.0 MiB before it are left out here ([replay] has everything)");
  });
});

describe("the cut note", () => {
  const ch = (stream: Chunk["stream"], data: string): Chunk => ({ at_ns: 0, stream, data });
  it("counts bytes as the recorder does", () => {
    expect(recordedBytes([ch("out", "aé€😀")])).toBe(1 + 2 + 3 + 4);
  });
  it("names the cap the recording reached, whatever it was", () => {
    expect(cutNote([ch("out", "x")])).toBe("");
    const big = "x".repeat(1 << 20);
    const chunks = [...Array(16)].map(() => ch("err", big));
    expect(cutNote([...chunks, ch("cut", "")])).toMatch(/^recording stopped at 16 MiB /);
    expect(cutNote([ch("build", big.repeat(4)), ch("cut", "")])).toMatch(/^recording stopped at 4 MiB /);
  });
});
