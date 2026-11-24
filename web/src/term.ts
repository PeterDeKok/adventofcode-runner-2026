// A small terminal emulator for replaying what a run printed: enough of
// VT100/xterm for how puzzle states are drawn. Cursor movement and
// positioning, clearing the screen or a line, colours and text attributes,
// carriage return, newline with scrolling, tabs, backspace, save/restore
// cursor and the alternate screen. Everything else is ignored. Escape
// sequences may be split across writes.

import { color256, type Style } from "./ansi";

export interface Cell { ch: string; style: Style }

const base16 = [
  "#3b3f51", "#e06c75", "#98c379", "#e5c07b", "#61afef", "#c678dd", "#56b6c2", "#c8ccd4",
  "#5c6370", "#ff7b86", "#b5e890", "#ffd68a", "#7cc4ff", "#de96f0", "#7fd6e0", "#ffffff",
];

function sgr(st: Style, ps: number[]): Style {
  const s: Style = { ...st };
  if (ps.length === 0) ps = [0];
  for (let i = 0; i < ps.length; i++) {
    const p = ps[i];
    if (p === 0) return sgr({}, ps.slice(i + 1).length ? ps.slice(i + 1) : [-1]);
    if (p === -1) continue;
    if (p === 1) s.bold = true;
    else if (p === 2) s.dim = true;
    else if (p === 3) s.italic = true;
    else if (p === 4) s.underline = true;
    else if (p === 22) { s.bold = false; s.dim = false; }
    else if (p === 23) s.italic = false;
    else if (p === 24) s.underline = false;
    else if (p >= 30 && p <= 37) s.fg = base16[p - 30];
    else if (p >= 90 && p <= 97) s.fg = base16[p - 82];
    else if (p === 39) delete s.fg;
    else if (p >= 40 && p <= 47) s.bg = base16[p - 40];
    else if (p >= 100 && p <= 107) s.bg = base16[p - 92];
    else if (p === 49) delete s.bg;
    else if ((p === 38 || p === 48) && ps[i + 1] === 5 && i + 2 < ps.length) {
      if (p === 38) s.fg = color256(ps[i + 2]); else s.bg = color256(ps[i + 2]);
      i += 2;
    } else if ((p === 38 || p === 48) && ps[i + 1] === 2 && i + 4 < ps.length) {
      const c = `rgb(${ps[i + 2]},${ps[i + 3]},${ps[i + 4]})`;
      if (p === 38) s.fg = c; else s.bg = c;
      i += 4;
    }
  }
  return s;
}

export class Term {
  readonly cols: number;
  readonly rows: number; // the window: absolute positions and clears are relative to it
  /** The canvas: every line printed (the last MaxLines, give or take a quarter), the window at its end. */
  lines: Cell[][] = [[]];
  x = 0;
  y = 0; // a canvas line
  style: Style = {};
  private saved: [number, number] = [0, 0];
  private main: { lines: Cell[][]; x: number; y: number } | null = null; // while the alternate screen shows
  private pending = ""; // an incomplete escape sequence from the last write
  private frameTop = Infinity; // topmost line written since the frame began
  private framed = false; // a frame began (home, clear, saved cursor): frameTop counts

  static readonly MaxLines = 5000;

  constructor(cols = 160, rows = 48) {
    this.cols = cols;
    this.rows = rows;
  }

  /** The window's first canvas line. */
  get top(): number { return Math.max(0, this.lines.length - this.rows); }

  clone(): Term {
    const t = new Term(this.cols, this.rows);
    t.lines = this.lines.map((l) => l.slice());
    t.x = this.x; t.y = this.y; t.style = this.style; t.saved = this.saved;
    t.main = this.main && { ...this.main, lines: this.main.lines.map((l) => l.slice()) };
    t.pending = this.pending;
    t.frameTop = this.frameTop;
    t.framed = this.framed;
    return t;
  }

  /**
   * Moves to canvas line y, creating lines down to it; old lines past
   * MaxLines go, a quarter of MaxLines at a time: dropping one line per
   * newline shifts the whole canvas each time, which made a replay of a
   * large plain log take seconds per MiB.
   */
  private goto(y: number) {
    this.y = Math.max(0, y);
    while (this.lines.length <= this.y) this.lines.push([]);
    const drop = this.lines.length - Term.MaxLines;
    if (drop > Term.MaxLines / 4) {
      this.lines.splice(0, drop);
      this.y -= drop;
      this.saved = [this.saved[0], Math.max(0, this.saved[1] - drop)];
      this.frameTop = Math.max(0, this.frameTop - drop);
    }
  }

  private newFrame() { this.frameTop = Infinity; this.framed = true; }

  private put(ch: string) {
    if (this.x >= this.cols) { this.x = 0; this.goto(this.y + 1); }
    const line = this.lines[this.y];
    while (line.length < this.x) line.push({ ch: " ", style: {} });
    line[this.x] = { ch, style: this.style };
    this.x++;
    if (this.framed) this.frameTop = Math.min(this.frameTop, this.y);
  }

  private eraseLine(mode: number) {
    const line = this.lines[this.y];
    if (mode === 0) line.length = Math.min(line.length, this.x);
    else if (mode === 1) for (let i = 0; i <= this.x && i < line.length; i++) line[i] = { ch: " ", style: {} };
    else this.lines[this.y] = [];
  }

  private eraseScreen(mode: number) {
    const top = this.top;
    if (mode === 0) {
      this.eraseLine(0);
      for (let r = this.y + 1; r < this.lines.length; r++) this.lines[r] = [];
    } else if (mode === 1) {
      for (let r = top; r < this.y; r++) this.lines[r] = [];
      this.eraseLine(1);
    } else {
      for (let r = top; r < this.lines.length; r++) this.lines[r] = [];
      this.newFrame();
    }
  }

  private csi(params: string, final: string) {
    const priv = params.startsWith("?");
    const ps = (priv ? params.slice(1) : params).split(";").map((p) => (p === "" ? NaN : Number(p)));
    const n = (i: number, d = 1) => (Number.isNaN(ps[i]) || ps[i] === undefined ? d : ps[i]);
    const top = this.top;
    const down = (v: number) => Math.min(top + this.rows - 1, v); // moving down stops at the window's bottom
    const clampX = (v: number) => Math.max(0, Math.min(this.cols - 1, v));
    switch (final) {
      // Up may leave the window: a replay can reach every line printed.
      case "A": this.goto(this.y - n(0)); break;
      case "F": this.goto(this.y - n(0)); this.x = 0; break;
      case "B": this.goto(down(this.y + n(0))); break;
      case "E": this.goto(down(this.y + n(0))); this.x = 0; break;
      case "C": this.x = clampX(this.x + n(0)); break;
      case "D": this.x = clampX(this.x - n(0)); break;
      case "G": this.x = clampX(n(0) - 1); break;
      case "d": this.goto(top + Math.min(this.rows - 1, n(0) - 1)); break;
      case "H": case "f":
        this.goto(top + Math.max(0, Math.min(this.rows - 1, n(0) - 1)));
        this.x = clampX(n(1) - 1);
        if (n(0) === 1 && n(1) === 1) this.newFrame();
        break;
      case "J": this.eraseScreen(n(0, 0)); break;
      case "K": this.eraseLine(n(0, 0)); break;
      case "m": if (!priv) this.style = sgr(this.style, ps.map((p) => (Number.isNaN(p) ? 0 : p))); break;
      case "s": this.saved = [this.x, this.y]; this.newFrame(); break;
      case "u": this.x = this.saved[0]; this.goto(this.saved[1]); break;
      case "h": case "l":
        if (priv && (ps.includes(1049) || ps.includes(47) || ps.includes(1047))) {
          if (final === "h" && !this.main) { this.main = { lines: this.lines, x: this.x, y: this.y }; this.lines = [[]]; this.x = this.y = 0; this.newFrame(); }
          if (final === "l" && this.main) { ({ lines: this.lines, x: this.x, y: this.y } = this.main); this.main = null; this.newFrame(); }
        }
        break;
    }
  }

  /** Feeds output to the terminal. */
  write(text: string) {
    const s = this.pending + text;
    this.pending = "";
    let i = 0;
    while (i < s.length) {
      const c = s[i];
      if (c === "\x1b") {
        const rest = s.slice(i);
        const m = /^\x1b\[([0-9;?]*)([@-~])/.exec(rest);
        if (m) { this.csi(m[1], m[2]); i += m[0].length; continue; }
        const osc = /^\x1b\][^\x07\x1b]*(\x07|\x1b\\)/.exec(rest);
        if (osc) { i += osc[0].length; continue; }
        if (/^\x1b(\[[0-9;?]*|\][^\x07\x1b]*|\x1b?)?$/.test(rest)) { this.pending = rest; return; } // incomplete
        const two = rest[1];
        if (two === "7") { this.saved = [this.x, this.y]; this.newFrame(); }
        else if (two === "8") { this.x = this.saved[0]; this.goto(this.saved[1]); }
        else if (two === "c") { this.lines = [[]]; this.x = this.y = 0; this.style = {}; this.newFrame(); }
        i += 2;
        continue;
      }
      if (c === "\n") { this.x = 0; this.goto(this.y + 1); } // a tty's onlcr: output was written for one
      else if (c === "\r") this.x = 0;
      else if (c === "\b") this.x = Math.max(0, this.x - 1);
      else if (c === "\t") this.x = Math.min(this.cols - 1, (Math.floor(this.x / 8) + 1) * 8);
      else if (c >= " " || c > "\x7f") this.put(c);
      i++;
    }
  }

  /**
   * What to show: the window, extended upwards to the top of the current
   * frame (a grid redrawn by moving the cursor up its own height shows
   * whole, however tall), trailing empty lines dropped.
   */
  view(): Cell[][] {
    let last = this.lines.length - 1;
    while (last > 0 && this.lines[last].length === 0) last--;
    const start = Math.min(this.top, this.frameTop, last);
    return this.lines.slice(Math.max(0, start), last + 1);
  }

  /** Plain text of the view (for tests). */
  text(): string {
    return this.view().map((l) => l.map((c) => c.ch).join("").replace(/\s+$/, "")).join("\n");
  }
}
