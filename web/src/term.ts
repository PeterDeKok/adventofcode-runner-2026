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
  readonly rows: number;
  lines: Cell[][];
  x = 0;
  y = 0;
  style: Style = {};
  private saved: [number, number] = [0, 0];
  private main: Cell[][] | null = null; // the main screen while the alternate one shows
  private pending = ""; // an incomplete escape sequence from the last write

  constructor(cols = 160, rows = 48) {
    this.cols = cols;
    this.rows = rows;
    this.lines = this.blank();
  }

  private blank(): Cell[][] { return Array.from({ length: this.rows }, () => []); }

  clone(): Term {
    const t = new Term(this.cols, this.rows);
    t.lines = this.lines.map((l) => l.slice());
    t.x = this.x; t.y = this.y; t.style = this.style; t.saved = this.saved;
    t.main = this.main && this.main.map((l) => l.slice());
    t.pending = this.pending;
    return t;
  }

  private newline() {
    if (this.y === this.rows - 1) {
      this.lines.shift();
      this.lines.push([]);
    } else {
      this.y++;
    }
  }

  private put(ch: string) {
    if (this.x >= this.cols) { this.x = 0; this.newline(); }
    const line = this.lines[this.y];
    while (line.length < this.x) line.push({ ch: " ", style: {} });
    line[this.x] = { ch, style: this.style };
    this.x++;
  }

  private eraseLine(mode: number) {
    const line = this.lines[this.y];
    if (mode === 0) line.length = Math.min(line.length, this.x);
    else if (mode === 1) for (let i = 0; i <= this.x && i < line.length; i++) line[i] = { ch: " ", style: {} };
    else this.lines[this.y] = [];
  }

  private eraseScreen(mode: number) {
    if (mode === 0) {
      this.eraseLine(0);
      for (let r = this.y + 1; r < this.rows; r++) this.lines[r] = [];
    } else if (mode === 1) {
      for (let r = 0; r < this.y; r++) this.lines[r] = [];
      this.eraseLine(1);
    } else {
      this.lines = this.blank();
    }
  }

  private csi(params: string, final: string) {
    const priv = params.startsWith("?");
    const ps = (priv ? params.slice(1) : params).split(";").map((p) => (p === "" ? NaN : Number(p)));
    const n = (i: number, d = 1) => (Number.isNaN(ps[i]) || ps[i] === undefined ? d : ps[i]);
    const clampY = (v: number) => Math.max(0, Math.min(this.rows - 1, v));
    const clampX = (v: number) => Math.max(0, Math.min(this.cols - 1, v));
    switch (final) {
      case "A": this.y = clampY(this.y - n(0)); break;
      case "B": this.y = clampY(this.y + n(0)); break;
      case "C": this.x = clampX(this.x + n(0)); break;
      case "D": this.x = clampX(this.x - n(0)); break;
      case "E": this.y = clampY(this.y + n(0)); this.x = 0; break;
      case "F": this.y = clampY(this.y - n(0)); this.x = 0; break;
      case "G": this.x = clampX(n(0) - 1); break;
      case "d": this.y = clampY(n(0) - 1); break;
      case "H": case "f": this.y = clampY(n(0) - 1); this.x = clampX(n(1) - 1); break;
      case "J": this.eraseScreen(n(0, 0)); break;
      case "K": this.eraseLine(n(0, 0)); break;
      case "m": if (!priv) this.style = sgr(this.style, ps.map((p) => (Number.isNaN(p) ? 0 : p))); break;
      case "s": this.saved = [this.x, this.y]; break;
      case "u": [this.x, this.y] = this.saved; break;
      case "h": case "l":
        if (priv && (ps.includes(1049) || ps.includes(47) || ps.includes(1047))) {
          if (final === "h" && !this.main) { this.main = this.lines; this.lines = this.blank(); this.saved = [this.x, this.y]; }
          if (final === "l" && this.main) { this.lines = this.main; this.main = null; [this.x, this.y] = this.saved; }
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
        if (two === "7") this.saved = [this.x, this.y];
        else if (two === "8") [this.x, this.y] = this.saved;
        else if (two === "c") { this.lines = this.blank(); this.x = this.y = 0; this.style = {}; }
        i += 2;
        continue;
      }
      if (c === "\n") { this.x = 0; this.newline(); } // a tty's onlcr: output was written for one
      else if (c === "\r") this.x = 0;
      else if (c === "\b") this.x = Math.max(0, this.x - 1);
      else if (c === "\t") this.x = Math.min(this.cols - 1, (Math.floor(this.x / 8) + 1) * 8);
      else if (c >= " " || c > "\x7f") this.put(c);
      i++;
    }
  }

  /** The lines that have content (trailing empty lines dropped). */
  used(): Cell[][] {
    let last = this.lines.length - 1;
    while (last > 0 && this.lines[last].length === 0) last--;
    return this.lines.slice(0, last + 1);
  }

  /** Plain text of the screen (for tests). */
  text(): string {
    return this.used().map((l) => l.map((c) => c.ch).join("").replace(/\s+$/, "")).join("\n");
  }
}
