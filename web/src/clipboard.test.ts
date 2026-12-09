import { describe, expect, it } from "vitest";
import { copyText, type CopyEnv } from "./clipboard";

function fakeDoc(copies: boolean) {
  const log: string[] = [];
  const doc: CopyEnv["doc"] = {
    createElement: () => {
      const el = { value: "", style: {} as Record<string, string>, setAttribute: () => {}, select: () => log.push("select " + el.value), remove: () => log.push("remove") };
      return el;
    },
    body: { appendChild: () => log.push("append") },
    execCommand: (c: string) => { log.push(c); return copies; },
  };
  return { doc, log };
}

describe("copy a path", () => {
  it("uses the Clipboard API where there is one", async () => {
    let got = "";
    const { doc, log } = fakeDoc(true);
    expect(await copyText("/runs/x/cpu.pprof", { nav: { clipboard: { writeText: async (t: string) => { got = t; } } }, doc })).toBe(true);
    expect(got).toBe("/runs/x/cpu.pprof");
    expect(log).toEqual([]);
  });
  it("falls back to a selected text area without it, or when it refuses", async () => {
    const { doc, log } = fakeDoc(true);
    expect(await copyText("/a", { nav: {}, doc })).toBe(true);
    expect(log).toEqual(["append", "select /a", "copy", "remove"]);
    const refusing = fakeDoc(true);
    expect(await copyText("/b", { nav: { clipboard: { writeText: () => Promise.reject(new Error("denied")) } }, doc: refusing.doc })).toBe(true);
    expect(refusing.log).toContain("copy");
  });
  it("says when neither worked", async () => {
    expect(await copyText("/c", { nav: {}, doc: fakeDoc(false).doc })).toBe(false);
  });
});
