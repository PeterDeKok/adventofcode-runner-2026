import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { drawHeatExport, heatBounds } from "./heatview";
import { contrast } from "./pixels";
import { FrameModel } from "./framemodel";
import { ALPHABET, cellText, decodeCells, decodedRow, exactValue, frameStats, LUT, lutOf, norm, parseEnc, parseHeatHeader, pickRange, rangeOf, runStats, scaleRgb, wholeRun, type Range } from "./heat";
import { parseData, type Frames } from "./viz";

// A test-side encoder, from the format text (not from heat.ts): k base64
// digits a cell, big-endian; z zigzags first; f6 is the float32 bits.
function cell(v: number, enc: string): string {
  const k = Number(enc.slice(1));
  let code: bigint;
  if (enc[0] === "f") {
    const b = new DataView(new ArrayBuffer(4));
    b.setFloat32(0, v);
    code = BigInt(b.getUint32(0));
  } else if (enc[0] === "z") {
    const x = BigInt.asIntN(64, BigInt(v));
    code = BigInt.asUintN(64, (x << 1n) ^ (x >> 63n));
  } else code = BigInt(v);
  let s = "";
  for (let i = 0; i < k; i++) { s = ALPHABET[Number(code & 63n)] + s; code >>= 6n; }
  return s;
}
const row = (vals: number[], enc: string) => vals.map((v) => cell(v, enc)).join("");
const cp = (s: string) => Uint32Array.from(s, (c) => c.charCodeAt(0));
const dec = (s: string, enc: string) => [...decodeCells(cp(s), parseEnc(enc)!)];

const heatFile = (lines: unknown[]) => parseData(lines.map((l) => JSON.stringify(l)).join("\n") + "\n") as Frames;
/** Every frame's decoded rows, as the player rebuilds them. */
function played(d: Frames): number[][][] {
  const m = new FrameModel(d);
  const out: number[][][] = [];
  for (let i = 0; i < m.length; i++) {
    const f = m.frame(i);
    out.push(f.rows.map((r) => [...decodedRow(r, f.enc!).vals]));
  }
  return out;
}

describe("header and enc", () => {
  it("parses the header with defaults; min/max both or neither", () => {
    expect(parseHeatHeader({})).toEqual({ scale: "gyr", zero: "clear" });
    expect(parseHeatHeader({ scale: "gray", min: 0, max: 50, zero: "scale" })).toEqual({ scale: "gray", min: 0, max: 50, zero: "scale" });
    expect(parseHeatHeader({ min: 3 })).toEqual({ scale: "gyr", zero: "clear" });
    expect(parseHeatHeader({ scale: "jet", zero: "x" })).toEqual({ scale: "gyr", zero: "clear" });
    expect(parseHeatHeader([])).toBeNull();
    expect(parseHeatHeader(null)).toBeNull();
  });
  it("parses enc", () => {
    expect(parseEnc("u1")).toEqual({ type: "u", k: 1 });
    expect(parseEnc("z11")).toEqual({ type: "z", k: 11 });
    expect(parseEnc("f6")).toEqual({ type: "f", k: 6 });
    for (const bad of ["u0", "u12", "f5", "x2", "u", "U2", " u2"]) expect(parseEnc(bad)).toBeNull();
  });
});

describe("decodeCells", () => {
  it("decodes u at its ends", () => {
    expect(dec("A_", "u1")).toEqual([0, 63]);
    expect(dec("AB__", "u2")).toEqual([1, 4095]);
    expect(dec(row([0, 1, 262143], "u3"), "u3")).toEqual([0, 1, 262143]);
    expect(dec(row([2 ** 53 - 1], "u9"), "u9")).toEqual([2 ** 53 - 1]);
  });
  it("decodes z: zigzag, both signs, exact to 2^53", () => {
    expect(dec("ABCDE", "z1")).toEqual([0, -1, 1, -2, 2]);
    expect(dec(row([-2048, 2047, -7, 0], "z2"), "z2")).toEqual([-2048, 2047, -7, 0]);
    const big = [2 ** 53 - 1, -(2 ** 53 - 1), -(2 ** 52) - 1];
    expect(dec(row(big, "z11"), "z11")).toEqual(big);
  });
  it("decodes f6: values, NaN and ±Inf", () => {
    const vals = [0, 1.5, -2.25, Math.fround(0.1), Infinity, -Infinity];
    expect(dec(row(vals, "f6"), "f6")).toEqual(vals);
    expect(Number.isNaN(dec(row([NaN], "f6"), "f6")[0])).toBe(true);
    expect(row([1], "f6")[0]).toBe("A"); // the top 4 bits are 0
  });
  it("leaves out a trailing part of a cell; a character outside the alphabet is NaN", () => {
    expect(dec("ABC", "u2")).toEqual([1]);
    expect(dec("", "u2")).toEqual([]);
    const r = dec("AB*BCD", "u2");
    expect(r[0]).toBe(1);
    expect(Number.isNaN(r[1])).toBe(true);
    expect(r[2]).toBe(2 * 64 + 3);
  });
});

describe("parseData: heat files", () => {
  it("is a heat file only when the first line says so; width in cells", () => {
    const d = heatFile([{ heat: { scale: "gray" } }, { palette: { A: "red" } }, { frame: [row([1, 2, 3], "u2"), ""], n: 1, enc: "u2" }, { end: { frames: 1, written: 1, dropped: 0 } }]);
    expect(d.kind).toBe("frames");
    expect(d.heat).toBe(true);
    expect(d.skipped).toBe(0); // the palette line is ignored, not skipped
    expect(d.width).toBe(3);
    expect(d.height).toBe(2);
    expect(d.frames[0]).toEqual({ rows: ["ABACAD", ""], n: 1, heat: { scale: "gray", zero: "clear" }, enc: "u2" });
    expect(d.frames[0].palette).toBeUndefined();
    expect(d.end).toEqual({ frames: 1, written: 1, dropped: 0 });
    // Not first: a text file with a stray heat line.
    const t = parseData('{"frame":["#."]}\n{"heat":{}}\n');
    expect(t?.kind === "frames" && !t.heat && t.skipped).toBe(1);
    // A header and nothing else: nothing to show.
    expect(parseData('{"heat":{}}\n')).toBeNull();
  });
  it("skips whole frames without a valid enc", () => {
    const d = heatFile([{ heat: {} }, { frame: ["AB"] }, { frame: ["AB"], enc: "q2" }, { frame: ["AB"], enc: "u2" }]);
    expect(d.frames.length).toBe(1);
    expect(d.skipped).toBe(2);
  });
  it("k changes between whole frames; deltas take the last whole frame's enc", () => {
    const d = heatFile([
      { heat: {} },
      { frame: [row([1, 2], "u1")], enc: "u1", n: 1 },
      { delta: [[0, 1, cell(5, "u1")]], h: 1, n: 2 },
      { frame: [row([-1, 300], "z2")], enc: "z2", n: 3 },
      { delta: [[0, 2, cell(-7, "z2")]], h: 1, n: 4 },
    ]);
    expect(d.frames.map((f) => f.enc)).toEqual(["u1", "u1", "z2", "z2"]);
    expect(played(d)).toEqual([[[1, 2]], [[1, 5]], [[-1, 300]], [[-1, -7]]]);
  });
  it("applies deltas as characters: starting and ending mid-cell, whole rows, ragged and empty rows", () => {
    // u2: 3 cells "AA AB AC" -> write "_" at char 1 and "D_" at chars 3-4.
    const d = heatFile([
      { heat: {} },
      { frame: [row([0, 1, 2], "u2"), row([7], "u2"), ""], enc: "u2" },
      { delta: [[0, 1, "_"], [0, 3, "D_"]], h: 3 },
      { delta: [[1, -1, row([4, 5, 6, 7], "u2")], [2, -1, row([9], "u2")]], h: 3 },
      { delta: [[2, -1]], h: 4 },
    ]);
    expect(d.width).toBe(4);
    expect(d.height).toBe(4);
    const p = played(d);
    // "AAABAC" -> "A_AD_C": cells "A_", "AD", "_C".
    const r0 = [63, 3, 63 * 64 + 2];
    expect(p[1][0]).toEqual(r0);
    expect(p[2]).toEqual([r0, [4, 5, 6, 7], [9]]);
    expect(p[3]).toEqual([r0, [4, 5, 6, 7], [], []]);
  });
  it("reads lib/draw's own example: u1 to u2 between whole frames, a delta mid-cell", () => {
    const text = [
      '{"heat":{"scale":"gyr","min":0,"max":100,"zero":"clear"}}',
      '{"frame":["AAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAAAAAAAAAAAAAAAAA"],"n":1,"enc":"u1","label":"start"}',
      '{"delta":[[1,4,[5,"C"]]],"h":4,"n":2,"label":"turn on"}',
      '{"frame":["AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAACACACACACAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABG"],"n":3,"enc":"u2","label":"70"}',
      '{"delta":[[1,9,"D"]],"h":4,"n":4,"label":"one up"}',
      '{"end":{"frames":4,"written":4,"dropped":0}}',
    ].join("\n");
    const d = parseData(text) as Frames;
    expect(d.skipped).toBe(0);
    expect(d.width).toBe(24);
    const p = played(d);
    const lit = [0, 0, 0, 0, 2, 2, 2, 2, 2, ...Array(15).fill(0)];
    expect(p[1][1]).toEqual(lit);
    expect(p[2][1]).toEqual(lit);
    expect(p[2][3][23]).toBe(70);
    expect(p[3][1]).toEqual([0, 0, 0, 0, 3, 2, 2, 2, 2, ...Array(15).fill(0)]);
  });
  it("a later header replaces the first for the frames after it", () => {
    const d = heatFile([{ heat: { scale: "gray" } }, { frame: ["B"], enc: "u1" }, { heat: { min: 0, max: 9 } }, { delta: [[0, 0, "C"]], h: 1 }]);
    expect(d.frames[0].heat).toEqual({ scale: "gray", zero: "clear" });
    expect(d.frames[1].heat).toEqual({ scale: "gyr", min: 0, max: 9, zero: "clear" });
  });
});

describe("range", () => {
  const file = heatFile([
    { heat: {} },
    { frame: [row([0, 3, 5], "f6"), row([NaN, Infinity], "f6")], enc: "f6" },
    { delta: [[0, 6, row([40], "f6")]], h: 2 },
    { frame: [row([-2, 0, 0], "z1")], enc: "z1" },
  ]);
  const rs = runStats(file);
  it("per frame: finite non-zero values, zeros counted apart", () => {
    expect([...rs.lo]).toEqual([3, 5, -2]); // the delta turned the 3 into 40
    expect([...rs.hi]).toEqual([5, 40, -2]);
    expect([...rs.zero]).toEqual([1, 1, 1]);
    const m = new FrameModel(file);
    const f = m.frame(1);
    expect(frameStats(f.rows, f.enc!)).toEqual({ lo: 5, hi: 40, zero: true });
  });
  it("auto over the whole run; 0 counts only on the scale", () => {
    expect(rangeOf(wholeRun(rs, null), "clear")).toEqual({ lo: -2, hi: 40, fixed: false });
    expect(wholeRun(rs, null).zero).toBe(false); // the header says clear
    expect(wholeRun(rs, "scale").zero).toBe(true);
    const pos = runStats(heatFile([{ heat: { zero: "scale" } }, { frame: [row([0, 3, 5], "u1")], enc: "u1" }]));
    expect(rangeOf(wholeRun(pos, null), "scale")).toEqual({ lo: 0, hi: 5, fixed: false });
    expect(rangeOf(wholeRun(pos, "clear"), "clear")).toEqual({ lo: 3, hi: 5, fixed: false });
    expect(rangeOf({ lo: Infinity, hi: -Infinity, zero: true }, "clear")).toBeNull();
    expect(rangeOf({ lo: Infinity, hi: -Infinity, zero: true }, "scale")).toEqual({ lo: 0, hi: 0, fixed: false });
  });
  it("picks the header's range, else per frame or the whole run (the frame's while scanning)", () => {
    const frame = { lo: 3, hi: 5, zero: false }, run = { lo: -2, hi: 40, zero: false };
    expect(pickRange({ header: { scale: "gyr", zero: "clear", min: 0, max: 10 }, zero: "clear", perFrame: true, frame, run })).toEqual({ lo: 0, hi: 10, fixed: true });
    expect(pickRange({ header: { scale: "gyr", zero: "clear" }, zero: "clear", perFrame: false, frame, run })).toEqual({ lo: -2, hi: 40, fixed: false });
    expect(pickRange({ zero: "clear", perFrame: true, frame, run })).toEqual({ lo: 3, hi: 5, fixed: false });
    expect(pickRange({ zero: "clear", perFrame: false, frame, run: null })).toEqual({ lo: 3, hi: 5, fixed: false });
  });
  it("norm: linear, clamped to a fixed range, log, clear zero and NaN/Inf not drawn", () => {
    const r: Range = { lo: 0, hi: 10, fixed: true };
    expect(norm(5, r, false, "clear")).toBe(0.5);
    expect(norm(-3, r, false, "scale")).toBe(0);
    expect(norm(99, r, false, "clear")).toBe(1);
    expect(norm(0, r, false, "clear")).toBeNaN();
    expect(norm(0, r, false, "scale")).toBe(0);
    expect(norm(NaN, r, false, "scale")).toBeNaN();
    expect(norm(Infinity, r, false, "scale")).toBeNaN();
    expect(norm(10, r, true, "clear")).toBe(1);
    expect(norm(3, r, true, "clear")).toBeCloseTo(Math.log(4) / Math.log(11));
    expect(norm(-5, { lo: -10, hi: 0, fixed: false }, true, "clear")).toBeCloseTo(Math.log(6) / Math.log(11));
    expect(norm(7, { lo: 7, hi: 7, fixed: false }, false, "clear")).toBe(1);
    expect(norm(7, { lo: 7, hi: 7, fixed: false }, true, "clear")).toBe(1);
  });
});

describe("colours", () => {
  it("gyr: green, yellow, red at the ends and the middle", () => {
    expect(scaleRgb("gyr", 0)).toEqual([26, 152, 80]);
    expect(scaleRgb("gyr", 0.5)).toEqual([250, 204, 21]);
    expect(scaleRgb("gyr", 1)).toEqual([215, 48, 39]);
    expect(scaleRgb("gyr", -1)).toEqual([26, 152, 80]);
    expect(scaleRgb("gyr", 2)).toEqual([215, 48, 39]);
  });
  it("gray: black to white", () => {
    expect(scaleRgb("gray", 0)).toEqual([0, 0, 0]);
    expect(scaleRgb("gray", 0.5)).toEqual([128, 128, 128]);
    expect(scaleRgb("gray", 1)).toEqual([255, 255, 255]);
  });
  it("the lookup table lands on the stops", () => {
    const l = lutOf("gyr");
    expect(l.rgb[0]).toEqual([26, 152, 80, 255]);
    expect(l.rgb[LUT / 2]).toEqual([250, 204, 21, 255]);
    expect(l.css[LUT]).toBe("rgb(215, 48, 39)");
    expect(l.px[LUT]).toBe(((255 << 24) | (39 << 16) | (48 << 8) | 215) >>> 0);
  });
});

describe("values as text", () => {
  it("exact: integers as they are, a float32 as its shortest decimal", () => {
    expect(exactValue(42, "u2")).toBe("42");
    expect(exactValue(-7, "z1")).toBe("-7");
    expect(exactValue(Math.fround(0.1), "f6")).toBe("0.1");
    expect(exactValue(Math.fround(1 / 3), "f6")).toBe("0.33333334");
    expect(exactValue(NaN, "f6")).toBe("NaN");
    expect(exactValue(-Infinity, "f6")).toBe("-Inf");
    expect(exactValue(2 ** 60, "u11")).toBe("≈" + 2 ** 60);
  });
  it("short for a cell", () => {
    expect(cellText(123)).toBe("123");
    expect(cellText(1.23456)).toBe("1.23");
    expect(cellText(1234567)).toBe("1.2e6");
    expect(cellText(0.0001)).toBe("1.0e-4");
  });
});

describe("labels on heat frames", () => {
  // No canvas in node: a context that records the texts it is given.
  class FakePath { rect() {} }
  const saved = (globalThis as { Path2D?: unknown }).Path2D;
  beforeAll(() => { (globalThis as { Path2D?: unknown }).Path2D = FakePath; });
  afterAll(() => { (globalThis as { Path2D?: unknown }).Path2D = saved; });
  function draw(scale: number) {
    const texts: { text: string; fill: string; x: number }[] = [];
    const ctx = {
      fillStyle: "", font: "", textAlign: "", textBaseline: "", imageSmoothingEnabled: false,
      setTransform() {}, clearRect() {}, fill() {}, drawImage() {},
      fillText(text: string, x: number) { texts.push({ text, fill: this.fillStyle, x }); },
    };
    const canvas = { width: 0, height: 0, getContext: () => ctx } as unknown as HTMLCanvasElement;
    const d = heatFile([
      { heat: { scale: "gray", min: 0, max: 2 } },
      { frame: [row([1, 2, 0], "u1")], enc: "u1", labels: [{ cells: [[0, 1, "B22"], [0, 2, "z"], [5, 5, "off"]] }, { cells: [[0, 2, "w"]], style: "#00ff00" }] },
    ]);
    const f = new FrameModel(d).frame(0);
    drawHeatExport(canvas, f, { log: false, perFrame: false, zeroPick: null, run: null }, { w: 3, h: 1 }, { scale, x: 0, y: 0, fit: false }, { w: 3 * scale, h: scale });
    return { texts, f };
  }
  it("draws a label instead of its cell's value, in the contrast colour or its own, on clear cells too", () => {
    const { texts } = draw(40);
    const mid = lutOf("gray").rgb[Math.round(LUT / 2)];
    expect(texts).toEqual([
      { text: "1", fill: contrast(mid), x: 20 }, // unlabelled: its value
      { text: "B22", fill: contrast(lutOf("gray").rgb[LUT]), x: 60 }, // not the value 2
      { text: "z", fill: "#ffffff", x: 100 }, // a clear cell: as on the ground
      { text: "w", fill: "#00ff00", x: 100 }, // a later group on top
    ]);
  });
  it("shows the value again where the label does not fit, and nothing zoomed out", () => {
    expect(draw(18).texts.map((t) => t.text)).toEqual(["1", "2", "z", "w"]); // an 18 px cell: one character 9 px, three 8
    expect(draw(10).texts).toEqual([]);
  });
  it("counts labelled cells in the export's bounds", () => {
    const { f } = draw(40);
    expect(heatBounds(f, { log: false, perFrame: false, zeroPick: null, run: null }, { w: 3, h: 1 })).toEqual({ c0: 0, r0: 0, c1: 3, r1: 1 });
  });
});
