// The header's year line, rendered without a DOM (node environment): the
// "N not current" link must not depend on there being runtimes, since it
// matters most when no part has a current time and the times are gone.
import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import type { BoxStats, State, YearOverview } from "./api";
import { Header } from "./top";

const state = {
  year: 2026, now: "2026-12-12T00:00:00Z", mode: "live", auto_fetch: false, gateway: "",
  stars: 14, days: [], years: [], default_year: 2026,
  ready: { cookie: "stored", store: "file", contact: true, contract: "", repo: "", executors: { go: true }, runs: "native" },
} as unknown as State;

const all: BoxStats = { n: 2, min: 1e6, q1: 1e6, median: 2e6, q3: 3e6, max: 3e6, total: 4e6 };

function overview(o: Partial<YearOverview>): YearOverview {
  return {
    year: 2026, days: 12, stars: 14, stars_max: 24, times: [], untimed: [], benchmarked: 0,
    part1: null, part2: null, all: null, slowest: null, solves: [], commits: null, uncommitted: 0,
    langs: [], runs: [], ...o,
  };
}

function header(ov: YearOverview | null, tab: "mine" | "team" = "mine"): string {
  const noop = () => {};
  return renderToStaticMarkup(
    <Header state={state} tab={tab} onTab={noop} onCommand={noop} overview={ov} overviewOpen={false} onOverview={noop} onStale={noop} />,
  );
}

describe("the header's not-current link", () => {
  it("shows after the stars when no part has a current time", () => {
    const h = header(overview({ all: null, stale: 0, not_current: 14 }));
    expect(h).toContain("★ 14/24");
    expect(h).toContain("14 not current");
    expect(h).not.toContain("median");
  });
  it("shows after the runtimes when there are any", () => {
    const h = header(overview({ all, stale: 1, not_current: 3 }));
    expect(h).toContain("3 not current");
    expect(h.indexOf("3 not current")).toBeGreaterThan(h.indexOf("median"));
    expect(h.match(/not current/g)).toHaveLength(1);
  });
  it("is absent when every solved part is current", () => {
    expect(header(overview({ all, not_current: 0 }))).not.toContain("not current");
    expect(header(overview({ all: null, not_current: 0 }))).not.toContain("not current");
    expect(header(null)).not.toContain("not current");
  });
  it("is absent on the Team tab", () => {
    expect(header(overview({ all: null, not_current: 14 }), "team")).not.toContain("not current");
    expect(header(overview({ all, not_current: 14 }), "team")).not.toContain("not current");
  });
});
