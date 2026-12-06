import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { drawLabels, drawMarksExport } from "./markdraw";
import type { MarkLayer } from "./marks";
import { PIXELS, type View } from "./viewport";
import type { LabelGroup } from "./viz";

// No canvas in node: a context that records what is drawn, and a Path2D
// that records its rectangles.
class FakePath { rects: number[][] = []; rect(...a: number[]) { this.rects.push(a); } moveTo() {} lineTo() {} closePath() {} }
type Call = { op: string; text?: string; x?: number; y?: number; fill?: unknown; alpha?: number; font?: string; rects?: number[][] };
function fakeCtx() {
  const calls: Call[] = [];
  const ctx = {
    fillStyle: "" as unknown, strokeStyle: "" as unknown, globalAlpha: 1, font: "", textAlign: "", textBaseline: "", lineJoin: "", lineWidth: 1,
    save() {}, restore() {}, setTransform() {}, beginPath() {}, rect() {}, clip() {},
    fill(p: FakePath) { calls.push({ op: "fill", fill: this.fillStyle, alpha: this.globalAlpha, rects: p.rects }); },
    stroke() { calls.push({ op: "stroke" }); },
    fillText(text: string, x: number, y: number) { calls.push({ op: "text", text, x, y, fill: this.fillStyle, font: this.font }); },
  };
  return { ctx: ctx as unknown as CanvasRenderingContext2D, calls };
}

const saved = (globalThis as { Path2D?: unknown }).Path2D;
beforeAll(() => { (globalThis as { Path2D?: unknown }).Path2D = FakePath; });
afterAll(() => { (globalThis as { Path2D?: unknown }).Path2D = saved; });

const look = { bg: "#0f0f23", fg: "#ffffff" };
const box = { w: 200, h: 200 };
const content = { w: 10, h: 10 };
const at = (scale: number, x = 0, y = 0): View => ({ scale, x, y, fit: false });

describe("drawLabels", () => {
  const groups: LabelGroup[] = [
    { pts: [0, 0, 1, 2, 9, 9], texts: ["ab", "c", "out"], color: "#ff0000" },
    { pts: [1, 2], texts: ["d"], color: null },
  ];
  it("draws per group a backing at 85% in the background, then its texts centred, in its colour or the foreground", () => {
    const { ctx, calls } = fakeCtx();
    drawLabels(ctx, groups, at(40), content, box, PIXELS, 1, look); // 5×5 cells in sight
    expect(calls.map((c) => c.op + (c.text ?? ""))).toEqual(["fill", "textab", "textc", "fill", "textd"]);
    expect(calls[0]).toMatchObject({ fill: look.bg, alpha: 0.85, rects: [[0, 0, 40, 40], [80, 40, 40, 40]] });
    expect(calls[1]).toMatchObject({ x: 20, y: 20, fill: "#ff0000", font: expect.stringMatching(/^400 22px /) });
    expect(calls[2]).toMatchObject({ x: 100, y: 60, fill: "#ff0000" });
    expect(calls[4]).toMatchObject({ x: 100, y: 60, fill: look.fg });
  });
  it("leaves out labels out of sight, and those under 9 CSS px (device pixels count by dpr)", () => {
    const { ctx, calls } = fakeCtx();
    drawLabels(ctx, groups, at(40, -40, 0), content, box, PIXELS, 1, look); // column 0 panned away
    expect(calls.filter((c) => c.op === "text").map((c) => c.text)).toEqual(["c", "d"]);
    const small = fakeCtx();
    drawLabels(small.ctx, groups, at(14), content, box, PIXELS, 1, look); // a 14 px cell: 7.7 px at most
    expect(small.calls).toEqual([]);
    const hi = fakeCtx();
    drawLabels(hi.ctx, groups, at(20), content, box, PIXELS, 2, look); // 40 device px a cell, but 9 CSS px is 18 device px
    expect(hi.calls.filter((c) => c.op === "text").map((c) => c.text)).toEqual(["ab", "c", "out", "d"]); // the whole grid in sight now
    const hi2 = fakeCtx();
    drawLabels(hi2.ctx, groups, at(16), content, box, PIXELS, 2, look); // 32 device px: 17 px, under 18
    expect(hi2.calls).toEqual([]);
  });
  it("draws labels after the marks in an export", () => {
    const { ctx, calls } = fakeCtx();
    const canvas = { getContext: () => ctx } as unknown as HTMLCanvasElement;
    const layers: MarkLayer[] = [{ marks: [{ kind: "cells", pts: [0, 0], color: "#00ff00" }], alpha: 1 }];
    drawMarksExport(canvas, layers, at(40), content, box, PIXELS, [groups[1]], look);
    expect(calls.map((c) => c.op + (c.text ?? ""))).toEqual(["fill", "stroke", "fill", "textd"]);
    expect(calls[2]).toMatchObject({ fill: look.bg, alpha: 0.85 });
  });
});
