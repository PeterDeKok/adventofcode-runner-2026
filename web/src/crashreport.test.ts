import { describe, expect, it } from "vitest";
import { buildReport, clipBytes, errorParts, makeReporter, MAX_REPORT_BYTES, type CrashEnv, type CrashKind } from "./crashreport";

const env: CrashEnv = { version: "aoc v0.0.0-invented (abc1234)", time: new Date("2026-12-02T05:00:01Z"), path: "/day/2", userAgent: "InventedBrowser/1.0" };

describe("errorParts", () => {
  it("names the error type and keeps the stack", () => {
    const e = new TypeError("invented is undefined");
    expect(errorParts(e).message).toBe("TypeError: invented is undefined");
    expect(errorParts(e).stack).toContain("invented is undefined");
    expect(errorParts(new Error("plain")).message).toBe("plain");
  });
  it("describes whatever was thrown", () => {
    expect(errorParts("a string").message).toBe("a string");
    expect(errorParts(undefined).message).toBe("undefined");
    expect(errorParts({ code: 7 }).message).toBe('{"code":7}');
    const cyclic: Record<string, unknown> = {};
    cyclic.self = cyclic;
    expect(errorParts(cyclic).message).toBe("[object Object]");
  });
});

describe("buildReport", () => {
  it("has version, time, path, agent, message and both stacks", () => {
    const text = buildReport({
      kind: "render", message: "TypeError: x is undefined", section: "day view",
      componentStack: "\n    at Story (app.js:1:1)\n    at App (app.js:2:2)", stack: "Story@app.js:1:1\n",
    }, env);
    expect(text).toBe([
      "aoc dashboard error (render)",
      "version: aoc v0.0.0-invented (abc1234)",
      "time:    2026-12-02T05:00:01.000Z",
      "path:    /day/2",
      "agent:   InventedBrowser/1.0",
      "section: day view",
      "message: TypeError: x is undefined",
      "",
      "component stack:",
      "    at Story (app.js:1:1)\n    at App (app.js:2:2)",
      "",
      "js stack:",
      "Story@app.js:1:1",
    ].join("\n"));
  });
  it("leaves out what is not known", () => {
    const text = buildReport({ kind: "rejection", message: "nope" }, { ...env, time: new Date(NaN) });
    expect(text).toContain("time:    unknown");
    expect(text).not.toContain("section:");
    expect(text).not.toContain("stack");
  });
  it("stays under the server's cap", () => {
    const huge = "é".repeat(40_000);
    const text = buildReport({ kind: "error", message: huge, stack: huge, componentStack: huge }, env);
    expect(new TextEncoder().encode(text).length).toBeLessThanOrEqual(MAX_REPORT_BYTES);
    expect(text).toContain("more characters");
  });
});

describe("clipBytes", () => {
  it("cuts by UTF-8 bytes, whole characters only", () => {
    expect(clipBytes("short", 100)).toBe("short");
    const cut = clipBytes("😀".repeat(100), 50);
    expect(new TextEncoder().encode(cut).length).toBeLessThanOrEqual(50);
    expect(cut).not.toMatch(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])/);
    expect(cut.endsWith("… (cut)")).toBe(true);
  });
});

describe("makeReporter", () => {
  it("sends each distinct error once, up to the cap", async () => {
    const sent: [CrashKind, string][] = [];
    const r = makeReporter(async (k, t) => { sent.push([k, t]); return true; }, () => env, 3);
    expect(await r({ kind: "error", message: "a" }).sent).toBe(true);
    expect(r({ kind: "error", message: "a" }).sent).toBeNull(); // the same again
    expect(r({ kind: "error", message: "a" }).text).toContain("message: a"); // still has its text
    r({ kind: "rejection", message: "a" }); // another kind is another error
    r({ kind: "error", message: "b" });
    expect(r({ kind: "error", message: "c" }).sent).toBeNull(); // over the cap
    expect(sent.map(([k, t]) => `${k}:${t.split("\n").find((l) => l.startsWith("message:"))}`))
      .toEqual(["error:message: a", "rejection:message: a", "error:message: b"]);
  });
});
