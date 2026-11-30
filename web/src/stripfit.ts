// How the solve strip fits its width (36): by measurement, never by a
// breakpoint guess. The strip is laid out at each level in turn, before
// paint, and keeps the lowest one where nothing is clipped. Same width and
// content, same level.

/**
 * The strip's fit levels, each including the ones before it:
 * 0 the full wording; 1 the short wording; 2 wrong answers folded into
 * "n wrong ▾"; 3 the button group on its own line (the last resort: text
 * wraps there, so nothing is clipped).
 */
export const FIT_LEVELS = ["full", "short", "fold", "wrap"] as const;
export type FitLevel = 0 | 1 | 2 | 3;

/** The lowest level that fits; fits is asked in order and not past the first yes. The last level always fits. */
export function fitLevel(fits: (level: FitLevel) => boolean): FitLevel {
  for (let l = 0; l < FIT_LEVELS.length - 1; l++) if (fits(l as FitLevel)) return l as FitLevel;
  return (FIT_LEVELS.length - 1) as FitLevel;
}

/** A laid-out box: its content width and the width it shows. */
export interface Box { scroll: number; client: number }

/** Whether any box clips its content (scrollWidth past clientWidth). */
export function clipped(boxes: Box[]): boolean {
  return boxes.some((b) => b.scroll > b.client);
}
