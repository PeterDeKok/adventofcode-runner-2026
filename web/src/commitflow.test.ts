import { describe, expect, it } from "vitest";
import type { CommitPlan } from "./api";
import { benchOf, benchParts, benchPartsName, benchTarget, canCommit, catchUpLabel, choiceNote, commitAckKey, commitButton, commitLine, commitMark, commitRow, commitStep, filesNote, noteLabel, subject, suggestion, toggle, typeForKey, wantsLib } from "./commitflow";
import { handleKey } from "./keys";

function plan(p: Partial<CommitPlan>): CommitPlan {
  return {
    year: 2026, day: 3, part: 1, type: "solution", suggested: "solution", why: "part 1 has no solution commit yet",
    choices: [{ path: "d03/main.go", status: "modified" }],
    commits: [{ type: "solution", scope: "d03:p1", part: 1, summary: "Invented Puzzle 3", files: [{ path: "d03/main.go", status: "modified" }] }],
    others: [], warnings: [], refusals: [], needs: [], fingerprint: "0123456789ab", repo: "/r",
    types: [{ name: "solution", use: "" }, { name: "fix", use: "" }, { name: "perf", use: "" }, { name: "draw", use: "" }, { name: "refactor", use: "" }, { name: "lib", use: "" }, { name: "measure", use: "" }],
    ...p,
  };
}
const warned = plan({ warnings: [{ code: "no_benchmark", text: "no benchmark of this code: Runtime is its fastest run" }, { code: "not_accepted", part: 1, text: "part 1 is not accepted yet" }] });

describe("the commit key", () => {
  it("is C, c stays confirm-sample", () => {
    expect(handleKey({ pending: null }, "C", 25).action).toEqual({ kind: "commit" });
    expect(handleKey({ pending: null }, "c", 25).action).toEqual({ kind: "confirm" });
  });
  it("opens only on an unlocked day with code", () => {
    expect(canCommit({ locked: false, code: true })).toBe(true);
    expect(canCommit({ locked: true, code: true })).toBe(false);
    expect(canCommit({ locked: false, code: false })).toBe(false);
    expect(canCommit(null)).toBe(false);
  });
});

describe("commit presses", () => {
  it("commit at once without warnings", () => {
    expect(commitStep(plan({}), null, false)).toBe("commit");
    expect(commitButton(plan({}), null, false)).toEqual({ label: "[commit]", ack: false });
    expect(commitButton(plan({ commits: [...plan({}).commits, ...plan({}).commits] }), null, false).label).toBe("[commit 2]");
  });
  it("acknowledge warnings with one press, for this plan and these warnings only", () => {
    expect(commitStep(warned, null, false)).toBe("ack");
    expect(commitButton(warned, null, false)).toEqual({ label: "⚠ commit anyway", ack: true });
    const acked = commitAckKey(warned);
    expect(commitStep(warned, acked, false)).toBe("commit");
    expect(commitStep({ ...warned, fingerprint: "ffffffffffff" }, acked, false)).toBe("ack");
    expect(commitStep({ ...warned, warnings: [...warned.warnings, { code: "nondeterministic", text: "x" }] }, acked, false)).toBe("ack");
  });
  it("acknowledge an answer found in a file like any warning", () => {
    const found = plan({ warnings: [{ code: "contains_answer", text: "d03/main_test.go:3 contains your accepted answer to day 3 part 1" }] });
    expect(commitStep(found, null, false)).toBe("ack");
    expect(commitStep(found, commitAckKey(found), false)).toBe("commit");
    expect(commitLine(found, { type: "", note: "", lib: "", exclude: [] })).toContain("-ack contains_answer ");
  });
  it("wait for a type when nothing is suggested", () => {
    const none = plan({ type: "", suggested: "", why: "part 1 is committed (abc1234) and nothing tells what this change is", commits: [], needs: ["a type (-type): nothing suggests one"] });
    expect(commitStep(none, null, false)).toBe("blocked");
    expect(commitButton(none, null, false)).toEqual({ label: "[pick a type]", ack: false });
    expect(suggestion(none)).toBe("nothing suggested: part 1 is committed (abc1234) and nothing tells what this change is");
    expect(suggestion(plan({}))).toBe("suggested: solution, part 1 has no solution commit yet");
  });
  it("are blocked by refusals, missing summaries, no plan, or a benchmark running", () => {
    expect(commitStep(plan({ refusals: ["d03/input.txt:1 contains your input for day 3"] }), null, false)).toBe("blocked");
    expect(commitStep(plan({ needs: ["a summary (-m)"] }), null, false)).toBe("blocked");
    expect(commitStep(plan({ commits: [] }), null, false)).toBe("blocked");
    expect(commitStep(null, null, false)).toBe("blocked");
    expect(commitStep(plan({}), null, true)).toBe("blocked");
  });
});

describe("the command", () => {
  it("repeats exactly the plan shown, its acknowledgements, and -yes", () => {
    const line = commitLine({ ...warned, solution: "fast", type: "solution" }, { type: "", note: "it's a BFS", lib: "grid: N", exclude: ["d03/draw.go", "lib/x.go"] });
    expect(line).toBe("commit 3 -p 1 -type solution -s fast -m 'it'\\''s a BFS' -lib 'grid: N' -exclude 'd03/draw.go,lib/x.go' -ack no_benchmark,not_accepted -plan 0123456789ab -yes");
    expect(commitLine(plan({ type: "fix" }), { type: "fix", note: "", lib: "", exclude: [] })).toBe("commit 3 -p 1 -type fix -plan 0123456789ab -yes");
  });
});

describe("dialog bits", () => {
  it("labels the note by type", () => {
    expect(noteLabel("solution")).toMatch(/^body/);
    expect(noteLabel("perf")).toBe("summary");
    expect(noteLabel("measure")).toMatch(/^body/);
  });
  it("asks for a lib summary only when a lib commit goes before another", () => {
    const lib = { type: "lib", summary: "", files: [{ path: "lib/x.go", status: "modified" as const }] };
    expect(wantsLib(plan({ commits: [lib, ...plan({}).commits] }))).toBe(true);
    expect(wantsLib(plan({ type: "lib", commits: [lib] }))).toBe(false);
    expect(wantsLib(plan({}))).toBe(false);
  });
  it("ticks files in and out", () => {
    expect(toggle([], "b")).toEqual(["b"]);
    expect(toggle(["c"], "a")).toEqual(["a", "c"]);
    expect(toggle(["a", "c"], "a")).toEqual(["c"]);
  });
  it("numbers the types", () => {
    expect(typeForKey(plan({}), "3")).toBe("perf");
    expect(typeForKey(plan({}), "7")).toBe("measure");
    expect(typeForKey(plan({}), "8")).toBeNull();
    expect(typeForKey(plan({}), "b")).toBeNull();
    expect(typeForKey(null, "1")).toBeNull();
  });
  it("writes subjects as git will", () => {
    expect(subject(plan({}).commits[0])).toBe("solution(d03:p1): Invented Puzzle 3");
    expect(subject({ type: "lib", summary: "grid: N", files: [] })).toBe("lib: grid: N");
    expect(subject({ type: "solution", scope: "d03", summary: "Invented Puzzle 3", files: [] })).toBe("solution(d03): Invented Puzzle 3");
  });
  it("lists a commit's files, or says it has none", () => {
    expect(filesNote(plan({}).commits[0])).toBe("M d03/main.go");
    expect(filesNote({ type: "measure", scope: "d03:p1", summary: "x", files: [], empty: true })).toBe("(no files: it only records the part's numbers)");
    expect(filesNote({ type: "solution", scope: "d03:p1", summary: "x", files: [], empty: true })).toBe("(no files)");
  });
});

describe("the catch-up and the repo type", () => {
  it("run aoc commit -all with the plan shown, never a summary", () => {
    const all = plan({ all: true, day: 0, part: 0, days: [1, 3], warnings: [{ code: "no_benchmark", part: 1, text: "day 1 part 1: no benchmark" }] });
    expect(commitLine(all, { type: "", note: "ignored", lib: "grid: N", exclude: ["d04/x.go"] }))
      .toBe("commit -all -lib 'grid: N' -exclude d04/x.go -ack no_benchmark -plan 0123456789ab -yes");
    expect(commitLine(plan({ type: "repo", day: 0 }), { type: "repo", note: "go 1.25", lib: "", exclude: [] })).toBe("commit -type repo -m 'go 1.25' -plan 0123456789ab -yes");
    expect(choiceNote({ path: "go.mod", status: "modified", repo: true })).toBe(" · repo");
    expect(choiceNote({ path: "lib/x.go", status: "modified", shared: true })).toBe(" · shared");
    expect(choiceNote({ path: "README.md", status: "modified", repo: true, stats: true })).toBe(" · stats table");
  });
  it("label the button by what waits", () => {
    expect(catchUpLabel({ uncommitted: 3, commits: [] })).toBe("[commit 3 solved parts]");
    expect(catchUpLabel({ uncommitted: 1, unborn: true, commits: [] })).toBe("[commit 1 solved part + skeleton]");
    expect(catchUpLabel({ uncommitted: 0, unborn: true, commits: [] })).toBe("[commit the skeleton]");
    expect(catchUpLabel({ uncommitted: 0, commits: [] })).toBe("");
    expect(catchUpLabel({ uncommitted: 2, commits: null })).toBe("");
  });
});

describe("the commit status", () => {
  it("marks each part and words the day card's row", () => {
    const one = { day: 3, parts: ["3b9a1c2", ""] as [string, string] };
    expect([commitMark(one, 1), commitMark(one, 2), commitMark(undefined, 1)]).toEqual(["✓", "–", "–"]);
    expect(commitRow(one)).toEqual({ text: "p1 ✓ 3b9a1c2 · p2 –", changed: false });
    expect(commitRow({ day: 4, parts: ["", ""] })).toEqual({ text: "not committed", changed: false });
    expect(commitRow({ day: 4, parts: ["3b9a1c2", "3b9a1c2"], changed: true })).toEqual({ text: "✓ 3b9a1c2 · changed since", changed: true });
    const changed = { ...one, changed: true };
    expect(commitMark(changed, 1)).toBe("~");
    expect(commitRow(changed)).toEqual({ text: "p1 ✓ 3b9a1c2 · p2 – · changed since", changed: true });
    expect(commitRow({ day: 4, parts: ["", ""], changed: true }).changed).toBe(false);
  });
});

describe("the dialog's benchmark", () => {
  it("names and queues exactly the parts without a benchmark of this code", () => {
    const both = plan({ part: 2, no_benchmark: true, bench_parts: [1, 2], bench: "aoc bench 3" });
    expect(benchParts(both)).toEqual([1, 2]);
    expect(benchTarget(benchParts(both))).toBe(0); // one job, both parts
    expect(`no benchmark of ${benchOf(benchParts(both))}`).toBe("no benchmark of parts 1 and 2's code");
    expect(benchPartsName(benchTarget(benchParts(both)))).toBe("parts 1 and 2");

    // A day commit asked as part 2 where only part 1 lacks one: part 1, not the part asked.
    const one = plan({ part: 2, no_benchmark: true, bench_parts: [1], bench: "aoc bench 3 -p 1" });
    expect(benchTarget(benchParts(one))).toBe(1);
    expect(`no benchmark of ${benchOf(benchParts(one))}`).toBe("no benchmark of part 1's code");
    expect(benchPartsName(1)).toBe("part 1");
  });
  it("is nothing when every Runtime is a benchmark", () => {
    expect(benchParts(plan({}))).toEqual([]);
    expect(benchParts(null)).toEqual([]);
    expect(benchOf([])).toBe("this code");
  });
  it("falls back to the part asked when the server names no parts", () => {
    expect(benchParts(plan({ part: 2, no_benchmark: true }))).toEqual([2]);
  });
  it("blocks the commit while benchmarking, whatever it measures", () => {
    const both = plan({ part: 2, no_benchmark: true, bench_parts: [1, 2] });
    expect(commitStep(both, null, true)).toBe("blocked");
    expect(commitStep(both, null, false)).toBe("commit");
  });
});
