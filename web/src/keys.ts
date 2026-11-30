// Normal-mode key handling, kept pure so it can be tested.

export type Action =
  | { kind: "day"; delta: number }
  | { kind: "goto"; day: number }
  | { kind: "part" } | { kind: "run" } | { kind: "samples" } | { kind: "submit" }
  | { kind: "confirm" } | { kind: "select"; delta: number } | { kind: "details" }
  | { kind: "help" } | { kind: "command" } | { kind: "escape" } | { kind: "view" } | { kind: "solution" } | { kind: "year"; delta: number } | { kind: "bench"; force?: boolean } | { kind: "new" } | { kind: "overview" } | { kind: "watch" } | { kind: "upcoming" } | { kind: "skipcode" } | { kind: "commit" } | { kind: "inputs" } | { kind: "gonext" } | { kind: "tab"; delta: number } | { kind: "newest" };

/** Pending "g" prefix: digits typed after it. */
export interface KeyState { pending: string | null }

/**
 * Maps a key to an action. `g` starts a jump: one digit jumps after a short
 * pause or a second digit; `max` is the number of days.
 */
export function handleKey(st: KeyState, key: string, max: number): { st: KeyState; action?: Action; wait?: boolean } {
  if (st.pending !== null) {
    if (/^[0-9]$/.test(key)) {
      const digits = st.pending + key;
      const n = Number(digits);
      if (digits.length === 2 || n * 10 > max) {
        return { st: { pending: null }, action: n >= 1 && n <= max ? { kind: "goto", day: n } : undefined };
      }
      return { st: { pending: digits }, wait: true };
    }
    // g n: the next day with a part open (solvestrip.ts nextOpenDay).
    if (key === "n" && st.pending === "") return { st: { pending: null }, action: { kind: "gonext" } };
    if (key === "Enter" && st.pending !== "") {
      const n = Number(st.pending);
      return { st: { pending: null }, action: n >= 1 && n <= max ? { kind: "goto", day: n } : undefined };
    }
    return { st: { pending: null } };
  }
  const map: Record<string, Action> = {
    h: { kind: "day", delta: -1 }, l: { kind: "day", delta: 1 },
    ArrowLeft: { kind: "day", delta: -1 }, ArrowRight: { kind: "day", delta: 1 },
    p: { kind: "part" }, r: { kind: "run" }, t: { kind: "samples" }, s: { kind: "submit" },
    c: { kind: "confirm" }, j: { kind: "select", delta: 1 }, k: { kind: "select", delta: -1 },
    Enter: { kind: "details" }, "?": { kind: "help" }, ":": { kind: "command" }, Escape: { kind: "escape" },
    v: { kind: "view" }, S: { kind: "solution" }, b: { kind: "bench" }, n: { kind: "new" }, o: { kind: "overview" }, w: { kind: "watch" }, G: { kind: "upcoming" },
    // X: skip the announced code creation (x cancels a running command).
    X: { kind: "skipcode" },
    // C: commit the part (c confirms a sample).
    C: { kind: "commit" },
    // i: the input drawer, on your input.
    i: { kind: "inputs" },
    // B: benchmark even if this code was measured (b reuses the result).
    B: { kind: "bench", force: true },
    "[": { kind: "year", delta: -1 }, "]": { kind: "year", delta: 1 },
    // f / F: the day view's next / previous tab (daytabs.ts).
    f: { kind: "tab", delta: 1 }, F: { kind: "tab", delta: -1 },
    // K: the newest run (k steps up one).
    K: { kind: "newest" },
  };
  if (key === "g") return { st: { pending: "" }, wait: true };
  return { st, action: map[key] };
}

/** Resolves a pending single digit after the pause. */
export function flushPending(st: KeyState, max: number): Action | undefined {
  if (!st.pending) return undefined;
  const n = Number(st.pending);
  return n >= 1 && n <= max ? { kind: "goto", day: n } : undefined;
}
