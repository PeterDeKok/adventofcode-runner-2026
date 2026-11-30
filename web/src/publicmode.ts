// Public mode (13): the dashboard with fakes in place of private data, for
// screenshots. Display only: the server, the recorded data and the CLI never
// change, and nothing faked is ever sent back (blockedLine, publicApi).
//
// Fakes, not blanks: each fake is seeded by a hash of the original value, so
// the same value always gets the same fake (an answer in the run list, the
// strip and the story agree; equal answers stay equal, different ones stay
// different). A fake keeps the original's shape: digits stay digits, letters
// letters of the same case, the length is the same, punctuation and spaces
// stay. Timings are scaled by one factor per kind, picked once per page load,
// so totals and medians stay coherent. Pure, so it can be tested; App.tsx
// keeps the switch and wraps the Api with publicApi.
import type {
  Api, BenchStatus, BenchVersion, BenchView, BoxStats, Chunk, CommandResult, CommitPlan, Completion, DayView, InputAnswer,
  InputDetail, InputEntry, Part, PartTime, Preview, Problem, Run, SettingsPage, Star, State, Submission, TeamView,
  WatchStatus, YearOverview,
} from "./api";
import type { TextGrid, TextLine } from "./textgrid";

const KEY = "aoc.public";

/** The browser's choice (off unless turned on). Storage may be missing or throw (private windows): then the tab keeps it. */
export function loadPublic(storage: Pick<Storage, "getItem"> | undefined): boolean {
  try { return storage?.getItem(KEY) === "1"; } catch { return false; }
}
export function savePublic(storage: Pick<Storage, "setItem"> | undefined, on: boolean): void {
  try { storage?.setItem(KEY, on ? "1" : "0"); } catch { /* this tab remembers */ }
}

/** Why something that would send a shown value back is off. */
export const OFF_TO = (what: string) => `turn off public mode to ${what}`;
/** What a drawing covered in public mode says. */
export const HIDDEN = "hidden in public mode";

// FNV-1a over UTF-16 units, then a seeded mix.
function hash(s: string, seed: number): number {
  let h = 0x811c9dc5 ^ seed;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  h ^= h >>> 16; h = Math.imul(h, 0x85ebca6b); h ^= h >>> 13;
  return h >>> 0;
}

/** mulberry32: a small seeded generator, [0, 1). */
export function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/**
 * The scale factors, one per kind of timing, picked once per page load.
 * Runtimes (runs, benchmarks, the year's sums and box plots, team cells) and
 * resources (peak memory, instructions): ×1.3–2.5 or ÷1.3–2.5, never about
 * the same. Solve times: ×0.45–0.85, always shorter, so a faked moment
 * (unlock + the scaled time) never lands in the future and keeps its order.
 */
export interface Factors { run: number; res: number; solve: number }
export function pickFactors(rand: () => number): Factors {
  const away = () => { const f = 1.3 + rand() * 1.2; return rand() < 0.5 ? f : 1 / f; };
  return { run: away(), res: away(), solve: 0.45 + rand() * 0.4 };
}

const FIRST = ["Ada", "Grace", "Linus", "Barbara", "Alan", "Edsger", "Margaret", "Dennis", "Frances", "Ken", "Radia", "Donald",
  "Hedy", "Niklaus", "Katherine", "Guido", "Annie", "Bjarne", "Joan", "Tim", "Karen", "John", "Sophie", "Rob", "Jean", "Brian",
  "Lynn", "Leslie", "Mary", "Claude", "Evelyn", "Robin"];

// Escape sequences (viz.ts escapes): skipped, so colours and cursor moves survive.
const ESC = /\x1b(?:\[[0-9;?]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;
const SYMBOL = /[!-/:-@[-`{-~]/;
const DIGIT = "0123456789", LOWER = "abcdefghijklmnopqrstuvwxyz", UPPER = LOWER.toUpperCase();
const pick = (r: () => number, s: string) => s[Math.floor(r() * s.length)];

/** The unlock of a day: 05:00 UTC on 1 to 25 December. */
const unlockMs = (year: number, day: number) => Date.UTC(year, 11, day, 5);

/**
 * The fakes of one page load. Every fake it hands out for an answer or a
 * name is remembered, so free text (command output, errors, commit
 * trailers) can have the same value replaced by the same fake (scrub).
 */
export class Faker {
  private tokens = new Map<string, string>();
  private known = new Map<string, string>(); // original -> fake, for scrub
  private knownRe: RegExp | null = null;
  private names = new Map<string, string>();
  private used = new Set<string>();
  private roots = new Map<string, string>(); // repo path -> ~/aoc/<year>

  constructor(private seed: number, readonly f: Factors) {}

  /** A token of letters and digits: same length, case and kind per character. */
  token(t: string): string {
    const had = this.tokens.get(t);
    if (had !== undefined) return had;
    const r = rng(hash(t, this.seed));
    let out = "";
    for (let tries = 0; tries < 4; tries++) {
      out = "";
      for (let i = 0; i < t.length; i++) {
        const c = t[i];
        if (c >= "0" && c <= "9") {
          const lead = i === 0 || !(t[i - 1] >= "0" && t[i - 1] <= "9");
          out += lead ? (c === "0" ? "0" : pick(r, "123456789")) : pick(r, DIGIT);
        } else if (c >= "a" && c <= "z") out += pick(r, LOWER);
        else if (c >= "A" && c <= "Z") out += pick(r, UPPER);
        else out += c;
      }
      if (out !== t || t === "0") break;
    }
    if (this.tokens.size > 200_000) this.tokens.clear();
    this.tokens.set(t, out);
    return out;
  }

  /**
   * Private text (input, run output, files, frames, answers): every run of
   * ASCII letters and digits faked as a token, escapes kept. A line that is
   * mostly symbols (twice as many as letters and digits: a drawn grid) also has its symbols shuffled
   * among the line's own, so a maze still looks like a maze but not like
   * yours; punctuation in lines of data ("1,2 -> 3,4") stays.
   */
  text(s: string): string {
    if (!s) return s;
    return s.split("\n").map((l) => this.line(l)).join("\n");
  }

  private line(l: string): string {
    if (!l) return l;
    const parts: { esc: boolean; s: string }[] = [];
    let last = 0;
    for (const m of l.matchAll(ESC)) {
      if (m.index > last) parts.push({ esc: false, s: l.slice(last, m.index) });
      parts.push({ esc: true, s: m[0] });
      last = m.index + m[0].length;
    }
    if (last < l.length) parts.push({ esc: false, s: l.slice(last) });
    let sym = 0, alnum = 0;
    const vocab: string[] = [];
    for (const p of parts) {
      if (p.esc) continue;
      for (const c of p.s) {
        if (/[A-Za-z0-9]/.test(c)) alnum++;
        else if (SYMBOL.test(c)) { sym++; if (!vocab.includes(c)) vocab.push(c); }
      }
    }
    const drawing = sym >= 4 && vocab.length > 1 && sym >= 2 * alnum;
    const r = drawing ? rng(hash("\u0001" + l, this.seed)) : null;
    return parts.map((p) => {
      if (p.esc) return p.s;
      const t = p.s.replace(/[A-Za-z0-9]+/g, (x) => this.token(x));
      return r ? t.replace(/[!-/:-@[-`{-~]/g, () => vocab[Math.floor(r() * vocab.length)]) : t;
    }).join("");
  }

  /** An answer (or anything answer-like): its fake, remembered for scrub. */
  answer(s: string): string;
  answer(s: string | undefined): string | undefined;
  answer(s: string | undefined): string | undefined {
    if (s === undefined || s === "") return s;
    const fake = this.text(s);
    this.remember(s.trim(), fake.trim());
    return fake;
  }

  private remember(orig: string, fake: string) {
    if (orig.length < 3 || orig === fake || this.known.get(orig) === fake) return;
    this.known.set(orig, fake);
    this.knownRe = null;
  }

  /** A person's name or handle: a stable fake first name ("Player n" once they run out). */
  name(s: string): string;
  name(s: string | undefined): string | undefined;
  name(s: string | undefined): string | undefined {
    if (!s) return s;
    const had = this.names.get(s);
    if (had) return had;
    let i = hash(s, this.seed) % FIRST.length, fake = "";
    for (let k = 0; k < FIRST.length; k++, i = (i + 1) % FIRST.length) {
      if (!this.used.has(FIRST[i])) { fake = FIRST[i]; break; }
    }
    if (!fake) fake = `Player ${this.used.size + 1}`;
    this.used.add(fake);
    this.names.set(s, fake);
    this.remember(s, fake);
    return fake;
  }
  /** A handle (lower case, no spaces): the name's fake, lower-cased. */
  handle(s: string): string {
    const fake = this.name(s).toLowerCase().replace(/\s+/g, "");
    this.remember(s, fake);
    return fake;
  }

  /** A year's repo: shown as ~/aoc/<year>, and every path under it with it. */
  root(path: string | undefined, year: number) {
    if (!path || path === "." || !path.startsWith("/")) return;
    this.roots.set(path.replace(/\/+$/, ""), `~/aoc/${year}`);
  }

  /**
   * A path on this machine as a placeholder: a year's repo is ~/aoc/<year>,
   * the home directory is ~, dot directories under it stay (~/.config/aoc),
   * anything else keeps only its last two parts (~/…/d01/main.go).
   */
  path(p: string): string;
  path(p: string | undefined): string | undefined;
  path(p: string | undefined): string | undefined {
    if (!p) return p;
    const trail = p.endsWith("/") && p.length > 1 ? "/" : "";
    const clean = p.replace(/\/+$/, "");
    for (const [root, fake] of [...this.roots].sort((a, b) => b[0].length - a[0].length)) {
      if (clean === root) return fake + trail;
      if (clean.startsWith(root + "/")) return fake + clean.slice(root.length) + trail;
    }
    const home = /^(?:\/home\/[^/]+|\/Users\/[^/]+|\/root|~)(?=\/|$)/.exec(clean);
    if (!home && !clean.startsWith("/")) return p; // relative: the repo's own (d01/main.go)
    const rest = clean.slice(home ? home[0].length : 0).split("/").filter(Boolean);
    if (rest.length === 0) return "~" + trail;
    if (home && rest[0].startsWith(".")) return "~/" + rest.join("/") + trail;
    return (rest.length > 2 ? "~/…/" : "~/") + rest.slice(-2).join("/") + trail;
  }

  /** A runtime in ns (runs, benchmarks, the year's sums). */
  ns(n: number): number;
  ns(n: number | undefined): number | undefined;
  ns(n: number | undefined): number | undefined { return n === undefined || n === null ? n : Math.round(n * this.f.run); }
  /** Peak memory, instructions. */
  res(n: number | undefined): number | undefined { return n === undefined || n === null ? n : Math.round(n * this.f.res); }
  /** A solve time in seconds. */
  secs(n: number): number;
  secs(n: number | undefined): number | undefined;
  secs(n: number | undefined): number | undefined { return n === undefined || n === null ? n : Math.round(n * this.f.solve); }
  /** A moment on a day: its time since the unlock scaled like the solve times (earlier, same order). */
  moment(iso: string, year: number, day: number): string;
  moment(iso: string | undefined, year: number, day: number): string | undefined;
  moment(iso: string | undefined, year: number, day: number): string | undefined {
    if (!iso) return iso;
    const t = Date.parse(iso);
    if (Number.isNaN(t) || t < 0) return iso;
    const u = unlockMs(year, day);
    return new Date(Math.round(u + (t - u) * this.f.solve)).toISOString();
  }

  /**
   * Free text that is not private as a whole (command output, errors,
   * problems, commit trailers): the answers and names handed out so far
   * replaced by their fakes, paths and e-mail addresses by placeholders,
   * run times scaled, long numbers (answers not seen yet) faked.
   */
  scrub(s: string): string;
  scrub(s: string | undefined): string | undefined;
  scrub(s: string | undefined): string | undefined {
    if (!s) return s;
    // Long numbers first: an answer's fake is the same either way (answer is
    // deterministic), and a fake put in by the next step is never faked again.
    let out = s.replace(/(?<![\w.])\d{5,}(?![\w])/g, (m) => this.answer(m));
    if (this.known.size > 0) {
      if (!this.knownRe) {
        const keys = [...this.known.keys()].sort((a, b) => b.length - a.length).map((k) => k.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
        this.knownRe = new RegExp(`(?<![A-Za-z0-9])(?:${keys.join("|")})(?![A-Za-z0-9])`, "g");
      }
      out = out.replace(this.knownRe, (m) => this.known.get(m) ?? m);
    }
    // A git URL's owner (git@github.com:owner/repo, https://host/owner/repo).
    out = out.replace(/((?:https?:\/\/|ssh:\/\/|git@)[\w.@-]+[:/])([\w.-]+)\//g, (_m, pre: string, owner: string) => pre + this.handle(owner) + "/");
    out = out.replace(/(?<![\w.+-])(?!git@)[\w.+-]+@[\w-]+(?:\.[\w-]+)+/g, "you@example.com");
    out = out.replace(/(^|[\s'"`(=])((?:~|\/(?!\/))[\w.@+-]*(?:\/[\w.@+-]+)+\/?)/g, (_m, pre: string, p: string) => pre + this.path(p));
    // Run times: sub-second units, and seconds with decimals (13.11 s); Go's 1h2m3s solve times.
    out = out.replace(/(?<![\w.])(\d+(?:\.\d+)?)(\s?)(ns|µs|us|ms)(?![\w])/g, (_m, v: string, sp: string, u: string) => this.scaled(v, sp, u, this.f.run));
    out = out.replace(/(?<![\w.])(\d+\.\d+)(\s?)(s)(?![\w])/g, (_m, v: string, sp: string, u: string) => this.scaled(v, sp, u, this.f.run));
    out = out.replace(/(?<![\w.])((?:\d+h)?\d+m\d+(?:\.\d+)?s)(?![\w])/g, (m) => goDuration(goSeconds(m) * this.f.solve));
    // Peak memory with decimals (13.8MB); whole sizes (a 4 MiB cap) are settings, not measurements.
    out = out.replace(/(?<![\w.])(\d+\.\d+)(\s?)(KB|MB|GB)(?![\w])/g, (_m, v: string, sp: string, u: string) => this.scaled(v, sp, u, this.f.res));
    return out;
  }

  /**
   * A command's output: what the program printed (the lines under aoc run's
   * "── your input · part 1 ──" until its result line) faked as private text,
   * the rest scrubbed.
   */
  output(s: string): string {
    if (!s) return s;
    let inside = false;
    return s.split("\n").map((l) => {
      const bare = l.replace(ESC, "");
      // A sample's section is the story's example: scrubbed only, like the sample.
      if (/^── .* ─+\s*$/.test(bare)) { inside = !/^── sample /.test(bare); return l; }
      if (inside && /^(?:day \d+ part \d+:|sample \S+ part \d+:|build \(|── )/.test(bare)) inside = false;
      return inside ? this.text(l) : this.scrub(l);
    }).join("\n");
  }

  private scaled(v: string, sp: string, u: string, k: number): string {
    const d = v.includes(".") ? v.length - v.indexOf(".") - 1 : 0;
    return (Number(v) * k).toFixed(d) + sp + u;
  }
}

function goSeconds(s: string): number {
  const m = /^(?:(\d+)h)?(\d+)m(\d+(?:\.\d+)?)s$/.exec(s);
  return m ? Number(m[1] ?? 0) * 3600 + Number(m[2]) * 60 + Number(m[3]) : 0;
}
function goDuration(sec: number): string {
  const t = Math.round(sec), h = Math.floor(t / 3600), m = Math.floor((t % 3600) / 60), s = t % 60;
  return `${h ? `${h}h` : ""}${m}m${s}s`;
}

/** The fakes for a page load: a random seed and factors. */
export function newFaker(rand: () => number = Math.random): Faker {
  return new Faker(Math.floor(rand() * 2 ** 32), pickFactors(rand));
}

// ---- the API's answers, faked (one function per response) ----

const box = (f: Faker, b: BoxStats | null): BoxStats | null => b && {
  n: b.n, min: f.ns(b.min), q1: f.ns(b.q1), median: f.ns(b.median), q3: f.ns(b.q3), max: f.ns(b.max), total: f.ns(b.total),
};
const partTime = (f: Faker, t: PartTime): PartTime => ({ ...t, ns: f.ns(t.ns) });

function problem(f: Faker, p: Problem): Problem {
  return { ...p, text: f.scrub(p.text), cmd: f.scrub(p.cmd), dir: f.path(p.dir) };
}

export function maskState(f: Faker, s: State): State {
  f.root(s.ready.repo, s.year);
  return {
    ...s,
    ready: { ...s.ready, repo: f.path(s.ready.repo), contract: f.path(s.ready.contract), runs: f.scrub(s.ready.runs), cookie_why: f.scrub(s.ready.cookie_why) },
    days: s.days.map((d) => ({ ...d, times: d.times?.map((t) => partTime(f, t)), fetch: d.fetch && { ...d.fetch, error: f.scrub(d.fetch.error) } })),
    running: s.running && { ...s.running, args: s.running.args.map((a) => f.scrub(a)) },
    early_code: s.early_code && { ...s.early_code, dir: f.path(s.early_code.dir) },
    upcoming: s.upcoming && { ...s.upcoming, dir: f.path(s.upcoming.dir), problems: s.upcoming.problems.map((p) => problem(f, p)) },
  };
}

export function maskOverview(f: Faker, o: YearOverview): YearOverview {
  return {
    ...o,
    times: o.times.map((t) => partTime(f, t)), untimed: o.untimed.map((t) => partTime(f, t)),
    part1: box(f, o.part1), part2: box(f, o.part2), all: box(f, o.all), slowest: o.slowest && partTime(f, o.slowest),
    solves: o.solves.map((s) => ({ ...s, ...star(f, s, o.year, s.day) })),
  };
}

function star(f: Faker, s: Star, year: number, day: number): Star {
  return { ...s, at: f.moment(s.at, year, day), official_s: f.secs(s.official_s), yours_s: f.secs(s.yours_s) };
}

/** A run: on your input (or another person's) its answer and expectation are faked; a sample's are the story's and stay. */
export function maskRun(f: Faker, r: Run): Run {
  const priv = r.input_kind === "input";
  const m = r.metrics;
  return {
    ...r,
    at: f.moment(r.at, r.year, r.day),
    label: priv && !r.personal ? f.text(r.label) : r.label,
    answer: priv ? f.answer(r.answer) : r.answer,
    expected: priv ? f.answer(r.expected) : r.expected,
    reason: f.scrub(r.reason),
    repo: f.path(r.repo),
    differs: r.differs && (priv ? differs(f, r.differs) : r.differs),
    metrics: {
      ...m, wall_ns: f.ns(m.wall_ns), user_ns: f.ns(m.user_ns), sys_ns: f.ns(m.sys_ns), self_ns: f.ns(m.self_ns), build_ns: f.ns(m.build_ns),
      peak_rss: f.res(m.peak_rss), instructions: f.res(m.instructions),
    },
    printed: r.printed && { ...r.printed, cut_at_ns: f.ns(r.printed.cut_at_ns) },
    output_note: f.scrub(r.output_note),
    files_note: f.scrub(r.files_note),
  };
}

/** "#4 7291 · #6 7290" and "7291 ×8 · 7290 ×5": the answers faked, the run numbers and counts kept. */
export function differs(f: Faker, s: string): string {
  return s.split(" · ").map((part) => {
    const m = /^(#\d+ )(.*)$/.exec(part) ?? /^()(.*?)( ×\d+)$/.exec(part);
    if (!m) return f.answer(part);
    return m[1] + f.answer(m[2]) + (m[3] ?? "");
  }).join(" · ");
}

function submission(f: Faker, s: Submission): Submission {
  return { ...s, answer: f.answer(s.answer), at: f.moment(s.at, s.year, s.day), response: f.scrub(s.response), hint: s.hint };
}

export function maskPreview(f: Faker, p: Preview): Preview {
  return {
    ...p, answer: f.answer(p.answer), wrong: p.wrong && p.wrong.map((s) => submission(f, s)),
    bounds: p.bounds?.replace(/-?\d+/g, (n) => f.answer(n)), refusal: f.scrub(p.refusal),
    warnings: p.warnings?.map((w) => ({ ...w, text: f.scrub(w.text) })), hints: p.hints?.map((w) => ({ ...w, text: f.scrub(w.text) })),
  };
}

function part(f: Faker, p: Part, year: number, day: number): Part {
  return {
    ...p, accepted: f.answer(p.accepted), best_wall_ns: f.ns(p.best_wall_ns), latest: p.latest && maskRun(f, p.latest),
    default_answer: f.answer(p.default_answer), preview: p.preview && maskPreview(f, p.preview),
    best_by_solution: p.best_by_solution && Object.fromEntries(Object.entries(p.best_by_solution).map(([k, v]) => [k, f.ns(v)])),
    star: p.star && star(f, p.star, year, day),
  };
}

const inputAnswer = (f: Faker, a: InputAnswer | undefined): InputAnswer | undefined => a && { ...a, value: f.answer(a.value) };

/** A stored input: a person's input has its answers, label and owner faked; a sample is the story's. */
export function maskEntry<T extends InputEntry>(f: Faker, e: T): T {
  if (e.kind !== "input") return e;
  return { ...e, label: e.personal ? e.label : f.text(e.label ?? "") || e.label, owner: f.name(e.owner), p1: inputAnswer(f, e.p1), p2: inputAnswer(f, e.p2) };
}

function bench(f: Faker, b: BenchVersion, year: number, day: number): BenchVersion {
  return {
    ...b, median_ns: f.ns(b.median_ns), lo_ns: f.ns(b.lo_ns), hi_ns: f.ns(b.hi_ns), at: f.moment(b.at, year, day),
    reason: f.scrub(b.reason), differs: b.differs && differs(f, b.differs),
  };
}

function benchStatus(f: Faker, s: BenchStatus): BenchStatus {
  return { ...s, so_far_ns: f.ns(s.so_far_ns), error: f.scrub(s.error), deferred: f.scrub(s.deferred) };
}

function watch(f: Faker, w: WatchStatus): WatchStatus {
  const l = w.last;
  return {
    ...w, repo: f.path(w.repo), how: f.scrub(w.how),
    last: l && { ...l, error: f.scrub(l.error), sample_note: f.scrub(l.sample_note), input: l.input && { ...l.input, answer: f.answer(l.input.answer), reason: f.scrub(l.input.reason), wall_ns: f.ns(l.input.wall_ns) } },
  };
}

/** The story: the same for everyone, so it stays; only your own answers in it ("Your puzzle answer was …") are faked. */
export function maskStory(f: Faker, html: string): string {
  return html.replace(/(Your puzzle answer was\s*<code>)([^<]*)(<\/code>)/g, (_m, a: string, v: string, b: string) => a + f.answer(v) + b);
}

export function maskDay(f: Faker, v: DayView): DayView {
  f.root(v.repo, v.year);
  const y = v.year, d = v.day;
  // Answers first: the story and the free text after them find them remembered.
  const parts = v.parts.map((p) => part(f, p, y, d));
  const runs = v.runs.map((r) => maskRun(f, r));
  return {
    ...v,
    parts, runs,
    articles: v.articles.map((a) => maskStory(f, a)),
    samples: v.samples.map((s) => ({ ...s, last: s.last && maskRun(f, s.last) })),
    inputs: v.inputs.map((e) => maskEntry(f, e)),
    submissions: v.submissions.map((s) => submission(f, s)),
    benchmarks: (v.benchmarks ?? []).map((b) => bench(f, b, y, d)),
    bench_status: v.bench_status && benchStatus(f, v.bench_status),
    repo: f.path(v.repo),
    code_dir: f.path(v.code_dir),
    early_code: v.early_code && { ...v.early_code, dir: f.path(v.early_code.dir) ?? "", repo: f.path(v.early_code.repo), error: f.scrub(v.early_code.error) },
    watch: v.watch && watch(f, v.watch),
    start: v.start && { ...v.start, at: f.moment(v.start.at, y, d), command: f.scrub(v.start.command) },
    fetch: v.fetch && { ...v.fetch, error: f.scrub(v.fetch.error) },
  };
}

/** An entry in the drawer: a person's input text faked line by line; a sample's (the story's example) kept. */
export function maskInput(f: Faker, d: InputDetail): InputDetail {
  const e = maskEntry(f, d);
  const out = { ...e, path: f.path(d.path) };
  if (d.kind !== "input") return out;
  const st = d.stats;
  return {
    ...out,
    lines: d.lines.map((l) => ({ ...l, text: f.text(l.text) })),
    stats: st && {
      ...st,
      chars: st.chars.map((c) => ({ ...c, char: f.text(c.char) })),
      grid: st.grid && { ...st.grid, rare: st.grid.rare.map((r) => ({ ...r, char: f.text(r.char) })) },
      numbers: st.numbers && { ...st.numbers, min: f.text(st.numbers.min), max: f.text(st.numbers.max) },
    },
  };
}

/** What a run printed: faked as private text; a sample run's (the story's example) only scrubbed. */
export function maskChunks(f: Faker, cs: Chunk[], sample = false): Chunk[] {
  return cs.map((c) => ({ ...c, at_ns: f.ns(c.at_ns), data: c.stream === "cut" || sample ? f.scrub(c.data) : f.text(c.data) }));
}

export function maskTeam(f: Faker, t: TeamView): TeamView {
  return {
    ...t,
    name: t.name && "the team", url: f.scrub(t.url),
    sync: { ...t.sync, error: f.scrub(t.sync.error) },
    problems: t.problems?.map((p) => f.scrub(p)),
    board: t.board && { ...t.board, id: f.token(t.board.id) },
    members: t.members.map((m) => ({
      ...m, name: f.name(m.name), handle: f.handle(m.handle), aoc_id: m.aoc_id && Number(f.token(String(m.aoc_id))), repo: f.scrub(m.repo),
      bench: m.bench?.map((c) => ({ ...c, parts: c.parts.map((p) => ({ ...p, median_ns: f.ns(p.median_ns), min_ns: f.ns(p.min_ns), max_ns: f.ns(p.max_ns) })) })),
    })),
    others: t.others?.map((o) => ({ ...o, name: f.name(o.name), aoc_id: Number(f.token(String(o.aoc_id))) })),
    bench: t.bench && { machine: f.scrub(t.bench.machine), machines: t.bench.machines.map((m) => f.scrub(m)) },
  };
}

export function maskBench(f: Faker, b: BenchView): BenchView {
  const job = (j: BenchView["done"][number]) => ({ ...j, members: j.members?.map((m) => f.handle(m)), error: f.scrub(j.error), deferred: f.scrub(j.deferred) });
  return {
    ...b, machine: f.scrub(b.machine), gate: f.scrub(b.gate), vm: f.scrub(b.vm), note: f.scrub(b.note), log: b.log.map((l) => f.scrub(l)),
    queued: b.queued.map(job), running: b.running.map(job), done: b.done.map(job),
  };
}

/** The settings: the contact address, accounts, paths and URLs as placeholders. */
export function maskSettings(f: Faker, p: SettingsPage): SettingsPage {
  const val = (key: string, v: string) => {
    if (!v) return v;
    if (key === "contact") return "you@example.com";
    if (key === "github") return f.handle(v);
    return f.scrub(v);
  };
  return {
    profile: f.path(p.profile),
    fields: p.fields.map((x) => ({
      ...x, value: val(x.key, x.value), display: val(x.key, x.display), status: f.scrub(x.status),
      options: x.options?.map((o) => ({ ...o, Label: f.scrub(o.Label), Help: f.scrub(o.Help) })),
    })),
  };
}

export function maskCommitPlan(f: Faker, p: CommitPlan): CommitPlan {
  return {
    ...p, repo: f.path(p.repo), why: f.scrub(p.why), bench: f.scrub(p.bench),
    commits: p.commits.map((c) => ({
      ...c, summary: f.scrub(c.summary), body: f.scrub(c.body),
      trailers: c.trailers?.map((t) => ({ key: t.key, value: f.scrub(t.value) })) ?? c.trailers,
    })),
    warnings: p.warnings.map((w) => ({ ...w, text: f.scrub(w.text) })), refusals: p.refusals.map((r) => f.scrub(r)),
    needs: p.needs.map((n) => f.scrub(n)), others: p.others.map((o) => ({ ...o, why: f.scrub(o.why) })),
  };
}

/** A command's result as shown (scrubbed when shown, so answers learnt since are caught too). */
export function maskResult(f: Faker, r: CommandResult): CommandResult {
  return { ...r, stdout: f.output(r.stdout), stderr: f.output(r.stderr), args: r.args.map((a) => f.scrub(a)) };
}

const BLOCKED: Record<string, string> = { submit: "submit", commit: "commit" };

/** A command line that would send a shown (faked) value back: why it is refused in public mode; null: it may run. */
export function blockedLine(line: string): string | null {
  const w = line.trim().replace(/^aoc\s+/, "").split(/\s+/)[0] ?? "";
  return w in BLOCKED ? OFF_TO(BLOCKED[w]) : null;
}

/**
 * The Api in public mode: every answer faked on the way in, and every call
 * that would send a shown value back refused (submit, commit, naming an
 * input, saving settings, a benchmark for chosen members, the preview of a
 * typed answer).
 */
export function publicApi(api: Api, f: Faker): Api {
  const o = Object.create(api) as Api;
  const refuse = (what: string) => Promise.reject(new Error(OFF_TO(what)));
  const samples = new Set<string>(); // ids of the story's samples, and of runs on them: their text is the story's
  o.state = () => api.state().then((s) => maskState(f, s));
  o.yearOverview = () => api.yearOverview().then((v) => maskOverview(f, v));
  o.day = (d) => api.day(d).then((v) => {
    for (const e of v.inputs) if (e.kind === "sample") samples.add(e.id);
    for (const r of v.runs) if (r.input_kind === "sample") samples.add(r.id);
    return maskDay(f, v);
  });
  o.preview = () => refuse("check a typed answer");
  o.commitPlan = (d, x) => api.commitPlan(d, x).then((p) => maskCommitPlan(f, p));
  o.catchUpPlan = (x) => api.catchUpPlan(x).then((p) => maskCommitPlan(f, p));
  o.runFiles = (d, id) => api.runFiles(d, id).then((l) => ({ ...l, dir: f.path(l.dir) }));
  // Text files faked; data files (draw frames, points) are parsed first and faked or covered where they are shown.
  o.runFile = (d, id, name) => api.runFile(d, id, name).then((t) => (/\.(jsonl|ndjson)$/i.test(name) ? t : samples.has(id) ? f.scrub(t) : f.text(t)));
  o.runOutput = (d, id) => api.runOutput(d, id).then((c) => maskChunks(f, c, samples.has(id)));
  o.command = (line, h) => {
    const why = blockedLine(line);
    return why ? Promise.reject(new Error(why)) : api.command(line, h);
  };
  o.input = (d, id, from, n, stats) => api.input(d, id, from, n, stats).then((x) => maskInput(f, x));
  o.inputRaw = (d, id) => api.inputRaw(d, id).then((t) => (samples.has(id) ? t : f.text(t)));
  o.inputNames = () => refuse("name an input");
  o.team = () => api.team().then((t) => maskTeam(f, t));
  o.teamSync = () => api.teamSync().then((t) => maskTeam(f, t));
  o.bench = () => api.bench().then((b) => maskBench(f, b));
  o.benchJob = (members, days, force) => (members.length > 0 ? refuse("pick members") : api.benchJob(members, days, force));
  o.settings = () => api.settings().then((p) => maskSettings(f, p));
  o.saveSettings = () => refuse("save settings");
  o.complete = (line, day) => api.complete(line, day).then((cs: Completion[]) => cs.map((c) => ({ text: f.scrub(c.text), help: f.scrub(c.help) })));
  return o;
}

/**
 * Text frames as shown in public mode: each line's characters faked like
 * any private text, each cell keeping its original style (the colours stay).
 * One masker per player: a line is faked once, and keeps one id while the
 * original does, so the overview redraws only what changed.
 */
export function gridMasker(f: Faker): (g: TextGrid) => TextGrid {
  const done = new WeakMap<object, TextLine>();
  const line = (l: TextLine): TextLine => {
    const had = done.get(l.id);
    if (had) return had;
    let s = "";
    for (let c = 0; c < l.length; c++) s += String.fromCodePoint(l.cp(c));
    const cps = Array.from(f.text(s), (ch) => ch.codePointAt(0)!);
    const m: TextLine = { id: {}, length: l.length, cp: (c) => cps[c] ?? l.cp(c), style: (c) => l.style(c) };
    done.set(l.id, m);
    return m;
  };
  return (g) => ({
    rows: g.rows, key: g.key,
    line: (r) => { const l = g.line(r); return l && line(l); },
    text: () => f.text(g.text()),
  });
}
