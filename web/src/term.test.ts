import { describe, expect, it } from "vitest";
import { Term } from "./term";

describe("Term", () => {
  it("redraws a frame in place with home + clear", () => {
    const t = new Term(20, 5);
    t.write("\x1b[2J\x1b[H#..\n.#.\n");
    t.write("\x1b[H..#\n#..\n");
    expect(t.text()).toBe("..#\n#..");
  });
  it("moves the cursor and overwrites single cells", () => {
    const t = new Term(20, 5);
    t.write("abcde\nfghij");
    t.write("\x1b[1;3HX\x1b[2;5H\x1b[1mY");
    expect(t.text()).toBe("abXde\nfghiY");
    expect(t.lines[1][4].style.bold).toBe(true);
  });
  it("keeps an escape sequence split across writes", () => {
    const t = new Term(20, 5);
    t.write("one\x1b[");
    t.write("31mred\x1b[0m");
    expect(t.text()).toBe("onered");
    expect(t.lines[0][3].style.fg).toBe("#e06c75");
  });
  it("scrolls when output runs past the bottom (fixed-size frames by luck)", () => {
    const t = new Term(10, 3);
    t.write("1\n2\n3\n4\n5");
    expect(t.text()).toBe("3\n4\n5");
  });
  it("erases to the end of a line and redraws a progress line", () => {
    const t = new Term(20, 3);
    t.write("progress 10%\r\x1b[Kprogress 100%");
    expect(t.text()).toBe("progress 100%");
  });
  it("swaps to the alternate screen and back", () => {
    const t = new Term(20, 3);
    t.write("main\n\x1b[?1049hanimation\x1b[?1049l");
    expect(t.text()).toBe("main");
  });
  it("replays a grid taller than the window that redraws by moving up its height", () => {
    // As Grid.Fprint does: save, up H lines, draw H rows, restore.
    const frame = (c: string) => "\x1b[s\x1b[8F" + Array.from({ length: 8 }, (_, i) => `${c}${i}\n`).join("") + "\x1b[u";
    const t = new Term(20, 5);
    t.write("\n".repeat(8)); // room for the grid, as the helper's caller prints
    t.write(frame("a"));
    t.write(frame("b"));
    expect(t.text()).toBe(Array.from({ length: 8 }, (_, i) => `b${i}`).join("\n"));
    expect(t.lines.filter((l) => l.length).length).toBe(8); // drawn in place, not appended
  });
  it("clones for snapshots", () => {
    const t = new Term(20, 3);
    t.write("a");
    const c = t.clone();
    t.write("b");
    expect(c.text()).toBe("a");
    expect(t.text()).toBe("ab");
  });
});

describe("a long plain log", () => {
  it("keeps about MaxLines and the end intact", () => {
    const t = new Term(80, 10);
    let s = "";
    for (let i = 0; i < 3 * Term.MaxLines; i++) s += `line ${i}\n`;
    t.write(s);
    expect(t.lines.length).toBeGreaterThanOrEqual(Term.MaxLines);
    expect(t.lines.length).toBeLessThanOrEqual(Term.MaxLines * 1.25 + 1);
    const view = t.view().map((l) => l.map((c) => c.ch).join(""));
    expect(view[view.length - 1]).toBe(`line ${3 * Term.MaxLines - 1}`);
  });
});
