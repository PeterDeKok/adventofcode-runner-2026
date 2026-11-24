// How much of a recording the text views draw. A run's recording holds up
// to 64 MiB (profile output_cap); the output, stdout, stderr and logs views
// render text as spans and rows, which a browser tab cannot do for that
// much. They show the end of it (the answer and the last log lines are
// there), as much as the old 4 MiB cap ever held, so they cost what they
// always did; the replay steps through all of it.
import type { Chunk } from "./api";

/** The most a text view draws, in characters (the old recording cap). */
export const shownMax = 4 << 20;

/** The end of text, at most max characters, from a line start ("hidden": characters left out). */
export function tail(text: string, max = shownMax): { text: string; hidden: number } {
  if (text.length <= max) return { text, hidden: 0 };
  let start = text.length - max;
  const nl = text.indexOf("\n", start);
  if (nl >= 0 && nl < text.length - 1) start = nl + 1;
  return { text: text.slice(start), hidden: start };
}

/** UTF-8 length of what was recorded (the recorder's cap counts bytes). */
export function recordedBytes(chunks: Chunk[]): number {
  let n = 0;
  for (const c of chunks) {
    const s = c.data;
    for (let i = 0; i < s.length; i++) {
      const u = s.charCodeAt(i);
      if (u < 0x80) n += 1;
      else if (u < 0x800) n += 2;
      else if (u >= 0xd800 && u <= 0xdbff) { n += 4; i++; } // a surrogate pair
      else n += 3;
    }
  }
  return n;
}

/** The note for a recording that hit its cap: where it stopped, in whole MiB. */
export function cutNote(chunks: Chunk[]): string {
  if (!chunks.some((c) => c.stream === "cut")) return "";
  const mib = Math.max(1, Math.round(recordedBytes(chunks) / (1 << 20)));
  return `recording stopped at ${mib} MiB (output_cap in Settings, or aoc run -output-cap)`;
}

/** The note for a view that draws only the end of its text. */
export function hiddenNote(hidden: number): string {
  if (hidden <= 0) return "";
  return `showing the last ${shownMax >> 20} MiB; ${(hidden / (1 << 20)).toFixed(1)} MiB before it are left out here ([replay] has everything)`;
}
