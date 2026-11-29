// The run list's selection (the j/k cursor) and its open details, kept by
// run id, so a run that arrives above (watch adds them all the time, often
// two per save) does not move them to another run. Pure, so it can be tested.
import { limitFor } from "./watchfold";

/**
 * The selection as kept in state. id: the run it is on; null until one is
 * picked, and then it stays on the newest run (index 0 after a day loads or a
 * command ran). index: where it was last seen, for when the run is gone.
 */
export interface RunSel { id: string | null; index: number }

/** The selection after a day load or a command: the newest run, following the top. */
export const TOP: RunSel = { id: null, index: 0 };

/** The selection in a given run list: what the table shows and what state should become. */
export interface Resolved {
  /** The row the cursor is on (0 in an empty list). */
  index: number;
  /** The run id to keep; null while it follows the top. */
  id: string | null;
  /** The selected row's run id, to mark it; null in an empty list. */
  row: string | null;
  /** Whether its details are open. */
  open: boolean;
  /** The page limit, grown so the selected run stays shown. */
  limit: number;
}

/**
 * Where the selection is in runs (newest first). A kept run is followed to
 * wherever it is now, and the page grows to keep it shown, as j does. A run
 * that is gone (deleted) closes its details, rather than opening another run
 * in its place, and the cursor stays at its position, on the run now there.
 * Open details always keep their run by id, so arrivals never switch them.
 */
export function resolveSel(runs: readonly { id: string }[], sel: RunSel, open: boolean, limit: number): Resolved {
  if (runs.length === 0) return { index: 0, id: null, row: null, open: false, limit };
  let index = sel.id === null ? -1 : runs.findIndex((r) => r.id === sel.id);
  let gone = false;
  if (index < 0) {
    gone = sel.id !== null;
    index = Math.max(0, Math.min(runs.length - 1, sel.index));
  }
  const row = runs[index].id;
  const isOpen = open && !gone;
  const id = sel.id !== null || isOpen ? row : null;
  return { index, id, row, open: isOpen, limit: limitFor(index, limit) };
}

/** The selection on row i, kept by its run id. */
export function pick(runs: readonly { id: string }[], i: number): RunSel {
  const index = Math.max(0, Math.min(runs.length - 1, i));
  return { id: runs[index]?.id ?? null, index };
}
