import { describe, expect, it } from "vitest";
import { actualView, clampView, fitView, MAX_SCALE, panBy, visibleCells, wheelFactor, zoomAt } from "./viewport";

const content = { w: 1000, h: 500 }, box = { w: 800, h: 600 };

describe("viewport", () => {
  it("fits the content, centred", () => {
    expect(fitView(content, box)).toEqual({ scale: 0.8, x: 0, y: 100, fit: true });
    expect(fitView({ w: 0, h: 0 }, box).scale).toBe(1);
  });

  it("zooms around the pointer: the point under it stays", () => {
    const v = fitView(content, box);
    const z = zoomAt(v, 4, 200, 300, content, box);
    expect(z.scale).toBeCloseTo(3.2);
    expect(z.fit).toBe(false);
    // content point under (200, 300) before and after
    expect((200 - v.x) / v.scale).toBeCloseTo((200 - z.x) / z.scale);
    expect((300 - v.y) / v.scale).toBeCloseTo((300 - z.y) / z.scale);
  });

  it("keeps the scale between half the fit and MAX_SCALE", () => {
    const v = fitView(content, box);
    expect(zoomAt(v, 1e-6, 0, 0, content, box).scale).toBeCloseTo(0.4);
    expect(zoomAt(v, 1e6, 0, 0, content, box).scale).toBe(MAX_SCALE);
  });

  it("goes 1:1 around the centre", () => {
    const v = actualView(fitView(content, box), content, box);
    expect(v.scale).toBe(1);
    expect((400 - v.x) / v.scale).toBeCloseTo(500);
  });

  it("pans, never out of sight", () => {
    const v = fitView(content, box);
    expect(panBy(v, 10, -5, content, box)).toMatchObject({ x: 10, y: 95, fit: false });
    const far = panBy(v, 1e5, 1e5, content, box);
    expect(far.x).toBe(800 - 48);
    expect(far.y).toBe(600 - 48);
    const back = panBy(v, -1e5, -1e5, content, box);
    expect(back.x).toBe(48 - 800);
    expect(clampView(v, content, box)).toBe(v);
  });

  it("lists only the cells in sight", () => {
    const z = { scale: 10, x: -2005, y: -100, fit: false };
    expect(visibleCells(z, content, box)).toEqual({ c0: 200, c1: 281, r0: 10, r1: 70 });
    expect(visibleCells(fitView(content, box), content, box)).toEqual({ c0: 0, c1: 1000, r0: 0, r1: 500 });
  });

  it("turns wheel turns into zoom factors: up zooms in", () => {
    expect(wheelFactor(-100, 0)).toBeGreaterThan(1);
    expect(wheelFactor(100, 0)).toBeLessThan(1);
    expect(wheelFactor(3, 1)).toBeCloseTo(wheelFactor(48, 0));
  });
});
