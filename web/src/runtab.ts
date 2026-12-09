// A run's details tabs (RunOutput in output.tsx): output, stdout, stderr,
// then one per file the run wrote to AOC_OUT, named without its extension
// (handoff item 11, topic 4); logs and replay after those when there is
// something for them. The tab you picked stays picked while j / k step to
// other runs, and comes back on a run that has it. A profile run's
// profile tab comes before all of them, and is where it opens.

/** A tab: "output", "stdout", "stderr", "logs", "replay", "profile", "file:" + a file's name, or FIRST_TAB. */
export type Tab = string;

export const STREAM_TABS: Tab[] = ["output", "stdout", "stderr"];

/** Not picked yet: the run's first tab (a profile run's profile tab, else its output). */
export const FIRST_TAB: Tab = "first";

export const fileTab = (name: string): Tab => `file:${name}`;
export const tabFile = (t: Tab): string | null => (t.startsWith("file:") ? t.slice(5) : null);

/**
 * The file tabs' labels: the name without its extension ("plate.jsonl" →
 * "plate"); where two files would get the same label, both keep theirs.
 */
export function fileLabels(names: string[]): { name: string; label: string }[] {
  const base = (n: string) => n.replace(/\.[^./]+$/, "");
  const count = new Map<string, number>();
  for (const n of names) count.set(base(n), (count.get(base(n)) ?? 0) + 1);
  return names.map((n) => ({ name: n, label: (count.get(base(n)) ?? 0) > 1 ? n : base(n) }));
}

/** The tab to show: the one picked when this run has it, else its first (profile, else output). */
export function shownTab(wanted: Tab, available: Tab[]): Tab {
  return available.includes(wanted) ? wanted : available[0] ?? "output";
}

/** How a file tab shows its file, by its name. */
export function fileView(name: string): "data" | "image" | "page" | "text" | "none" {
  if (/\.(jsonl|ndjson)$/i.test(name)) return "data";
  if (/\.(png|jpe?g|gif|webp|svg|avif|bmp)$/i.test(name)) return "image";
  if (/\.html?$/i.test(name)) return "page";
  if (/\.(txt|log|csv|tsv|json|md|out|dot|ya?ml|toml|xml)$/i.test(name) || !/\.[^./]+$/.test(name)) return "text";
  return "none";
}

/**
 * The hint over an open run when newer runs arrived above it: how many, the
 * newest, and the keys (K jumps to it, k steps up one). null: it is the newest.
 */
export function newerHint(runs: { id: string; seq: number; label: string; verdict: string }[], openId: string | null): string | null {
  if (openId === null) return null;
  const i = runs.findIndex((r) => r.id === openId);
  if (i <= 0) return null;
  const n = runs[0];
  return `▲ ${i} newer run${i === 1 ? "" : "s"}: #${n.seq} · ${n.label} · ${n.verdict.replace("_", " ")}`;
}

/** The height a drawing may take: the window minus what sticks above it, with room left to scroll. */
export function drawSpace(windowH: number, sticky: number, margin = 120): number {
  return Math.max(200, Math.round(windowH - sticky - margin));
}
