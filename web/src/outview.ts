// The model behind the output viewer (outviewer.tsx): output as lines that
// are drawn a screen at a time, whatever its size (a recording holds up to
// 256 MiB, millions of lines).
//
// A LineSource gives lines by number. LiveLog holds a running command's
// output in memory (as it arrives, up to a cap, oldest lines dropped);
// PagedSource reads a recording in pages from the daemon (the index first:
// how many lines each page holds; then the pages a screen needs, a few kept)
// and searches it there. The window maths maps a scroll position to the
// lines to draw, scaled when the lines are more than a browser can scroll.
import { endStyle, type Style } from "./ansi";

/** One line to draw: its text (ANSI kept), the style it starts in. */
export interface ViewLine {
  text: string;
  style: Style;
  err?: boolean; // stderr (a live command's)
  note?: boolean; // the viewer's own (a trim line: output left out here)
  kind?: number; // what public mode needs to fake it (publicmode.outputKinds)
}

export interface LineSource {
  /** Lines there are (a live log: so far). */
  readonly count: number;
  /** Line i, or undefined while its page loads. */
  line(i: number): ViewLine | undefined;
  /** Lines [from, to) are about to be drawn: load them (a no-op in memory). */
  want(from: number, to: number): void;
  /** The first line after from (prev: before from) containing q; null: none. */
  search(q: string, from: number, prev: boolean): Promise<number | null>;
  /** Called (at most once a frame) when lines change or arrive; returns the unsubscribe. */
  subscribe(f: () => void): () => void;
}

const empty: Style = {};
const sameStyle = (a: Style, b: Style) =>
  a === b || (a.fg === b.fg && a.bg === b.bg && !a.bold === !b.bold && !a.dim === !b.dim && !a.italic === !b.italic && !a.underline === !b.underline);

/** The style after a line that starts in style (its own when it holds no escape). */
export function styleAfter(text: string, style: Style): Style {
  if (!text.includes("\x1b")) return style;
  const s = endStyle(text, style);
  return sameStyle(s, style) ? style : s;
}

/** A trim line (a pruned recording: output left out here). */
export const trimLine = /^… \d+ bytes trimmed .*…$/;

// eslint-disable-next-line no-control-regex
const escRe = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b\n]*(?:\x07|\x1b\\)?|[@-Z\\-_])/g;

/** A search matcher: colours left out, case ignored unless q has capitals. */
export function matcher(q: string): (text: string) => boolean {
  const fold = q.toLowerCase() === q;
  return (text) => {
    let t = text.includes("\x1b") ? text.replace(escRe, "") : text;
    if (fold) t = t.toLowerCase();
    return t.includes(q);
  };
}

/**
 * Calls f at most once per frame however often it is poked: a command
 * printing thousands of writes a second redraws the viewer 60 times.
 * schedule is requestAnimationFrame in a page (setTimeout without one).
 */
export function frameThrottle(f: () => void, schedule: (cb: () => void) => unknown = defaultSchedule): () => void {
  let queued = false;
  return () => {
    if (queued) return;
    queued = true;
    schedule(() => { queued = false; f(); });
  };
}
const defaultSchedule = (cb: () => void) =>
  typeof requestAnimationFrame === "function" ? requestAnimationFrame(() => cb()) : setTimeout(cb, 16);

/** Listeners, poked through a frame throttle. */
class Listeners {
  private fs = new Set<() => void>();
  readonly poke: () => void;
  constructor(schedule?: (cb: () => void) => unknown) {
    this.poke = frameThrottle(() => { for (const f of [...this.fs]) f(); }, schedule);
  }
  add(f: () => void): () => void { this.fs.add(f); return () => { this.fs.delete(f); }; }
}

/** The longest line LiveLog holds unended (the pages' 1 MiB). */
export const lineMax = 1 << 20;

/** What LiveLog keeps of each stream's end (for a result's last line). */
const tailKeep = 8 << 10;

/**
 * A running command's output, in memory, as lines: stdout and stderr lines
 * interleave as they end (each stream's unfinished line shows last). Only
 * maxChars are kept: past it the oldest lines go (dropped says how many),
 * so a run printing 256 MiB costs the page no more than the cap. The
 * listeners hear of new output at most once a frame.
 */
export class LiveLog implements LineSource {
  private texts: string[] = [];
  private styles: Style[] = [];
  private errs: boolean[] = [];
  private kinds: number[] = [];
  private start = 0; // lines before it were dropped (compacted now and then)
  private chars = 0;
  private partial = ["", ""];
  private style: Style[] = [empty, empty];
  private classify: ((line: string) => number)[] | null;
  private tails = ["", ""];
  private ls: Listeners;
  /** Lines dropped from the front (the cap). */
  dropped = 0;

  constructor(readonly maxChars = 64 << 20, opts: { classify?: () => (line: string) => number; schedule?: (cb: () => void) => unknown } = {}) {
    this.classify = opts.classify ? [opts.classify(), opts.classify()] : null;
    this.ls = new Listeners(opts.schedule);
  }

  get count(): number {
    return this.texts.length - this.start + (this.partial[0] ? 1 : 0) + (this.partial[1] ? 1 : 0);
  }

  /** Output as it arrives. */
  append(stdout: string, stderr = ""): void {
    if (stdout) this.add(0, stdout);
    if (stderr) this.add(1, stderr);
    if (stdout || stderr) this.ls.poke();
  }

  private add(s: number, text: string) {
    const t = this.tails[s] + text;
    this.tails[s] = t.length > 2 * tailKeep ? t.slice(-tailKeep) : t;
    const all = this.partial[s] + text;
    let at = 0;
    for (let nl = all.indexOf("\n"); nl >= 0; nl = all.indexOf("\n", at)) {
      this.push(s, all.slice(at, nl));
      at = nl + 1;
    }
    this.partial[s] = all.slice(at);
    // A line that never ends (a progress bar redrawn with \r) is cut into
    // pieces, as a recording's pages cut it: memory stays bounded.
    if (this.partial[s].length > lineMax) {
      this.push(s, this.partial[s]);
      this.partial[s] = "";
    }
    if (this.chars > this.maxChars) this.drop();
  }

  private push(s: number, raw: string) {
    const text = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    const st = this.style[s];
    this.texts.push(text);
    this.styles.push(st);
    this.errs.push(s === 1);
    if (this.classify) this.kinds.push(this.classify[s](text));
    this.style[s] = styleAfter(text, st);
    this.chars += text.length + 1;
  }

  // Drops the oldest lines down to 90% of the cap; compacts the arrays
  // when half of them are dropped lines (amortised O(1) per line).
  private drop() {
    const goal = this.maxChars * 0.9;
    while (this.chars > goal && this.start < this.texts.length) {
      this.chars -= this.texts[this.start].length + 1;
      this.start++;
      this.dropped++;
    }
    if (this.start > this.texts.length / 2) {
      this.texts = this.texts.slice(this.start);
      this.styles = this.styles.slice(this.start);
      this.errs = this.errs.slice(this.start);
      if (this.classify) this.kinds = this.kinds.slice(this.start);
      this.start = 0;
    }
  }

  line(i: number): ViewLine | undefined {
    const n = this.texts.length - this.start;
    if (i < 0) return undefined;
    if (i < n) {
      const k = this.start + i;
      return { text: this.texts[k], style: this.styles[k], err: this.errs[k], kind: this.classify ? this.kinds[k] : undefined };
    }
    // The unfinished lines: stdout's, then stderr's.
    let j = i - n;
    for (let s = 0; s < 2; s++) {
      if (!this.partial[s]) continue;
      if (j === 0) {
        const p = this.partial[s];
        const text = p.endsWith("\r") ? p.slice(0, -1) : p;
        // No kind: classifying would move the classifier past a line not
        // ended yet (public mode fakes it as private text).
        return { text, style: this.style[s], err: s === 1 };
      }
      j--;
    }
    return undefined;
  }

  want(): void { /* all in memory */ }

  async search(q: string, from: number, prev: boolean): Promise<number | null> {
    if (!q) return null;
    const m = matcher(q);
    const n = this.count;
    if (prev) {
      for (let i = Math.min(from, n) - 1; i >= 0; i--) if (m(this.line(i)!.text)) return i;
    } else {
      for (let i = Math.max(from + 1, 0); i < n; i++) if (m(this.line(i)!.text)) return i;
    }
    return null;
  }

  subscribe(f: () => void): () => void { return this.ls.add(f); }

  /** The end of what a stream printed (its last few KiB): for a result's last line. */
  tail(stderr: boolean): string { return this.tails[stderr ? 1 : 0]; }
}

/** A recording's view index (GET .../output?view=…). */
export interface PageIndex {
  v: string;
  pages: number[]; // lines per page
  lines: number;
  bytes: number;
  recorded: number; // output bytes recorded, every stream
  cut?: boolean;
  trimmed?: number;
  writes: number;
}

/** How a PagedSource reaches the daemon. */
export interface PageFetch {
  page(k: number): Promise<string>;
  search(q: string, from: number, prev: boolean): Promise<number>;
}

/** Splits a page's text into lines (a page holds whole lines). */
export function pageLines(text: string): string[] {
  if (!text) return [];
  return (text.endsWith("\n") ? text.slice(0, -1) : text).split("\n");
}

/** Pages a PagedSource keeps (each about 256 KiB of text). */
export const keepPages = 24;

/**
 * A recording read in pages: line i is in page pageOf(i); pages load when
 * want asks for lines in them (and the page on either side), the last
 * keepPages used are kept. A page's lines carry the style from the page
 * before when that one is loaded (else they start plain).
 */
export class PagedSource implements LineSource {
  private first: number[]; // first line of each page, and the total at the end
  private pages = new Map<number, ViewLine[]>(); // insertion order: least recently used first
  private ends = new Map<number, Style>(); // style after each loaded page
  private pending = new Set<number>();
  private ls: Listeners;
  /** The last page load failure ("" none). */
  error = "";
  onError?: (e: unknown) => void;

  constructor(readonly index: PageIndex, private fetch: PageFetch, opts: { schedule?: (cb: () => void) => unknown } = {}) {
    this.first = new Array(index.pages.length + 1);
    let n = 0;
    index.pages.forEach((c, k) => { this.first[k] = n; n += c; });
    this.first[index.pages.length] = n;
    this.ls = new Listeners(opts.schedule);
  }

  get count(): number { return this.first[this.first.length - 1]; }

  /** The page line i is in (binary search). */
  pageOf(i: number): number {
    let lo = 0, hi = this.index.pages.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (this.first[mid] <= i) lo = mid; else hi = mid - 1;
    }
    return lo;
  }

  /** Pages loaded now. */
  get loaded(): number { return this.pages.size; }

  line(i: number): ViewLine | undefined {
    if (i < 0 || i >= this.count) return undefined;
    const k = this.pageOf(i);
    const p = this.pages.get(k);
    if (!p) return undefined;
    // Used: to the end of the LRU order.
    this.pages.delete(k);
    this.pages.set(k, p);
    return p[i - this.first[k]];
  }

  want(from: number, to: number): void {
    if (this.count === 0) return;
    const a = this.pageOf(Math.max(0, from)), b = this.pageOf(Math.min(this.count - 1, Math.max(from, to - 1)));
    for (let k = Math.max(0, a - 1); k <= Math.min(this.index.pages.length - 1, b + 1); k++) {
      if (this.pages.has(k) || this.pending.has(k)) continue;
      this.pending.add(k);
      this.fetch.page(k).then((text) => {
        this.pending.delete(k);
        this.store(k, text);
        this.ls.poke();
      }, (e) => {
        this.pending.delete(k);
        this.error = String(e instanceof Error ? e.message : e);
        this.onError?.(e);
        this.ls.poke();
      });
    }
  }

  private store(k: number, text: string) {
    let st = this.ends.get(k - 1) ?? empty;
    const lines = pageLines(text).map((raw) => {
      const t = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
      const l: ViewLine = { text: t, style: st };
      if (trimLine.test(t)) l.note = true;
      st = styleAfter(t, st);
      return l;
    });
    this.ends.set(k, st);
    this.pages.set(k, lines);
    while (this.pages.size > keepPages) {
      const old = this.pages.keys().next().value as number;
      this.pages.delete(old);
    }
    if (this.ends.size > 4 * keepPages) this.ends.delete(this.ends.keys().next().value as number);
  }

  async search(q: string, from: number, prev: boolean): Promise<number | null> {
    if (!q) return null;
    const n = await this.fetch.search(q, from, prev);
    return n >= 0 ? n : null;
  }

  subscribe(f: () => void): () => void { return this.ls.add(f); }
}

// ---- window maths ------------------------------------------------------------

/** The most a viewer's scroll area is made tall (browsers cap element sizes). */
export const maxScrollPx = 4_000_000;

/** What to draw at a scroll position. */
export interface Win {
  first: number; // the first line drawn
  n: number; // lines drawn
  offset: number; // px from the top of the view to the first line's top (<= 0)
  total: number; // the scroll area's height
}

/** Lines to draw for scrollTop in a view viewH tall: exact while the lines fit maxScrollPx, else scaled. */
export function windowAt(scrollTop: number, viewH: number, count: number, lineH: number): Win {
  const full = count * lineH;
  const total = Math.min(full, maxScrollPx);
  const shown = Math.ceil(viewH / lineH) + 1;
  let first: number, offset: number;
  if (full <= maxScrollPx) {
    const top = Math.max(0, Math.min(scrollTop, Math.max(0, full - viewH)));
    first = Math.floor(top / lineH);
    offset = -(top - first * lineH);
  } else {
    const room = Math.max(1, total - viewH);
    const frac = Math.max(0, Math.min(1, scrollTop / room));
    const exact = frac * Math.max(0, count - viewH / lineH);
    first = Math.floor(exact);
    offset = -(exact - first) * lineH;
  }
  return { first, n: Math.max(0, Math.min(shown, count - first)), offset, total };
}

/** The scrollTop that shows line at the top (clamped to the end). */
export function scrollTopFor(line: number, viewH: number, count: number, lineH: number): number {
  const full = count * lineH;
  if (full <= maxScrollPx) return Math.max(0, Math.min(line * lineH, full - viewH));
  const room = Math.max(1, maxScrollPx - viewH);
  const span = Math.max(1, count - viewH / lineH);
  return Math.max(0, Math.min(room, (line / span) * room));
}

/** Whether a scroll position is at the end (follow the tail from here). */
export function atEnd(scrollTop: number, viewH: number, total: number): boolean {
  return scrollTop + viewH >= total - 2;
}
