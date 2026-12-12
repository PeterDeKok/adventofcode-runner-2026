// Test helper (imported only by *.test.* files): a timed bound that says what
// it is when it fails, so a run slowed down by a busy machine reads as such
// and not as a broken feature.
import { expect } from "vitest";

// A perf or heavy test's own timeout: comfortably above the sum of its
// bounds and its fixture build, so a slow run fails on expectFast (or not at
// all), never on vitest's generic 5 s timeout.
export const PERF_TIMEOUT_MS = 60_000;

export function expectFast(ms: number, bound: number, what: string) {
  expect(ms, `performance bound: ${what} took ${ms.toFixed(1)} ms, bound ${bound} ms (wall clock; a busy machine can trip this)`).toBeLessThan(bound);
}
