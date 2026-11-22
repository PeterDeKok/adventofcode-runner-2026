// Data a run wrote to AOC_OUT as JSON lines, in one of two shapes:
//
//   points: {"x": 3, "y": 17, "series": "queue"}     one per line; series optional
//   frames: {"frame": ["#..", ".#."], "label": "step 3"}   label optional
//
// Lines that do not fit are skipped; a file is the kind its first fitting
// line says.

export interface Points { kind: "points"; series: { name: string; points: [number, number][] }[]; skipped: number }
export interface Frames { kind: "frames"; frames: { label?: string; rows: string[] }[]; skipped: number }

export function parseData(text: string): Points | Frames | null {
  const series = new Map<string, [number, number][]>();
  const frames: { label?: string; rows: string[] }[] = [];
  let kind: "points" | "frames" | null = null;
  let skipped = 0;
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    let o: unknown;
    try { o = JSON.parse(t); } catch { skipped++; continue; }
    if (!o || typeof o !== "object" || Array.isArray(o)) { skipped++; continue; }
    const r = o as Record<string, unknown>;
    if (kind !== "frames" && typeof r.x === "number" && typeof r.y === "number") {
      kind = "points";
      const name = typeof r.series === "string" ? r.series : "";
      if (!series.has(name)) series.set(name, []);
      series.get(name)!.push([r.x, r.y]);
    } else if (kind !== "points" && Array.isArray(r.frame) && r.frame.every((x) => typeof x === "string")) {
      kind = "frames";
      frames.push({ label: typeof r.label === "string" ? r.label : undefined, rows: r.frame as string[] });
    } else {
      skipped++;
    }
  }
  if (kind === "points") return { kind, series: [...series].map(([name, points]) => ({ name, points })), skipped };
  if (kind === "frames") return { kind, frames, skipped };
  return null;
}

/** Nice axis bounds and ticks for a range. */
export function ticks(lo: number, hi: number, n = 5): number[] {
  if (lo === hi) { lo -= 1; hi += 1; }
  const raw = (hi - lo) / n;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
  // From the step at or below lo to the step at or above hi, so the data
  // never runs past the last labelled line.
  const out: number[] = [];
  for (let v = Math.floor(lo / step + 1e-9) * step; ; v += step) {
    out.push(Number(v.toPrecision(12)));
    if (v >= hi - step * 1e-9) break;
  }
  return out;
}
