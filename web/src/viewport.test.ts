import { describe, expect, it } from "vitest";
import { actualView, cellAt, clampView, fitScale, fitView, focusPoint, MAX_SCALE, maxScale, panBy, shapeChanged, visibleCells, wheelFactor, zoomAt, type Cells } from "./viewport";
import { SQUARE_TEXT, TEXT } from "./textgrid";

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

  describe("text cells (0.6 wide by 1.2 tall)", () => {
    const g: Cells = { cell: { w: 6, h: 12 }, fitMax: 1 };

    it("fits by the cells' size, never enlarging", () => {
      // 100×50 cells: 600×600 pixels at 1:1
      expect(fitScale({ w: 100, h: 50 }, { w: 300, h: 600 }, g)).toBe(0.5);
      expect(fitScale({ w: 100, h: 50 }, { w: 1200, h: 300 }, g)).toBe(0.5);
      expect(fitScale({ w: 10, h: 5 }, box, g)).toBe(1); // fits: its own size
      expect(fitScale({ w: 0, h: 5 }, box, g)).toBe(1);
      // the replay's old cases (a natural size of 8000×8000 into 800×400, ...)
      const px: Cells = { cell: { w: 1, h: 1 }, fitMax: 1 };
      expect(fitScale({ w: 8000, h: 8000 }, { w: 800, h: 400 }, px)).toBe(0.05);
      expect(fitScale({ w: 8000, h: 1000 }, { w: 800, h: 400 }, px)).toBe(0.1);
    });

    it("centres a fitted grid, or puts it at the top left (corner)", () => {
      expect(fitView({ w: 100, h: 50 }, { w: 800, h: 300 }, g)).toEqual({ scale: 0.5, x: 250, y: 0, fit: true });
      expect(fitView({ w: 100, h: 50 }, { w: 800, h: 300 }, { ...g, corner: true })).toEqual({ scale: 0.5, x: 0, y: 0, fit: true });
    });

    it("1:1 is a cell at its own size; zooming keeps the point under the pointer", () => {
      const c = { w: 1000, h: 1000 }, b = { w: 600, h: 600 };
      const v = fitView(c, b, g);
      expect(v.scale).toBe(0.05); // 12000 px tall into 600
      const a = actualView(v, c, b, g);
      expect(a.scale).toBe(1);
      // the content point at the centre before is there after: cell 500 of 1000
      expect((300 - a.x) / (a.scale * 6)).toBeCloseTo((300 - v.x) / (v.scale * 6));
      expect(cellAt(a, 301, 301, c, g)).toEqual({ r: 500, c: 500 });
      const z = zoomAt(v, 3, 100, 200, c, b, g);
      expect((100 - v.x) / v.scale).toBeCloseTo((100 - z.x) / z.scale);
      expect((200 - v.y) / v.scale).toBeCloseTo((200 - z.y) / z.scale);
    });

    it("limits zoom by the cell's smaller side", () => {
      expect(maxScale(g)).toBe(MAX_SCALE / 6);
      expect(zoomAt(fitView({ w: 10, h: 5 }, box, g), 1e6, 0, 0, { w: 10, h: 5 }, box, g).scale).toBe(MAX_SCALE / 6);
      // half of filling the box (uncapped by fitMax) or of 1:1
      expect(zoomAt(fitView({ w: 10, h: 5 }, box, g), 1e-6, 0, 0, { w: 10, h: 5 }, box, g).scale).toBe(0.5);
    });

    it("lists the cells in sight by width and height", () => {
      const v = { scale: 1, x: -60, y: -120, fit: false };
      expect(visibleCells(v, { w: 1000, h: 1000 }, { w: 600, h: 600 }, g)).toEqual({ c0: 10, c1: 110, r0: 10, r1: 60 });
      expect(cellAt(v, 5, 5, { w: 1000, h: 1000 }, g)).toEqual({ r: 10, c: 10 });
      expect(cellAt(v, -100, 5, { w: 1000, h: 1000 }, g)).toBeNull();
    });

    it("text cells are a character's box; square ones as tall", () => {
      expect(TEXT.cell.w / TEXT.cell.h).toBeCloseTo(0.5);
      expect(SQUARE_TEXT.cell.w).toBe(SQUARE_TEXT.cell.h);
      expect(SQUARE_TEXT.cell.h).toBe(TEXT.cell.h);
      expect(TEXT.fitMax).toBe(1);
    });
  });

  it("zooms by key around the content in sight: a grid in the corner zooms into itself", () => {
    const g: Cells = { cell: { w: 6, h: 12 }, fitMax: 1, corner: true };
    const c = { w: 100, h: 50 }, b = { w: 1200, h: 300 };
    const v = fitView(c, b, g); // 300×300 at the top left
    expect(focusPoint(v, c, b, g)).toEqual([150, 150]);
    const a = actualView(v, c, b, g);
    expect(cellAt(a, 150, 150, c, g)).toEqual({ r: 25, c: 50 });
    // covering the box: its centre
    expect(focusPoint({ scale: 4, x: -100, y: -100, fit: false }, c, b, g)).toEqual([600, 150]);
  });

  it("keeps a view across frames of about one shape, not across a big change", () => {
    expect(shapeChanged({ w: 100, h: 100 }, { w: 100, h: 100 })).toBe(false);
    expect(shapeChanged({ w: 100, h: 100 }, { w: 120, h: 80 })).toBe(false);
    expect(shapeChanged({ w: 100, h: 100 }, { w: 150, h: 100 })).toBe(true);
    expect(shapeChanged({ w: 100, h: 100 }, { w: 100, h: 60 })).toBe(true);
    expect(shapeChanged({ w: 1, h: 1 }, { w: 1, h: 1 })).toBe(false);
  });
});
