import { describe, expect, it } from "vitest";
import { autoColours, autoMode, autoShape, CharIndex, charLooks, contrast, countChars, escLook, levelFor, loadMode, pack, parseRgb, saveMode } from "./pixels";
import { plainRow, rowOf } from "./framemodel";
import { color256 } from "./ansi";

// The browser resolves names; here a few, as it would.
const names: Record<string, [number, number, number, number]> = { gold: [255, 215, 0, 255], red: [255, 0, 0, 255] };
const resolve = (css: string) => parseRgb(css) ?? names[css] ?? (css.startsWith("hsl") ? [1, 2, 3, 255] as [number, number, number, number] : null);

describe("pixel colours", () => {
  it("gives every character but space and '.' its own automatic colour", () => {
    const chars = [".", "#", " ", "O", ...Array.from({ length: 20 }, (_, i) => String.fromCharCode(65 + i))];
    const auto = autoColours(chars);
    expect(auto[0]).toBeNull();
    expect(auto[2]).toBeNull();
    const fg = auto.filter((c) => c !== null);
    expect(fg.length).toBe(22);
    expect(new Set(fg).size).toBe(22);
  });

  it("lets the palette win, keeps the automatic colour for an entry without one, dims", () => {
    const chars = [".", "#", "O", "^"];
    const auto = autoColours(chars);
    const looks = charLooks(chars, auto, { "#": { fg: "gold" }, ".": { dim: true }, O: { fg: "nonsense" } }, { "^": "arrow-up" }, resolve, "#cccccc");
    expect(looks[1].rgb).toEqual([255, 215, 0, 255]);
    expect(looks[0].css).not.toBeNull(); // '.' is coloured by the palette: no longer background
    expect(looks[0].rgb).toEqual([204, 204, 204, 153]);
    expect(looks[2].rgb).toEqual(parseRgb(auto[2]!)); // unknown colour: the automatic one
    expect(looks[3].glyph).toBe("arrow-up");
    expect(looks[3].rgb).toEqual(parseRgb(auto[3]!));
    const plain = charLooks(chars, auto, undefined, undefined, resolve, "#cccccc");
    expect(plain[0]).toEqual({ css: null, px: 0, rgb: [0, 0, 0, 0] });
  });

  it("colours escape cells by the escape's colour", () => {
    const plain = charLooks(["#"], ["#3987e5"], undefined, undefined, resolve, "#cccccc")[0];
    expect(escLook({ fg: color256(1) }, plain, resolve, "#cccccc").rgb).toEqual(parseRgb(color256(1)));
    expect(escLook({ bg: "#00ff00" }, plain, resolve, "#cccccc").rgb).toEqual([0, 255, 0, 255]);
    expect(escLook({ italic: true }, plain, resolve, "#cccccc")).toBe(plain);
  });

  it("parses hex and rgb(), packs for ImageData, picks readable ink", () => {
    expect(parseRgb("#abc")).toEqual([170, 187, 204, 255]);
    expect(parseRgb("#11223380")).toEqual([17, 34, 51, 128]);
    expect(parseRgb("rgb(95,135,175)")).toEqual([95, 135, 175, 255]);
    expect(parseRgb("rgba(1, 2, 3, 0.5)")).toEqual([1, 2, 3, 128]);
    expect(parseRgb("teal")).toBeNull();
    expect(pack([1, 2, 3, 255])).toBe(0xff030201);
    expect(contrast([255, 215, 0, 255])).toBe("#0f0f23");
    expect(contrast([20, 20, 80, 255])).toBe("#ffffff");
  });

  it("draws by cell size: colour, shape, character", () => {
    expect([1, 5.9, 6, 13, 14, 40].map(levelFor)).toEqual(["colour", "colour", "shape", "shape", "char", "char"]);
    expect([autoShape("#"), autoShape("O"), autoShape("x")]).toEqual(["block", "circle", "dot"]);
  });

  it("indexes rows once and counts the characters of a frame", () => {
    const idx = new CharIndex([".", "#"]);
    const a = plainRow("..#🎄"), b = rowOf("\x1b[31m#\x1b[0m.x");
    expect([...idx.of(a)]).toEqual([0, 0, 1, 2]);
    expect(idx.of(a)).toBe(idx.of(a));
    expect([...idx.of(b)]).toEqual([1, 0, 3]);
    expect(idx.chars).toEqual([".", "#", "🎄", "x"]);
    expect([...countChars([a, b], idx)]).toEqual([3, 2, 1, 1]);
  });

  it("picks pixels for big drawings, remembers a choice per drawing, survives no storage", () => {
    expect(autoMode({ width: 200, height: 100 })).toBe("text");
    expect(autoMode({ width: 201, height: 3 })).toBe("pixels");
    expect(autoMode({ width: 10, height: 101 })).toBe("pixels");
    const g = globalThis as { localStorage?: unknown };
    const had = Object.getOwnPropertyDescriptor(g, "localStorage");
    const store = new Map<string, string>();
    Object.defineProperty(g, "localStorage", { configurable: true, value: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v) } });
    try {
      expect(loadMode("grid.jsonl")).toBeNull();
      saveMode("grid.jsonl", "pixels");
      expect(loadMode("grid.jsonl")).toBe("pixels");
      expect(loadMode("other.jsonl")).toBeNull();
      Object.defineProperty(g, "localStorage", { configurable: true, get: () => { throw new Error("blocked"); } });
      expect(loadMode("grid.jsonl")).toBeNull();
      expect(() => saveMode("grid.jsonl", "text")).not.toThrow();
    } finally {
      if (had) Object.defineProperty(g, "localStorage", had);
      else delete g.localStorage;
    }
  });
});
