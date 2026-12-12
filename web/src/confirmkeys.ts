// Who answers a confirm dialog, kept pure so it can be tested. The dialog
// takes the focus when it appears and gives it back when answered; keys
// typed in a text field never answer it (the command bar's input stays
// enabled during a run, so the next command may be half typed when a
// running submit asks).

/** How long after a confirm appears its keys are ignored: a key already
 * on its way (enter at the end of the next command) must not answer it. */
export const CONFIRM_ARM_MS = 500;

/** Whether a confirm open for sinceOpen ms takes its keys. The keys and the
 * buttons' look (dimmed, not clickable until armed) both ask this, so they
 * cannot disagree. */
export function armed(sinceOpen: number): boolean {
  return sinceOpen >= CONFIRM_ARM_MS;
}

/** ms until armed(): when to re-render so the buttons switch to normal. */
export function armIn(sinceOpen: number): number {
  return Math.max(0, CONFIRM_ARM_MS - sinceOpen);
}

export interface ConfirmKeyCtx {
  typing: boolean;    // the key is in a text field
  sinceOpen: number;  // ms since the dialog appeared
  mods?: boolean;     // ctrl/alt/meta held
}

/**
 * yes / no: the key answers. ignore: the dialog's key, too soon after it
 * appeared (swallowed, nothing answered). undefined: not the dialog's (a
 * text field's key, or a key it has no use for).
 */
export function confirmKey(key: string, c: ConfirmKeyCtx): "yes" | "no" | "ignore" | undefined {
  if (c.typing || c.mods) return undefined;
  const answer = key === "y" || key === "Enter" ? "yes" : key === "n" || key === "Escape" ? "no" : undefined;
  // Space would click a focused button; swallow it with the answers while arming.
  if (!answer) return key === " " && !armed(c.sinceOpen) ? "ignore" : undefined;
  return armed(c.sinceOpen) ? answer : "ignore";
}

/** Where the focus goes back after a dialog: where it was, when that is
 * still in the page (not the body); else the command bar's input when the
 * bar is open; else nowhere. */
export function restoreTarget<T>(saved: T | null, savedUsable: boolean, bar: T | null): T | null {
  if (saved !== null && savedUsable) return saved;
  return bar;
}
