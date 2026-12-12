import { describe, expect, it } from "vitest";
import type { Api, Chunk, DayView, InputDetail, Run, State, TeamView, YearOverview } from "./api";
import {
  blockedLine, differs, Faker, gridMasker, loadPublic, maskChunks, maskDay, maskInput, maskOverview, maskSettings, maskState, maskStory, maskTeam,
  maskRun, pickFactors, publicApi, rng, savePublic,
} from "./publicmode";
import type { TextGrid } from "./textgrid";
import { badge, mapStory, type Token } from "./storysamples";

const fk = (seed = 7) => new Faker(seed, { run: 2, res: 0.5, solve: 0.5 });

/** The character classes of a string: 9 digit, a lower, A upper, else itself. */
const shape = (s: string) => s.replace(/[0-9]/g, "9").replace(/[a-z]/g, "a").replace(/[A-Z]/g, "A");

const run = (o: Partial<Run> = {}): Run => ({
  id: "r1", at: "2026-12-03T05:20:00Z", year: 2026, day: 3, part: 1, input: "abcd", input_kind: "input", personal: true,
  answer: "123456", verdict: "correct", mode: "native", metrics: { wall_ns: 1_000_000, peak_rss: 4096 }, measurement_version: 1,
  seq: 1, label: "your input", ...o,
});

const day = (o: Partial<DayView> = {}): DayView => ({
  year: 2026, day: 3, unlock: "2026-12-03T05:00:00Z", locked: false, title: "t",
  articles: ["<p>For example, <code>4361</code>.</p><p>Your puzzle answer was <code>123456</code>.</p>"],
  input: true,
  samples: [{ id: "s1", short: "s1", index: 1, part: 1, expected: "4361", provenance: "confirmed", input: "s1", last: run({ id: "r0", input_kind: "sample", answer: "4361", expected: "4361", personal: false, label: "sample 1" }) }],
  runs: [run(), run({ id: "r2", seq: 2, answer: "654321", verdict: "wrong", expected: "123456" })],
  inputs: [{ id: "abcd", short: "abcd", kind: "input", personal: true, label: "your input", p1: { value: "123456", provenance: "accepted" } },
    { id: "s1", short: "s1", kind: "sample", index: 1 }],
  submissions: [{ schema: 1, year: 2026, day: 3, part: 1, answer: "123456", outcome: "accepted", at: "2026-12-03T06:00:00Z" }],
  parts: [{ part: 1, accepted: "123456", best_ns: 1_000_000, wrong_count: 0, default_answer: "123456",
    star: { at: "2026-12-03T06:00:00Z", official_s: 3600, yours_s: 1800 } }],
  solutions: ["main"], benchmarks: [{ solution: "main", part: 1, code: "c", median_ns: 500, lo_ns: 400, hi_ns: 600, runs: 10, verdict: "correct", canonical: true, personal: true, at: "2026-12-03T07:00:00Z" }],
  repo: "/home/someone/work/aoc-2026", code: true, code_dir: "d03", fetched: {},
  ...o,
});

describe("public mode switch", () => {
  it("is off unless turned on, kept per browser, and survives storage that throws", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
    expect(loadPublic(st)).toBe(false);
    savePublic(st, true);
    expect(loadPublic(st)).toBe(true);
    savePublic(st, false);
    expect(loadPublic(st)).toBe(false);
    const bad = { getItem: () => { throw new Error("no"); }, setItem: () => { throw new Error("no"); } };
    expect(loadPublic(bad)).toBe(false);
    expect(() => savePublic(bad, true)).not.toThrow();
    expect(loadPublic(undefined)).toBe(false);
  });
});

describe("fakes", () => {
  it("keep the shape: digits, letters with their case, length, punctuation and spaces", () => {
    const f = fk();
    for (const s of ["123456", "-42", "ABCDEFGH", "abc,def", "Hello World 12", "x=1, y=-2", "1,2 -> 3,4"]) {
      const out = f.text(s);
      expect(out).not.toBe(s);
      expect(shape(out)).toBe(shape(s));
    }
  });
  it("are deterministic: the same value always gets the same fake, others another", () => {
    const f = fk();
    expect(f.answer("123456")).toBe(f.answer("123456"));
    expect(f.text("abc 123456 abc")).toBe(`${f.token("abc")} ${f.token("123456")} ${f.token("abc")}`);
    expect(f.answer("123456")).not.toBe(f.answer("123457"));
    // Another page load (seed) fakes differently.
    expect(fk(8).answer("123456")).not.toBe(f.answer("123456"));
  });
  it("keep a number's first digit non-zero", () => {
    const f = fk();
    for (let i = 1; i < 200; i++) expect(f.token(String(i * 7919))[0]).not.toBe("0");
  });
  it("keep escapes, so colours survive", () => {
    const f = fk();
    const s = "\x1b[31mred 42\x1b[0m \x1b[10;20Hgo";
    const out = f.text(s);
    expect(out.startsWith("\x1b[31m")).toBe(true);
    expect(out).toContain("\x1b[0m");
    expect(out).toContain("\x1b[10;20H");
    expect(out).not.toContain("red 42");
  });
  it("shuffle a drawn line's symbols among its own, and keep data lines' punctuation", () => {
    const f = fk();
    const maze = "#.#...##.#..#.##";
    const out = f.text(maze);
    expect(out).toHaveLength(maze.length);
    expect(out).toMatch(/^[#.]+$/);
    expect(out).not.toBe(maze);
    expect(f.text(maze)).toBe(out); // the same line, the same noise
    expect(f.text("1,2,3,4,5")).toMatch(/^\d,\d,\d,\d,\d$/);
    // Lines keep their breaks: a grid stays a grid.
    expect(f.text("#..#\n.##.\n#..#").split("\n").map((l) => l.length)).toEqual([4, 4, 4]);
  });
  it("give people stable, distinct fake names", () => {
    const f = fk();
    const a = f.name("Peter de Kok"), b = f.name("Someone Else");
    expect(a).not.toBe("Peter de Kok");
    expect(a).not.toBe(b);
    expect(f.name("Peter de Kok")).toBe(a);
    expect(f.handle("pdk")).toMatch(/^[a-z0-9]+$/);
    for (let i = 0; i < 40; i++) f.name(`person ${i}`);
    expect(f.name("person 39")).toMatch(/^Player \d+$/);
  });
  it("replace paths by placeholders: a year's repo, home, dot dirs, the rest", () => {
    const f = fk();
    f.root("/home/someone/work/aoc-2026", 2026);
    expect(f.path("/home/someone/work/aoc-2026")).toBe("~/aoc/2026");
    expect(f.path("/home/someone/work/aoc-2026/d03/main.go")).toBe("~/aoc/2026/d03/main.go");
    expect(f.path("/home/someone/.config/aoc/profile.toml")).toBe("~/.config/aoc/profile.toml");
    expect(f.path("/home/someone/secret/place/file.txt")).toBe("~/…/place/file.txt");
    expect(f.path("/Users/someone")).toBe("~");
    expect(f.path("d03/main.go")).toBe("d03/main.go");
  });
  it("scale timings by one factor per kind", () => {
    const f = fk();
    expect(f.ns(1000)).toBe(2000);
    expect(f.res(1000)).toBe(500);
    expect(f.secs(3600)).toBe(1800);
    // A moment on a day: its time since the unlock (05:00 UTC) scaled like the solve times.
    expect(f.moment("2026-12-03T07:00:00Z", 2026, 3)).toBe("2026-12-03T06:00:00.000Z");
  });
  it("pick factors away from 1, and solve factors under 1", () => {
    const r = rng(1);
    for (let i = 0; i < 100; i++) {
      const x = pickFactors(r);
      for (const k of [x.run, x.res]) expect(k >= 1.3 || k <= 1 / 1.3).toBe(true);
      expect(x.solve).toBeGreaterThanOrEqual(0.45);
      expect(x.solve).toBeLessThan(0.85);
    }
  });
  it("scrub free text: known answers and names, paths, e-mail, run times, long numbers", () => {
    const f = fk();
    const a = f.answer("4242");
    const n = f.name("Alice");
    f.root("/home/someone/aoc", 2026);
    const out = f.scrub("part 1: 4242 correct in 1.5 ms (/home/someone/aoc/d01) by Alice <alice@example.org> · 987654 · solved in 1h0m0s · git@github.com:alice/stats.git");
    expect(out).toContain(`part 1: ${a} correct in 3.0 ms (~/aoc/2026/d01) by ${n} <you@example.com>`);
    expect(out).not.toContain("987654");
    expect(out).toContain("solved in 30m0s");
    expect(out).not.toContain("alice/");
    // Small numbers that are not known answers stay (day 3, part 1).
    expect(f.scrub("day 3 part 1")).toBe("day 3 part 1");
    expect(f.scrub("mem 13.8MB · cap 4 MiB")).toBe("mem 6.9MB · cap 4 MiB");
  });
  it("fake a known long answer once, the same as everywhere else", () => {
    const f = fk();
    const a = f.answer("12345");
    expect(f.scrub("part 1: 12345")).toBe(`part 1: ${a}`);
    expect(f.scrub(`part 1: 12345`)).toBe(f.scrub("part 1: 12345"));
  });
  it("fake what a program printed in aoc run's output, and only scrub the rest", () => {
    const f = fk();
    const out = f.output("build (speed): go build\n\x1b[2m── your input · part 1 ────\x1b[0m\nread 20 numbers\n#..#.##..#\n\x1b[0mday 1 part 1: 8305  [correct]  wall 4.84ms");
    const l = out.split("\n");
    expect(l[0]).toBe("build (speed): go build");
    expect(l[1]).toBe("\x1b[2m── your input · part 1 ────\x1b[0m");
    expect(l[2]).toBe(f.text("read 20 numbers"));
    expect(l[3]).not.toBe("#..#.##..#");
    expect(l[4]).toBe("\x1b[0mday 1 part 1: 8305  [correct]  wall 9.68ms");
    // A sample's section is faked too, and its result line has the sample's fake answer.
    expect(f.output("── sample ab12 · part 1 ──\nsum 14\nsample ab12 part 1: correct (14)"))
      .toBe(`── sample ab12 · part 1 ──\n${f.text("sum 14")}\nsample ab12 part 1: correct (${f.answer("14")})`);
  });
  it("fake a sample's result lines: aoc run's and the watcher's", () => {
    const f = fk();
    expect(f.verdicts('sample ab12 part 2: wrong (got "6,0", want "14")')).toBe(`sample ab12 part 2: wrong (got "${f.answer("6,0")}", want "${f.answer("14")}")`);
    expect(f.verdicts("sample ab12: got 12, want 14")).toBe(`sample ab12: got ${f.answer("12")}, want ${f.answer("14")}`);
    expect(f.verdicts("sample ab12: failed")).toBe("sample ab12: failed");
  });
  it("fake a sample's params like answers: in its run's label and result lines", () => {
    const f = fk();
    const r = maskRun(f, { id: "r", at: "2026-12-01T05:01:00Z", year: 2026, day: 1, part: 1, input: "s1", input_kind: "sample", verdict: "correct", mode: "native",
      metrics: {}, measurement_version: 1, seq: 1, label: "sample 2 · steps=64", params: { steps: "64" } } as Run);
    expect(r.params).toEqual({ steps: f.answer("64") });
    expect(r.label).toBe(`sample 2 · steps=${f.answer("64")}`);
    const out = f.output("── sample ab12 · steps=64 · part 1 ──\nsum 14\nsample ab12 · steps=64 part 1: correct (14)").split("\n");
    expect(out[0]).toBe(`── sample ab12 · steps=${f.answer("64")} · part 1 ──`);
    expect(out[1]).toBe(f.text("sum 14"));
    expect(out[2]).toContain(`part 1: correct (${f.answer("14")})`);
    expect(out[2]).not.toContain("=64");
  });
  it("fake a sample run's output like any other", () => {
    const f = fk();
    expect(maskChunks(f, [{ at_ns: 100, stream: "out", data: "sum 14\n" }])).toEqual([{ at_ns: 200, stream: "out", data: `${f.text("sum 14")}\n` }]);
  });
  it("fake a determinism note's answers, not its run numbers or counts", () => {
    const f = fk();
    expect(differs(f, "#4 7291 · #6 7290")).toBe(`#4 ${f.answer("7291")} · #6 ${f.answer("7290")}`);
    expect(differs(f, "7291 ×8 · 7290 ×5")).toBe(`${f.answer("7291")} ×8 · ${f.answer("7290")} ×5`);
  });
});

describe("masking the API's answers", () => {
  it("fakes a day's answers consistently: strip, runs, submissions, inputs and the story agree", () => {
    const f = fk();
    const v = maskDay(f, day());
    const a = v.parts[0].accepted!;
    expect(a).not.toBe("123456");
    expect(v.parts[0].default_answer).toBe(a);
    expect(v.runs[0].answer).toBe(a);
    expect(v.runs[1].expected).toBe(a); // the expectation equals the accepted answer, faked the same
    expect(v.runs[1].answer).not.toBe(a);
    expect(v.submissions[0].answer).toBe(a);
    expect(v.inputs[0].p1?.value).toBe(a);
    expect(v.articles[0]).toContain(`Your puzzle answer was <code>${a}</code>`);
  });
  it("fakes the samples like the story: input, expected answer, its runs, its entry", () => {
    const f = fk();
    const v = maskDay(f, day());
    const s = v.samples[0];
    expect(s.expected).toBe(f.answer("4361"));
    expect(s.expected).not.toBe("4361");
    expect(s.input).toBe(f.text("s1"));
    // A passing sample still passes: its answer and expectation are the same fake.
    expect(s.last?.answer).toBe(s.expected);
    expect(s.last?.expected).toBe(s.expected);
    expect(s.last?.verdict).toBe("correct");
    expect(s.last?.label).toBe("sample 1");
    expect(badge(s, v.runs).head).toBe(`sample 1 · p1 → ${s.expected}`);
    expect(v.articles[0]).toContain(`<code>${s.expected}</code>`);
    expect(v.inputs[1]).toEqual({ id: "s1", short: "s1", kind: "sample", index: 1, p1: undefined, p2: undefined });
    const withAns = maskDay(f, day({ inputs: [{ id: "s1", short: "s1", kind: "sample", index: 1, label: "sample 1", p1: { value: "4361", provenance: "confirmed" } }] }));
    expect(withAns.inputs[0].p1?.value).toBe(s.expected);
    expect(withAns.inputs[0].label).toBe("sample 1");
  });
  it("fakes an edited sample's original text and the declined list like the samples", () => {
    const f = fk();
    const base = day();
    const v = maskDay(f, {
      ...base,
      samples: [{ ...base.samples[0], original: "s0" }],
      declined: [{ id: "d1", short: "d1", how: "declined", input: "s0", p1: { value: "4361", provenance: "suggested" } }],
    });
    expect(v.samples[0].original).toBe(f.text("s0"));
    expect(v.declined?.[0].input).toBe(f.text("s0"));
    expect(v.declined?.[0].p1?.value).toBe(f.answer("4361"));
    expect(v.declined?.[0].p1?.value).not.toBe("4361");
  });
  it("scales a day's timings and moves its moments, and hides its paths", () => {
    const f = fk();
    const v = maskDay(f, day());
    expect(v.runs[0].metrics.wall_ns).toBe(2_000_000);
    expect(v.runs[0].metrics.peak_rss).toBe(2048);
    expect(v.parts[0].best_ns).toBe(2_000_000);
    expect(v.benchmarks[0].median_ns).toBe(1000);
    expect(v.parts[0].star?.official_s).toBe(1800);
    expect(v.parts[0].star?.yours_s).toBe(900);
    expect(v.parts[0].star?.at).toBe("2026-12-03T05:30:00.000Z");
    expect(v.submissions[0].at).toBe(v.parts[0].star?.at); // the accepted submission is the star
    expect(v.repo).toBe("~/aoc/2026");
  });
  it("fakes the state's day times and paths, and the year's box plots coherently", () => {
    const f = fk();
    const st = maskState(f, {
      year: 2026, now: "", mode: "live", auto_fetch: true, gateway: "", stars: 2, years: [], default_year: 2026,
      days: [{ day: 1, unlock: "", locked: false, stars: 2, story_parts: 2, input: true, times: [{ day: 1, part: 1, ns: 10 }] }],
      ready: { cookie: "stored", store: "agent", contact: true, contract: "aoc.toml", repo: "/home/x/aoc", executors: {}, runs: "native" },
      running: { args: ["run", "/home/x/aoc/d01"], started: "" },
    } as State);
    expect(st.days[0].times?.[0].ns).toBe(20);
    expect(st.ready.repo).toBe("~/aoc/2026");
    expect(st.running?.args[1]).toBe("~/aoc/2026/d01");
    const ov = maskOverview(f, {
      year: 2026, days: 1, stars: 2, stars_max: 50, times: [{ day: 1, part: 1, ns: 10 }], untimed: [], benchmarked: 1,
      part1: { n: 1, min: 10, q1: 10, median: 10, q3: 10, max: 10, total: 10 }, part2: null, all: null, slowest: { day: 1, part: 1, ns: 10 },
      solves: [{ day: 1, part: 1, at: "2026-12-01T07:00:00Z", official_s: 7200 }], commits: null, uncommitted: 0, langs: [], runs: [],
    } as YearOverview);
    expect(ov.part1).toEqual({ n: 1, min: 20, q1: 20, median: 20, q3: 20, max: 20, total: 20 });
    expect(ov.slowest?.ns).toBe(20);
    expect(ov.solves[0].official_s).toBe(3600);
    expect(ov.solves[0].at).toBe("2026-12-01T06:00:00.000Z");
  });
  it("fakes your input's text and a sample's", () => {
    const f = fk();
    const d = (kind: "input" | "sample"): InputDetail => ({
      id: "x", short: "x", kind, personal: kind === "input", path: "/home/x/data/inputs/x.txt", from: 0, total: 1,
      lines: [{ n: 1, text: "467..114..", len: 10 }],
    });
    expect(maskInput(f, d("input")).lines[0].text).not.toBe("467..114..");
    expect(maskInput(f, d("input")).lines[0].text).toBe(f.text("467..114.."));
    expect(maskInput(f, d("sample")).lines[0].text).toBe(f.text("467..114.."));
    expect(maskInput(f, d("sample")).path).toBe("~/…/inputs/x.txt");
  });
  it("fakes run output, keeping streams and scaling when it was printed", () => {
    const f = fk();
    const cs: Chunk[] = [{ at_ns: 100, stream: "out", data: "answer 123456\n" }];
    expect(maskChunks(f, cs)).toEqual([{ at_ns: 200, stream: "out", data: `answer ${f.answer("123456")}\n`.replace("answer", f.token("answer")) }]);
  });
  it("gives the team's people fake names, and keeps stars", () => {
    const f = fk();
    const t = maskTeam(f, {
      configured: true, url: "git@github.com:acme/stats.git", sync: {}, has_data: true, stale: false, name: "Acme", year: 2026, days: 12, unlocked: 3,
      attested: true, members: [{ handle: "pdk", name: "Peter", board: "on", stars: 6, local_score: 10 }],
      others: [{ aoc_id: 12345, name: "Stranger", stars: 2, day_stars: [2] }], syncing: false, interval_ns: 0,
    } as TeamView);
    expect(t.members[0].name).not.toBe("Peter");
    expect(t.members[0].stars).toBe(6);
    expect(t.others?.[0].name).not.toBe("Stranger");
    expect(t.name).toBe("the team");
    expect(t.url).not.toContain("acme");
  });
  it("scrubs the team's bench machines, and survives them missing or null", () => {
    const base = {
      configured: true, sync: {}, has_data: true, stale: false, year: 2026, days: 12, unlocked: 3,
      attested: true, members: [], syncing: false, interval_ns: 0,
    };
    const f = fk();
    // The member's handle is learnt first, so machines named after it are scrubbed.
    const listed = maskTeam(f, {
      ...base, members: [{ handle: "pdk", name: "Peter", board: "no_id", stars: 0, local_score: 0 }],
      bench: { machine: "pdk-laptop", machines: ["pdk-laptop", "pdk-desktop"] },
    } as TeamView);
    expect(listed.bench?.machines).toHaveLength(2);
    expect(listed.bench?.machines?.join(" ")).not.toContain("pdk");
    expect(listed.bench?.machine).not.toContain("pdk");
    for (const bench of [{ machine: "m1", machines: null }, { machine: "m1" }]) {
      const t = maskTeam(fk(), { ...base, bench } as TeamView);
      expect(t.bench?.machines).toEqual([]);
    }
    expect(maskTeam(fk(), base as TeamView).bench).toBeUndefined();
  });
  it("puts placeholders in the settings", () => {
    const f = fk();
    const p = maskSettings(f, {
      profile: "/home/x/.config/aoc/profile.toml",
      fields: [
        { key: "contact", section: "You", title: "", help: "", kind: "text", value: "me@mail.org", display: "me@mail.org" },
        { key: "github", section: "", title: "", help: "", kind: "text", value: "pdk", display: "pdk" },
        { key: "repo", section: "", title: "", help: "", kind: "text", value: "/home/x/code/aoc", display: "/home/x/code/aoc" },
      ],
    });
    expect(p.fields[0].value).toBe("you@example.com");
    expect(p.fields[1].display).not.toBe("pdk");
    expect(p.fields[2].display).toBe("~/code/aoc");
    expect(p.profile).toBe("~/.config/aoc/profile.toml");
  });
});

/** The story's example blocks and emphasized answers, as storyview.tsx finds them in the page (no DOM here). */
function storyTokens(articles: string[]): Token[] {
  const dec = (t: string) => t.replace(/<[^>]*>/g, "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&amp;/g, "&");
  const out: Token[] = [];
  articles.forEach((a, article) => {
    for (const m of a.matchAll(/<pre>([\s\S]*?)<\/pre>|<code><em>(.*?)<\/em><\/code>/g)) {
      out.push(m[1] !== undefined ? { kind: "block", article, text: dec(m[1]) } : { kind: "em", article, text: dec(m[2]) });
    }
  });
  return out;
}
const tags = (h: string) => h.match(/<[^>]*>/g)?.join("") ?? "";
const prose = (h: string) => h.replace(/<pre>[\s\S]*?<\/pre>|<code>[\s\S]*?<\/code>/g, " ").replace(/<[^>]*>/g, " ").replace(/&[a-z]+;/g, " ");

describe("the story in public mode", () => {
  const p1 = `<h2>--- Day 3: Gear Ratios ---</h2><p>The engineer explains that an <em>engine part</em> seems to be missing. If you can <a href="https://en.wikipedia.org/wiki/Gear" target="_blank" rel="noopener noreferrer">add up</a> all the part numbers, you'll know which one; it's <span title="Don't worry, it's not &quot;that&quot; one.">one of 467</span>.</p>
<p>Here is an example engine schematic:</p>
<pre><code>467..114..
...*......
..35..633.
</code></pre>
<p>In this schematic, two numbers are not part numbers. Every other number is, so their sum is <code><em>4361</em></code>.</p>
<ul><li>Use <code>a &lt; b</code> &amp; carry on &rarr; done.</li></ul>`;
  const p2 = `<h2 id="part2">--- Part Two ---</h2><p>A <em>gear</em> is any <code>*</code> symbol. In the example above, the sum is <code><em>467835</em></code>.</p>`;
  const sample = { id: "s1", short: "s1", index: 1, part: 1, expected: "4361", provenance: "confirmed" as const, input: "467..114..\n...*......\n..35..633.\n" };
  const sample2 = { ...sample, part: 2, expected: "467835" };
  const view = () => day({ title: "Gear Ratios", articles: [p1, p2], samples: [sample, sample2], runs: [] });

  it("keeps the HTML structure and AoC's frame, with the day's number", () => {
    const v = maskDay(fk(), view());
    expect(tags(v.articles[0]).replace(/title="[^"]*"/, "")).toBe(tags(p1).replace(/title="[^"]*"/, ""));
    expect(tags(v.articles[1])).toBe(tags(p2));
    expect(v.articles[0]).toMatch(/^<h2>--- Day 3: [A-Z][a-z]+ [A-Z][a-z]+ ---<\/h2>/);
    expect(v.articles[0]).not.toContain("Gear Ratios");
    expect(v.articles[1]).toContain(`<h2 id="part2">--- Part Two ---</h2>`);
    expect(v.articles[0]).toContain(`href="https://en.wikipedia.org/wiki/Gear"`);
    // The title is the h2's filler, everywhere.
    expect(v.title).not.toBe("Gear Ratios");
    expect(v.articles[0]).toContain(`--- Day 3: ${v.title} ---`);
  });
  it("replaces every word of the prose with filler of about its length, keeping punctuation and rhythm", () => {
    const f = fk();
    const v = maskDay(f, view());
    const before = prose(p1), after = prose(v.articles[0]);
    // Not one word of the story is left (the filler is lorem ipsum).
    const words = new Set(before.match(/[A-Za-z]{3,}/g));
    words.delete("Day"); // the frame: --- Day 3: 
    for (const w of after.match(/[A-Za-z]{3,}/g) ?? []) expect(words.has(w), w).toBe(false);
    // The same length, word for word, punctuation and spaces kept.
    const rhythm = (t: string) => t.replace(/[A-Za-z]/g, "a").replace(/a+/g, "a").replace(/[0-9]/g, "9");
    expect(rhythm(after)).toBe(rhythm(before));
    expect(after.length).toBeGreaterThan(before.length * 0.8);
    expect(after.length).toBeLessThan(before.length * 1.2);
    // Capitals stay at the starts of sentences.
    expect(after).toMatch(/\. [A-Z]/);
    // A number in the prose gets its value's fake.
    expect(v.articles[0]).toContain(`${f.answer("467")}</span>`);
    // Hover texts too.
    const title = /title="([^"]*)"/.exec(v.articles[0])![1];
    expect(title).not.toContain("worry");
    expect(title).toMatch(/^[A-Z][a-z]+'[a-z]+ [a-z]+, [a-z]+'[a-z]+ [a-z]+ &quot;[a-z]+&quot; [a-z]+\.$/);
  });
  it("is deterministic per page load, and differs between page loads", () => {
    expect(maskDay(fk(), view()).articles).toEqual(maskDay(fk(), view()).articles);
    expect(maskDay(fk(8), view()).articles[0]).not.toBe(maskDay(fk(), view()).articles[0]);
  });
  it("fakes examples and code like the samples taken from them: a block is its sample, an answer its badge", () => {
    const f = fk();
    const v = maskDay(f, view());
    const tokens = storyTokens(v.articles);
    expect(tokens.map((t) => t.kind)).toEqual(["block", "em", "em"]);
    expect(tokens[0].text).toBe(f.text("467..114..\n...*......\n..35..633.\n"));
    expect(tokens[0].text).not.toContain("467");
    const m = mapStory(tokens, v.samples);
    expect(m.byBlock[0].map((s) => s.part)).toEqual([1, 2]);
    expect(m.answerAt).toEqual({ 1: "s1/1", 2: "s1/2" });
    expect(tokens[1].text).toBe(v.samples[0].expected);
    // Inline code keeps its shape; entities come back encoded, unknown ones as they were.
    expect(v.articles[0]).toMatch(/<code>[a-z] &lt; [a-z]<\/code> &amp; [a-z]+ [a-z]+ &rarr; [a-z]+\./);
    expect(v.articles[1]).toContain("<code>*</code>");
  });
  it("keeps your answer's line, with your answer's fake", () => {
    const f = fk();
    expect(maskStory(f, "<p>Your puzzle answer was <code>123456</code>.</p>")).toBe(`<p>Your puzzle answer was <code>${f.answer("123456")}</code>.</p>`);
  });
});

describe("text frames", () => {
  it("fake each line's characters and keep each cell's style", () => {
    const f = fk();
    const rows = ["#..#", "abc1"];
    const lines = rows.map((s) => ({ id: {}, length: s.length, cp: (c: number) => s.codePointAt(c)!, style: (c: number) => (c === 0 ? { fg: "red" } : undefined) }));
    const g: TextGrid = { rows: 2, key: 1, line: (r) => lines[r], text: () => rows.join("\n") };
    const m = gridMasker(f)(g);
    const text = (r: number) => Array.from({ length: m.line(r)!.length }, (_, c) => String.fromCodePoint(m.line(r)!.cp(c))).join("");
    expect(text(1)).toBe(f.text("abc1"));
    expect(text(1)).not.toBe("abc1");
    expect(m.line(1)!.style(0)).toEqual({ fg: "red" });
    expect(m.line(0)).toBe(m.line(0)); // one fake per line: its id stays
    expect(m.text()).toBe(f.text("#..#\nabc1"));
  });
});

describe("nothing faked goes back", () => {
  it("refuses submit, commit and sample lines, and printing the story, with the reason", () => {
    expect(blockedLine("submit 3 -p 1 4242")).toBe("turn off public mode to submit");
    expect(blockedLine("aoc commit 3")).toBe("turn off public mode to commit");
    expect(blockedLine("run 3 -p 1")).toBeNull();
    expect(blockedLine("run 3 -p 1 -samples")).toBeNull();
    expect(blockedLine("samples confirm -day 3 -part 1 s1")).toBe("turn off public mode to confirm a sample");
    expect(blockedLine("samples reject -day 3 -part 1 s1")).toBe("turn off public mode to drop a sample's answer");
    expect(blockedLine("aoc samples add -day 3 -part 1")).toBe("turn off public mode to add a sample");
    expect(blockedLine("samples decline -day 3 -part 1 s1")).toBe("turn off public mode to decline a sample");
    expect(blockedLine("samples delete -day 3 s1")).toBe("turn off public mode to delete a sample");
    expect(blockedLine("samples restore -day 3 s1")).toBe("turn off public mode to restore a sample");
    expect(blockedLine("samples edit -day 3 -part 1 -answer=4 s1")).toBe("turn off public mode to edit a sample");
    expect(blockedLine("samples -day 3")).toMatch(/^turn off public mode to show the samples/);
    expect(blockedLine("samples show s1")).toMatch(/^turn off public mode to show the samples/);
    expect(blockedLine("story 3")).toMatch(/^turn off public mode to print the story/);
  });
  it("wraps the Api: reads faked, sends that carry shown values refused, the rest untouched", async () => {
    const f = fk();
    const sent: string[] = [];
    const raw = {
      day: async () => day(),
      command: async (line: string) => { sent.push(line); return { code: 0, stdout: "", stderr: "", args: [line], took_ns: 0, changed: false }; },
      inputNames: async () => { sent.push("names"); return {}; },
      saveSettings: async () => { sent.push("settings"); return {}; },
      preview: async () => { sent.push("preview"); return {}; },
      benchJob: async () => { sent.push("bench"); return {}; },
      addSample: async () => { sent.push("sample"); return {}; },
      fetchDay: async () => ({ state: "queued" }),
    } as unknown as Api;
    const api = publicApi(raw, f);
    expect((await api.day(3)).parts[0].accepted).toBe(f.answer("123456"));
    await expect(api.command("submit 3 -p 1 999")).rejects.toThrow("turn off public mode to submit");
    await expect(api.inputNames(3, "x", "a", "b")).rejects.toThrow("public mode");
    await expect(api.saveSettings({})).rejects.toThrow("public mode");
    await expect(api.preview(3, 1, "x")).rejects.toThrow("public mode");
    await expect(api.benchJob(["pdk"], [], false)).rejects.toThrow("public mode");
    await expect(api.addSample(3, 1, "1\n", "1")).rejects.toThrow("turn off public mode to add a sample");
    await expect(api.command("samples confirm -day 3 -part 1 s1")).rejects.toThrow("turn off public mode to confirm a sample");
    await api.benchJob([], [3], false);
    await api.command("run 3");
    expect(await api.fetchDay(3)).toEqual({ state: "queued" }); // not wrapped: passed through
    expect(sent).toEqual(["bench", "run 3"]);
  });
  it("masks a profile run's profile.json as data: names faked, times scaled, labels kept", async () => {
    const f = fk();
    const rep = {
      schema: 1, meta: { harness: "4", calls: 3, cpu_calls: 3, alloc_calls: 0, trace_calls: 0, median_ns: 100, min_ns: 90, loop_ns: 300, target: 10, stop: "samples", repeatable: "consistent" },
      samples: 10, total_ns: 1000, gc_share: 0.1,
      paths: [{ frames: ["solve", "walkGrid"], ns: 500, share: 0.5 }],
      hot: [{ name: "main.walkGrid", display: "walkGrid", flat_ns: 400, cum_ns: 500, flat: 0.4, cum: 0.5, per_call_ns: 166 }],
      funcs: null, patterns: [{ label: "map access", func: "walkGrid", share: 0.2, via: ["runtime.mapaccess1"] }],
      has_allocs: false, allocs_per_call: 0, bytes_per_call: 0, baseline: {}, diff: null, notes: null, files: [],
    };
    const raw = { runFile: async (_d: number, _id: string, name: string) => (name === "profile.json" ? JSON.stringify(rep) : "walkGrid 12") } as unknown as Api;
    const api = publicApi(raw, f);
    const got = JSON.parse(await api.runFile(3, "r", "profile.json"));
    expect(got.hot[0].display).toBe(f.text("walkGrid"));
    expect(got.hot[0].display).not.toBe("walkGrid");
    expect(got.paths[0].frames).toEqual([f.text("solve"), f.text("walkGrid")]);
    expect(got.meta.median_ns).toBe(200); // run times ×2 in fk
    expect(got.hot[0].cum).toBe(0.5);
    expect(got.patterns[0]).toEqual({ label: "map access", func: f.text("walkGrid"), share: 0.2, via: ["runtime.mapaccess1"] });
    expect(await api.runFile(3, "r", "summary.txt")).toBe(f.text("walkGrid 12"));
    expect(maskRun(f, { metrics: {}, profile: { calls: 3, median_ns: 100 } } as unknown as Run).profile?.median_ns).toBe(200);
  });
  it("leaves everything alone when off: the raw Api is used as is", async () => {
    // Off means App uses the Api itself; the maskers are never called. The
    // data a masker gets is never changed in place either.
    const v = day({ title: "Gear Ratios", articles: ["<h2>--- Day 3: Gear Ratios ---</h2><p>For example:</p><pre><code>1\n2\n</code></pre>"] });
    const before = JSON.stringify(v);
    maskDay(fk(), v);
    expect(JSON.stringify(v)).toBe(before);
    const d: InputDetail = { id: "s1", short: "s1", kind: "sample", path: "/x", from: 0, total: 1, lines: [{ n: 1, text: "1", len: 1 }] };
    const dBefore = JSON.stringify(d);
    maskInput(fk(), d);
    expect(JSON.stringify(d)).toBe(dBefore);
  });
});
