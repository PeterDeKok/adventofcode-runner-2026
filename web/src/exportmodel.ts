// Exporting a canvas view (the replay screen, a drawing) as a PNG or a
// short video: the pure parts, so they can be tested. What is drawn (its
// inked cells), how big and where (a layout), the caption, the file name,
// the choices kept in the browser, and how a recording is paced.
// exportdraw.ts draws with these; exportdialog.tsx asks.
import type { Faker } from "./publicmode";
import { gridMasker } from "./publicmode";
import { frameGrid, type TextGrid } from "./textgrid";
import type { FrameModel } from "./framemodel";
import type { Size } from "./viewport";

// ---- the choices, kept per browser ----

export type What = "frame" | "video";
export type FrameMode = "fit" | "hd";
export type Length = "short" | "own";
export interface ExportSettings { what: What; frame: FrameMode; length: Length; caption: boolean }

export const DEFAULT_SETTINGS: ExportSettings = { what: "frame", frame: "fit", length: "short", caption: true };
export const SETTINGS_KEY = "aoc.export";

/** Settings from what was stored (anything unknown or broken: the default for that choice). */
export function parseSettings(raw: string | null | undefined): ExportSettings {
  let v: Record<string, unknown> = {};
  try { const p = raw ? JSON.parse(raw) : null; if (p && typeof p === "object") v = p; } catch { /* the defaults */ }
  return {
    what: v.what === "video" ? "video" : "frame",
    frame: v.frame === "hd" ? "hd" : "fit",
    length: v.length === "own" ? "own" : "short",
    caption: typeof v.caption === "boolean" ? v.caption : true,
  };
}

export function loadSettings(storage: Pick<Storage, "getItem"> | undefined): ExportSettings {
  try { return parseSettings(storage?.getItem(SETTINGS_KEY)); } catch { return { ...DEFAULT_SETTINGS }; }
}

export function saveSettings(storage: Pick<Storage, "setItem"> | undefined, s: ExportSettings): void {
  try { storage?.setItem(SETTINGS_KEY, JSON.stringify(s)); } catch { /* this tab remembers */ }
}

// ---- what is drawn ----

/** Cells c0..c1, r0..r1 (ends exclusive). */
export interface Rect { c0: number; r0: number; c1: number; r1: number }

/**
 * The cells that draw something: rows 0..h, each len(r) cells long, a cell
 * inked when ink(r, c). null: nothing is drawn. A row's ends are scanned
 * inwards, so a blank row costs its length once and a full one two cells.
 */
export function inkBounds(h: number, len: (r: number) => number, ink: (r: number, c: number) => boolean): Rect | null {
  let c0 = Infinity, c1 = -Infinity, r0 = -1, r1 = -1;
  for (let r = 0; r < h; r++) {
    const n = len(r);
    let a = 0;
    while (a < n && !ink(r, a)) a++;
    if (a === n) continue;
    let b = n - 1;
    while (b > a && !ink(r, b)) b--;
    if (r0 < 0) r0 = r;
    r1 = r + 1;
    c0 = Math.min(c0, a);
    c1 = Math.max(c1, b + 1);
  }
  return r0 < 0 ? null : { c0, r0, c1, r1 };
}

/** Both rects' cells (null: none). */
export function unionRect(a: Rect | null, b: Rect | null): Rect | null {
  if (!a) return b;
  if (!b) return a;
  return { c0: Math.min(a.c0, b.c0), r0: Math.min(a.r0, b.r0), c1: Math.max(a.c1, b.c1), r1: Math.max(a.r1, b.r1) };
}

/** A text grid's inked cells: a character other than a space, or a background colour, or an underline. */
export function gridBounds(g: TextGrid): Rect | null {
  return inkBounds(g.rows, (r) => g.line(r)?.length ?? 0, (r, c) => {
    const l = g.line(r)!;
    const cp = l.cp(c);
    if (cp !== 32 && cp !== 0 && cp !== 0xa0 && cp !== 9) return true;
    const st = l.style(c);
    return !!(st && (st.bg || st.underline));
  });
}

/** A crop as a size in cells (an empty crop: one cell, so there is always something to lay out). */
export function rectSize(r: Rect | null): Size {
  return r ? { w: Math.max(1, r.c1 - r.c0), h: Math.max(1, r.r1 - r.r0) } : { w: 1, h: 1 };
}

// ---- how big, and where ----

/** Fit to content: at least this wide... */
export const FIT_MIN_W = 1200;
/** ...and the whole image at most this on either side (a video: VIDEO_CAP). */
export const FIT_CAP = 4096;
/** A video's side at most: encoding bigger frames in real time stutters. */
export const VIDEO_CAP = 1920;
export const HD: Size = { w: 1920, h: 1080 };

/**
 * The scale for content of extent e (pixels at 1:1): the smallest whole
 * number that makes it at least minW wide, kept within max on both sides;
 * content already bigger than max at 1:1 is shrunk to fit (fractional).
 */
export function wholeScale(e: Size, minW: number, max: number): number {
  if (e.w <= 0 || e.h <= 0) return 1;
  const most = Math.min(max / e.w, max / e.h);
  if (most < 1) return most;
  return Math.max(1, Math.min(Math.ceil(minW / e.w), Math.floor(most)));
}

/** 1920×1080: as large as fits, a whole number when that is at least 1 (crisp cells), else fractional. */
export function hdScale(e: Size, box: Size): number {
  if (e.w <= 0 || e.h <= 0) return 1;
  const s = Math.min(box.w / e.w, box.h / e.h);
  return s >= 1 ? Math.floor(s) : s;
}

/**
 * Where everything goes in the exported image: its size, the content's
 * scale and box (top left x, y; size cw × ch, whole pixels), and the
 * caption's line (left x, middle y, font size, the width it may take).
 */
export interface Layout {
  w: number; h: number;
  scale: number; x: number; y: number; cw: number; ch: number;
  caption: { x: number; y: number; size: number; maxW: number } | null;
}

const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
const even = (n: number) => n + (n % 2);

/**
 * The layout for content of extent e (the crop at 1:1). fit: the content
 * scaled by a whole number to at least FIT_MIN_W wide, a margin around it
 * and the caption in the bottom one; hd: 1920×1080 with the content
 * centred in what the margins and the caption leave. evenSize: both sides
 * even (H.264 wants that), the extra pixel background.
 */
export function layout(e: Size, mode: FrameMode, o: { caption: boolean; cap?: number; evenSize?: boolean }): Layout {
  if (mode === "hd") {
    const m = 48, size = 24;
    const bottom = o.caption ? Math.round(size * 2.6) : m;
    const box = { w: HD.w - 2 * m, h: HD.h - m - bottom };
    const scale = hdScale(e, box);
    const cw = Math.max(1, Math.round(e.w * scale)), ch = Math.max(1, Math.round(e.h * scale));
    return {
      w: HD.w, h: HD.h, scale, cw, ch,
      x: Math.round((HD.w - cw) / 2), y: Math.round(m + (box.h - ch) / 2),
      caption: o.caption ? { x: m, y: Math.round(HD.h - bottom / 2), size, maxW: HD.w - 2 * m } : null,
    };
  }
  const cap = o.cap ?? FIT_CAP;
  // Room for the largest margins and caption, so the whole stays within cap.
  const scale = wholeScale(e, FIT_MIN_W, cap - 2 * 80 - 100);
  const cw = Math.max(1, Math.round(e.w * scale)), ch = Math.max(1, Math.round(e.h * scale));
  const m = clamp(Math.round(Math.max(cw, ch) * 0.04), 16, 80);
  const size = clamp(Math.round(cw / 64), 14, 36);
  const bottom = o.caption ? Math.max(m, Math.round(size * 2.6)) : m;
  let w = cw + 2 * m, h = m + ch + bottom;
  if (o.evenSize) { w = even(w); h = even(h); }
  return {
    w, h, scale, cw, ch, x: m, y: m,
    caption: o.caption ? { x: m, y: Math.round(m + ch + bottom / 2), size, maxW: w - 2 * m } : null,
  };
}

// ---- words ----

/** What the view knows about what it shows: the run's year, day and part; a drawing's file name. */
export interface ExportCtx { year?: number; day?: number; part?: number; name?: string }

/** The caption: "2026 · day 1 · p1 · replay · frame 12/40" (whatever is known). */
export function captionText(ctx: ExportCtx, where: string): string {
  const parts: string[] = [];
  if (ctx.year) parts.push(String(ctx.year));
  if (ctx.day) parts.push(`day ${ctx.day}`);
  if (ctx.part) parts.push(`p${ctx.part}`);
  parts.push(ctx.name ?? "replay");
  if (where) parts.push(where);
  return parts.join(" · ");
}

/** A name as a file name part: lower case letters, digits and dashes, its extension dropped. */
export function slug(s: string): string {
  return s.replace(/\.[a-z0-9]+$/i, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48);
}

/**
 * The file name: aoc-2026-d01-p1-frame-12.png, aoc-2026-d01-p1-replay.webm;
 * a drawing by its name (aoc-2026-d01-p1-grid-frame-3.png, …-grid.webm).
 * tag: the frame's ("frame-12"), for a still; omitted for a video.
 */
export function exportFilename(ctx: ExportCtx, ext: string, tag?: string): string {
  const parts = ["aoc"];
  if (ctx.year) parts.push(String(ctx.year));
  if (ctx.day) parts.push(`d${String(ctx.day).padStart(2, "0")}`);
  if (ctx.part) parts.push(`p${ctx.part}`);
  const what = ctx.name ? slug(ctx.name) : "";
  if (what) parts.push(what);
  if (tag) parts.push(tag);
  else if (!what) parts.push("replay");
  return `${parts.join("-")}.${ext}`;
}

// ---- video ----

/** About this long, unless the recording is already shorter at its own pace. */
export const SHORT_MS = 10_000;
/** The last frame stays this long at the end of a video. */
export const HOLD_MS = 1_000;
export const VIDEO_FPS = 30;

/**
 * The "~10 s" video's speed curve, over video time (ms): its own pace for
 * start, ramping up to the top speed over up, the top speed for whatever
 * the target leaves, ramping down to its own pace over down, its own pace
 * for end; then HOLD_MS on the last frame. The ramps are exponential in
 * speed (log speed linear in video time), so acceleration across orders of
 * magnitude reads evenly. The top speed is solved so the whole is about
 * SHORT_MS. Tune here.
 */
export const CURVE = { startMs: 1_500, upMs: 1_500, downMs: 1_000, endMs: 1_000 } as const;

/**
 * How a video is paced: ms, its length before the hold; top, the speed in
 * the middle (1: its own pace throughout); own(v), the time at its own pace
 * shown at video time v (ascending, clamped to the recording's length);
 * speed(v), how much faster than its own pace it plays at v.
 */
export interface VideoPace {
  ms: number;
  top: number;
  own(v: number): number;
  speed(v: number): number;
}

/** expm1(x) / x: own time a ramp covers per ms of video, at log speed x (1 at x = 0). */
const grow = (x: number) => (Math.abs(x) < 1e-12 ? 1 : Math.expm1(x) / x);

/**
 * The pace for a recording totalMs long at its own pace. own: its own pace
 * throughout. short: the CURVE, its top speed solved so the video is about
 * target; a recording that fits in target at its own pace plays at it
 * throughout (the curve with top 1). Should the curve's fixed parts not fit
 * in target, they shrink in proportion and there is no middle.
 */
export function videoPace(totalMs: number, length: Length, target = SHORT_MS): VideoPace {
  const T = Math.max(0, totalMs || 0);
  if (length === "own" || !(T > target)) {
    return { ms: T, top: 1, own: (v) => Math.max(0, Math.min(T, v)), speed: () => 1 };
  }
  const fixed = CURVE.startMs + CURVE.upMs + CURVE.downMs + CURVE.endMs;
  const k = fixed > target ? target / fixed : 1;
  const A = CURVE.startMs * k, U = CURVE.upMs * k, D = CURVE.downMs * k, E = CURVE.endMs * k;
  const M = Math.max(0, target - fixed * k);
  // Own time covered at log top speed x: the flats, the ramps, the middle. Ascending in x.
  const covered = (x: number) => A + E + (U + D) * grow(x) + M * Math.exp(x);
  let lo = 0, hi = 1;
  while (covered(hi) < T) { lo = hi; hi *= 2; }
  for (let i = 0; i < 200 && hi - lo > 1e-13 * hi; i++) {
    const mid = (lo + hi) / 2;
    if (covered(mid) < T) lo = mid; else hi = mid;
  }
  const x = (lo + hi) / 2, S = Math.exp(x);
  const v1 = A, v2 = v1 + U, v3 = v2 + M, v4 = v3 + D, V = v4 + E;
  const t2 = A + U * grow(x), t3 = t2 + M * S;
  const own = (v: number): number => {
    if (v <= 0) return 0;
    if (v >= V) return T;
    let t: number;
    if (v < v1) t = v;
    else if (v < v2) { const u = (v - v1) / U; t = A + U * u * grow(x * u); }
    else if (v < v3) t = t2 + (v - v2) * S;
    else if (v < v4) { const w = (v - v3) / D; t = t3 + D * S * w * grow(-x * w); }
    else t = t3 + D * S * grow(-x) + (v - v4);
    return Math.min(T, t);
  };
  const speed = (v: number): number => {
    if (v < v1 || v >= v4) return 1;
    if (v < v2) return Math.exp((x * (v - v1)) / U);
    if (v < v3) return S;
    return Math.exp(x * (1 - (v - v3) / D));
  };
  return { ms: V, top: S, own, speed };
}

/** A speed for the caption: "×1" at its own pace, "×2.5" below 10, "×240" from there. */
export function speedText(s: number): string {
  if (!(s >= 1.05)) return "×1";
  if (s < 9.95) return `×${s.toFixed(1)}`;
  return `×${Math.round(s)}`;
}

/**
 * The step shown at time t (own pace): the last whose time is at or
 * before t. times: ascending, the first 0.
 */
export function stepAt(times: readonly number[], t: number): number {
  let lo = 0, hi = times.length - 1, k = 0;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (times[mid] <= t) { k = mid; lo = mid + 1; } else hi = mid - 1;
  }
  return k;
}

/** A recording's own length in ms: its steps, the last one shown for one step's time. */
export function ownMs(times: readonly number[], last: number): number {
  return (times.length ? times[times.length - 1] : 0) + last;
}

/** A video's length in ms: the paced recording, then the hold. */
export function videoMs(pace: VideoPace): number {
  return pace.ms + HOLD_MS;
}

/** The steps a paced video shows, sampled fps times a second over ms: each once, in order. */
export function sampledSteps(times: readonly number[], pace: VideoPace, ms: number, fps = VIDEO_FPS): number[] {
  const out: number[] = [];
  const n = Math.ceil((ms / 1000) * fps);
  for (let i = 0; i <= n; i++) {
    const k = stepAt(times, pace.own((i * 1000) / fps));
    if (out.length === 0 || out[out.length - 1] !== k) out.push(k);
  }
  return out;
}

/**
 * A replay's steps at its own pace: from the start, where step() goes and
 * when (ms). next: replay.ts step for this recording and pace. The first
 * step is the first position step() reaches (the screen before it is
 * blank), at 0. last: how long the final step would show (its pace's step).
 */
export function replaySchedule(n: number, next: (pos: number) => { pos: number; wait: number } | null): { pos: number[]; times: number[]; last: number } {
  const pos: number[] = [], times: number[] = [];
  let p = 0, t = 0, last = 0;
  for (let s = next(p); s; s = next(p)) {
    if (pos.length > 0) t += s.wait;
    last = s.wait;
    p = s.pos;
    pos.push(p);
    times.push(t);
    if (p >= n) break;
  }
  return { pos, times, last };
}

/** The recording format: MP4 where the browser records it (recent Chrome), else WebM (VP9, else VP8). */
export function pickMime(supported: (type: string) => boolean): { mime: string; ext: "mp4" | "webm" } | null {
  for (const mime of ["video/mp4;codecs=avc1", "video/mp4"]) if (supported(mime)) return { mime, ext: "mp4" };
  for (const mime of ["video/webm;codecs=vp9", "video/webm;codecs=vp8", "video/webm"]) if (supported(mime)) return { mime, ext: "webm" };
  return null;
}

/** "recording 4/10 s". */
export function progressText(doneMs: number, totalMs: number): string {
  const s = (ms: number) => String(Math.round(ms / 1000));
  return `recording ${s(Math.min(doneMs, totalMs))}/${s(totalMs)} s`;
}

// ---- public mode ----

/**
 * Why a view cannot be exported, or null: the pixel and heat views are
 * covered in public mode (they cannot be faked), so there is nothing shown
 * to export. Text (the replay, a drawing's text view) is faked and exports
 * as shown.
 */
export function exportBlocked(pub: boolean, view: "text" | "pixels" | "heat"): string | null {
  return pub && view !== "text" ? "hidden in public mode: turn it off to export this drawing" : null;
}

/**
 * A drawing's text frames as the player shows them: through the public
 * mode masker when it is on (one masker for the whole export, as the
 * player keeps one), so a video carries the same fakes as the screen.
 */
export function drawingGrids(model: FrameModel, pub: Faker | null): (i: number) => TextGrid {
  const mask = pub ? gridMasker(pub) : null;
  return (i) => { const g = frameGrid(model.frame(i)); return mask ? mask(g) : g; };
}
