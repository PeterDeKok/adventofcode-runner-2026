// Notes on a recording as a whole: where it stopped at its cap, and what
// pruning left out of an older one. (The text views draw all of a
// recording a screen at a time: outviewer.tsx.)
import type { Chunk } from "./api";
import type { PageIndex } from "./outview";

/** UTF-8 length of what was recorded (the recorder's cap counts bytes). */
export function recordedBytes(chunks: Chunk[]): number {
  let n = 0;
  for (const c of chunks) {
    if (c.stream === "trim") continue; // the note, not output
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

/** The note for a recording that reached recorded bytes and stopped at its cap: where, in whole MiB. */
export function capNote(recorded: number): string {
  const mib = Math.max(1, Math.round(recorded / (1 << 20)));
  return `recording stopped at ${mib} MiB (output_cap in Settings, or aoc run -output-cap)`;
}

/** The cut note from the chunks ("" when the recording did not stop at its cap). */
export function cutNote(chunks: Chunk[]): string {
  return chunks.some((c) => c.stream === "cut") ? capNote(recordedBytes(chunks)) : "";
}

/** The notes from a view's index: the cut, and what pruning left out. */
export function indexNotes(idx: PageIndex): string[] {
  const out: string[] = [];
  if (idx.cut) out.push(capNote(idx.recorded + (idx.trimmed ?? 0)));
  if (idx.trimmed) out.push(`an older run: the middle ${mibs(idx.trimmed)} left out (the newest 50 recordings of a year and each part's latest and latest correct run stay whole)`);
  return out;
}

const mibs = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MiB` : `${Math.max(1, Math.round(n / 1024))} KiB`);
