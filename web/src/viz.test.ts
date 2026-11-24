import { describe, expect, it } from "vitest";
import { drawCandidates, drawings, parseData, ticks } from "./viz";

describe("parseData", () => {
  it("reads points per series", () => {
    const d = parseData('{"x":1,"y":5,"series":"queue"}\n{"x":2,"y":7,"series":"queue"}\n{"x":1,"y":1}\nnoise\n');
    expect(d).toEqual({ kind: "points", series: [{ name: "queue", points: [[1, 5], [2, 7]] }, { name: "", points: [[1, 1]] }], skipped: 1 });
  });
  it("reads frames", () => {
    const d = parseData('{"frame":["#.",".#"],"label":"step 1"}\n{"frame":[".#","#."]}\n');
    expect(d).toEqual({ kind: "frames", frames: [{ label: "step 1", rows: ["#.", ".#"] }, { rows: [".#", "#."] }], skipped: 0 });
  });
  it("is null for anything else", () => {
    expect(parseData('{"level":"info"}\n')).toBeNull();
  });
});

describe("ticks", () => {
  it("picks round steps", () => {
    expect(ticks(0, 97)).toEqual([0, 20, 40, 60, 80, 100]);
    expect(ticks(3, 76)).toEqual([0, 20, 40, 60, 80]);
    expect(ticks(0.1, 0.5)).toEqual([0.1, 0.2, 0.3, 0.4, 0.5]);
  });
});

describe("drawings", () => {
  it("loads the run's data files, small enough, in name order", () => {
    expect(drawCandidates([
      { name: "b.jsonl", size: 10 }, { name: "a.ndjson", size: 10 }, { name: "pic.png", size: 10 }, { name: "huge.jsonl", size: 64 << 20 },
    ])).toEqual(["a.ndjson", "b.jsonl"]);
  });
  it("keeps frames files, one drawing each; points files are charts", () => {
    const got = drawings([
      { name: "grid.jsonl", text: '{"frame":["#."]}\n{"frame":[".#"]}\n' },
      { name: "queue.jsonl", text: '{"x":1,"y":2}\n' },
      { name: "log.jsonl", text: '{"level":"info"}\n' },
      { name: "path.jsonl", text: '{"frame":["@"],"label":"step 1"}\n' },
    ]);
    expect(got.map((d) => [d.name, d.data.frames.length])).toEqual([["grid.jsonl", 2], ["path.jsonl", 1]]);
  });
});
