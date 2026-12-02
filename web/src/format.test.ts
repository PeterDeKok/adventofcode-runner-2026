import { describe, expect, it } from "vitest";
import { bytes, countdown, duration, elapsed, quote, runtime, unlockText, zoneAbbr, printedLine } from "./format";
import { flushPending, handleKey } from "./keys";

describe("format", () => {
  it("durations", () => {
    expect(duration(undefined)).toBe("–");
    expect(duration(4_100_000)).toBe("4.1 ms");
    expect(duration(96_000_000)).toBe("96 ms");
    expect(duration(1_420_000_000)).toBe("1.42 s");
    expect(duration(500_000)).toBe("500 µs");
    // Solve times are small: ns, then µs with a decimal.
    expect(duration(850)).toBe("850 ns");
    expect(duration(1_650)).toBe("1.6 µs");
    expect(duration(12_400)).toBe("12 µs");
    expect(runtime({ wall_ns: 2_000_000, solve_ns: 1_500 })).toEqual({ ns: 1_500, solve: true });
    expect(runtime({ wall_ns: 2_000_000 })).toEqual({ ns: 2_000_000, solve: false });
  });
  it("countdowns", () => {
    expect(countdown(5 * 3600e3 + 42 * 60e3 + 17e3)).toBe("05:42:17");
    expect(countdown(86400e3 + 1000)).toBe("1d 00:00:01");
    expect(countdown(-5)).toBe("00:00:00");
  });
  it("bytes and quoting", () => {
    expect(bytes(88.1 * (1 << 20))).toBe("88.1 MB");
    expect(quote("48213907")).toBe("48213907");
    expect(quote("a b")).toBe("'a b'");
    expect(quote("it's")).toBe(`'it'\\''s'`);
  });
});

describe("keys", () => {
  it("g jumps to a day", () => {
    let r = handleKey({ pending: null }, "g", 12);
    expect(r.wait).toBe(true);
    r = handleKey(r.st, "1", 12);
    expect(r.action).toBeUndefined();
    expect(flushPending(r.st, 12)).toEqual({ kind: "goto", day: 1 });
    r = handleKey(r.st, "2", 12);
    expect(r.action).toEqual({ kind: "goto", day: 12 });
    r = handleKey({ pending: "" }, "6", 12);
    expect(r.action).toEqual({ kind: "goto", day: 6 });
    expect(handleKey({ pending: "" }, "x", 12).action).toBeUndefined();
  });
  it("single keys", () => {
    expect(handleKey({ pending: null }, "l", 12).action).toEqual({ kind: "day", delta: 1 });
    expect(handleKey({ pending: null }, ":", 12).action).toEqual({ kind: "command" });
    expect(handleKey({ pending: null }, "z", 12).action).toBeUndefined();
    expect(handleKey({ pending: null }, "i", 12).action).toEqual({ kind: "inputs" });
  });
});

describe("elapsed", () => {
  it("stays short", () => {
    expect(elapsed(-5)).toBe("0s");
    expect(elapsed(7_900)).toBe("7s");
    expect(elapsed(184_000)).toBe("3m 04s");
    expect(elapsed(3_720_000)).toBe("1h 02m");
  });
});

describe("time zones", () => {
  const unlock = "2026-12-07T05:00:00Z";
  it("uses the zone abbreviation, not the GMT offset", () => {
    expect(zoneAbbr(new Date(unlock), "Europe/Amsterdam")).toBe("CET");
    expect(zoneAbbr(new Date(unlock), "America/New_York")).toBe("EST");
    expect(zoneAbbr(new Date(unlock), "Asia/Kolkata")).toBe("IST");
  });
  it("formats the unlock line like the design", () => {
    expect(unlockText(unlock, "Europe/Amsterdam")).toBe("Mon Dec 7 · 00:00 EST · 06:00 CET");
  });
});

describe("printedLine", () => {
  it("names each stream that printed, in binary units", () => {
    expect(printedLine({ out: 3, err: 1572864, build: 12288 })).toBe("stdout 3 B · stderr 1.5 MiB · build 12 KiB");
    expect(printedLine({ err: 2254857830 })).toBe("stderr 2.1 GiB");
    expect(printedLine({})).toBe("");
  });
});
