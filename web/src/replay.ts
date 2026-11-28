// Replay pacing, kept pure so it can be tested: where playback goes next
// and how long it waits.

/** Real time (the recording's own gaps, times a speed) or N frames a second. */
export type Pace = { kind: "time"; speed: number } | { kind: "fps"; fps: number };

export const paces: { value: string; label: string; pace: Pace }[] = [
  ...[2, 5, 10, 30].map((fps) => ({ value: `f${fps}`, label: `${fps} frames/s`, pace: { kind: "fps", fps } as Pace })),
  ...[0.25, 0.5, 1, 2, 4, 8].map((speed) => ({ value: `t${speed}`, label: `real time ${speed}×`, pace: { kind: "time", speed } as Pace })),
];

/**
 * The default pace: frames a second when the output has frames (a redrawn
 * grid's writes are often nanoseconds apart, so real time plays it in an
 * instant), else real time.
 */
export function defaultPace(frames: number): Pace {
  return frames > 1 ? { kind: "fps", fps: 10 } : { kind: "time", speed: 1 };
}

/**
 * The next step of playback from pos (writes applied): the position to go
 * to and the wait before it, or null at the end. Real time waits the
 * recorded gap (at most 1 s, so long pauses are shortened); frames a second
 * go to the next frame's first write (which shows the frame before it
 * complete), or the end.
 */
export function step(at: number[], frames: number[], pos: number, pace: Pace): { pos: number; wait: number } | null {
  if (pos >= at.length) return null;
  if (pace.kind === "fps" && frames.length > 0) {
    return { pos: frames.find((i) => i > pos) ?? at.length, wait: 1000 / pace.fps };
  }
  const speed = pace.kind === "time" ? pace.speed : 1;
  const prev = pos > 0 ? at[pos - 1] : at[0];
  return { pos: pos + 1, wait: Math.min(1000, Math.max(0, (at[pos] - prev) / 1e6)) / speed };
}

/** pos within a (possibly just shortened) list of n writes. */
export function clampPos(pos: number, n: number): number {
  return Math.max(0, Math.min(pos, n));
}

// A frame starts where the cursor goes home, the screen is cleared, or the
// cursor is saved (before moving up to redraw, as a grid helper does).
export const frameStart = /\x1b\[(?:H|1;1H|2J|s|1;1f)|\x1bc|\x1b7/;
const frameStarts = new RegExp(frameStart.source, "g");
const onlyStarts = new RegExp(`^(?:${frameStart.source})*$`);

/**
 * Splits writes at every frame start, so each frame is its own step: output
 * is buffered, and one write often carries many frames (a run's few writes
 * showed as "2 frames"). The pieces keep their write's time. Starts right
 * after one another (home, then clear) begin one frame, not several.
 */
export function splitFrames<T extends { at_ns: number; data: string }>(writes: T[]): T[] {
  const out: T[] = [];
  for (const w of writes) {
    let from = 0;
    for (const m of w.data.matchAll(frameStarts)) {
      const i = m.index ?? 0;
      if (i === from || onlyStarts.test(w.data.slice(from, i))) continue; // still the same frame's start
      out.push({ ...w, data: w.data.slice(from, i) });
      from = i;
    }
    out.push(from === 0 ? w : { ...w, data: w.data.slice(from) });
  }
  return out;
}

/** The steps that begin a frame. */
export function frameIndexes(writes: { data: string }[]): number[] {
  return writes.map((w, i) => (frameStart.test(w.data) ? i : -1)).filter((i) => i >= 0);
}

const escapes = /\x1b\[[0-9;?]*[ -\/]*[@-~]|\x1b[78c=>]|\x1b\][^\x07]*\x07/g;

/**
 * The replay terminal's size: big enough for the largest frame (lines from
 * one frame start to the next) and the widest line, so a grid taller than
 * the default window still redraws in place instead of scrolling over
 * itself. At least the default (160×60), at most 1000×1000.
 */
export function termSize(steps: { data: string }[], frames: number[]): { cols: number; rows: number } {
  let cols = 160, rows = 60;
  if (frames.length === 0) return { cols, rows };
  for (let f = 0; f < frames.length; f++) {
    const text = steps.slice(frames[f], frames[f + 1] ?? steps.length).map((s) => s.data).join("").replace(escapes, "");
    const lines = text.split("\n");
    rows = Math.max(rows, lines.length + 1);
    for (const l of lines) cols = Math.max(cols, l.replace(/\r/g, "").length);
  }
  return { cols: Math.min(cols, 1000), rows: Math.min(rows, 1000) };
}

/**
 * The frame the screen shows at pos (writes applied): 1-based, 0 before the
 * first frame starts. A frame is complete once the next one is about to
 * start (pos at a frame's first write) or the output has ended; in between,
 * it is still being drawn. null: no frames.
 */
export function frameAt(frames: number[], pos: number, n: number): { frame: number; of: number; drawing: boolean } | null {
  if (frames.length === 0) return null;
  const frame = frames.filter((i) => i < pos).length;
  const drawing = frame > 0 && pos < n && !frames.includes(pos);
  return { frame, of: frames.length, drawing };
}

/**
 * The scale that fits a screen of natural size w×h into a box maxW wide and
 * maxH tall, never enlarging it.
 */
export function fitScale(w: number, h: number, maxW: number, maxH: number): number {
  if (w <= 0 || h <= 0 || maxW <= 0 || maxH <= 0) return 1;
  return Math.min(1, maxW / w, maxH / h);
}
