import type { Completion } from "./api";

/** Whether two completion lists show the same thing, so the old one can stay. */
export function sameItems(a: Completion[], b: Completion[]): boolean {
  return a.length === b.length && a.every((x, i) => x.text === b[i].text && x.help === b[i].help);
}

/**
 * The scrollTop that brings an item fully into a scrolling list's view,
 * moving as little as possible (like scrollIntoView "nearest"). The list sets
 * its own scrollTop with it: scrollIntoView would also scroll the page, and
 * the command bar must never move the page.
 */
export function scrollToShow(itemTop: number, itemHeight: number, scrollTop: number, viewHeight: number): number {
  if (itemTop < scrollTop) return itemTop;
  if (itemTop + itemHeight > scrollTop + viewHeight) return Math.min(itemTop, itemTop + itemHeight - viewHeight);
  return scrollTop;
}
