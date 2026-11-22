import { describe, expect, it } from "vitest";
import { splitEvents } from "./api";

describe("splitEvents", () => {
  it("keeps an unfinished line for the next chunk", () => {
    const [a, rest] = splitEvents('{"stdout":"one\\n"}\n{"stdo');
    expect(a).toEqual([{ stdout: "one\n" }]);
    expect(rest).toBe('{"stdo');
    const [b, rest2] = splitEvents(rest + 'ut":"two"}\n{"done":{"code":0,"stdout":"","stderr":"","args":[],"took_ns":0,"changed":true}}\n');
    expect(b.map((e) => e.stdout ?? (e.done ? "done" : ""))).toEqual(["two", "done"]);
    expect(rest2).toBe("");
  });
  it("returns nothing until a line ends", () => {
    expect(splitEvents('{"stderr":"x"}')).toEqual([[], '{"stderr":"x"}']);
  });
});
