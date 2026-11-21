import { describe, expect, it } from "vitest";
import type { TeamView } from "./api";
import { ago, benchDays, boardRows, syncLine } from "./teamfmt";

const base: TeamView = {
  configured: true, url: "/x", sync: { state: "ok", synced_at: "2026-12-03T06:00:00Z", attempt_at: "2026-12-03T06:00:00Z" },
  has_data: true, stale: false, year: 2026, days: 4, unlocked: 3, attested: true, syncing: false, interval_ns: 0,
  board: { id: "4242", fetched_at: "2026-12-03T05:00:00Z" },
  members: [
    { handle: "bob", name: "bob", board: "no_id", stars: 0, local_score: 0 },
    { handle: "ada", name: "Ada", aoc_id: 1, board: "on", stars: 3, local_score: 9, day_stars: [2, 1, 0, 0],
      bench: [{ day: 2, commit: "c", at: "", canonical: true, parts: [] }] },
    { handle: "cy", name: "cy", aoc_id: 3, board: "absent", stars: 0, local_score: 0 },
    { handle: "dee", name: "Dee", aoc_id: 4, board: "on", stars: 5, local_score: 1, day_stars: [2, 2, 1, 0],
      bench: [{ day: 1, commit: "c", at: "", canonical: true, parts: [] }, { day: 2, commit: "c", at: "", canonical: true, parts: [] }] },
  ],
  others: [{ aoc_id: 7, name: "(anonymous user #7)", stars: 1, day_stars: [1, 0, 0, 0] }],
};

describe("boardRows", () => {
  it("orders by stars, keeps gaps explicit, and greys locked days", () => {
    const rows = boardRows(base);
    expect(rows.map((r) => r.key)).toEqual(["m:dee", "m:ada", "m:bob", "m:cy", "o:7"]);
    expect(rows[1].cells).toEqual(["2", "1", "0", "locked"]);
    expect(rows[2]).toMatchObject({ stars: null, gap: "no aoc_id in team.toml", cells: ["unknown", "unknown", "unknown", "locked"] });
    expect(rows[3].gap).toBe("not on the leaderboard");
    expect(rows[4].other).toBe(true);
  });
});

describe("syncLine", () => {
  const now = Date.parse("2026-12-03T06:30:00Z");
  it("says how old the data is", () => {
    expect(syncLine(base, now)).toEqual({ text: "synced 30 min ago", cls: "ok" });
    expect(syncLine({ ...base, sync: { ...base.sync, state: "no_access", attempt_at: "2026-12-03T06:29:30Z" }, stale: true }, now))
      .toEqual({ text: "no access (tried just now) · showing data from 30 min ago", cls: "bad" });
    expect(syncLine({ ...base, has_data: false, sync: { state: "offline", attempt_at: "2026-12-01T06:30:00Z" } }, now).text)
      .toBe("unreachable (tried 2 days ago)");
    expect(syncLine({ ...base, sync: {} }, now).text).toBe("not synced yet");
    expect(ago("0001-01-01T00:00:00Z", now)).toBe("never");
  });
});

describe("benchDays", () => {
  it("collects days with results", () => { expect(benchDays(base)).toEqual([1, 2]); });
});
