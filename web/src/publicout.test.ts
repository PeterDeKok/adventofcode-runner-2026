import { describe, expect, it } from "vitest";
import type { Api } from "./api";
import { LiveLog } from "./outview";
import { newFaker, OUT_HEADER, OUT_INSIDE, OUT_PLAIN, OUT_VERDICT, outputKinds, publicApi } from "./publicmode";

// Public mode and the output viewer: a live command's lines are faked one
// at a time as they are drawn, exactly as the whole text was; a
// recording's pages are faked as private text (trim lines kept), and
// search is refused (it would say where real text is).
describe("public mode, output in lines", () => {
  const seeded = () => { let s = 7; return () => (s = (s * 48271) % 2147483647) / 2147483647; };
  const text = "build (speed): go build\n\x1b[2m── your input · part 1 ────\x1b[0m\nread 20 numbers\n#..#.##..#\n\x1b[0mday 1 part 1: 8305  [correct]  wall 4.84ms\n" +
    "── sample ab12 · part 1 ──\nsum 14\nsample ab12 part 1: correct (14)";

  it("classifies lines as Faker.output reads them", () => {
    const k = outputKinds();
    expect(text.split("\n").map((l) => k(l))).toEqual([OUT_PLAIN, OUT_HEADER, OUT_INSIDE, OUT_INSIDE, OUT_PLAIN, OUT_HEADER, OUT_INSIDE, OUT_VERDICT]);
  });

  it("fakes a live log's lines one by one exactly as the whole text", () => {
    const f = newFaker(seeded());
    const whole = f.output(text).split("\n");
    const log = new LiveLog(1 << 20, { classify: outputKinds, schedule: () => undefined });
    log.append("", text + "\n");
    const lines = Array.from({ length: log.count }, (_, i) => log.line(i)!);
    expect(lines.map((l) => f.outputLine(l.text, l.kind!))).toEqual(whole);
  });

  it("fakes pages, keeps trim lines, refuses search", async () => {
    const f = newFaker(seeded());
    const raw = {
      runOutputPage: async () => ({ page: 0, first: 0, text: "secret 123456\n… 99 bytes trimmed (99 B) …\nmore\n" }),
      runOutputSearch: async () => 3,
    } as unknown as Api;
    const api = publicApi(raw, f);
    const p = await api.runOutputPage(1, "r", "all", 0, "v");
    const lines = p.text.split("\n");
    expect(lines[0]).not.toContain("secret");
    expect(lines[1]).toBe("… 99 bytes trimmed (99 B) …");
    expect(lines).toHaveLength(4);
    await expect(api.runOutputSearch(1, "r", "all", "secret", -1, false, "v")).rejects.toThrow();
  });
});
