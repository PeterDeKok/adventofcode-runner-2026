// The shared viewport's React side (viewport.ts has the maths): a box
// that measures itself and zooms and pans its content. Fit by default,
// following the box and the content; wheel zooms around the pointer, drag
// pans, and with the box focused + - zoom, 0 fits and 1 is 1:1.
import { useEffect, useMemo, useRef, useState } from "react";
import { actualView, clampView, fitView, panBy, wheelFactor, zoomAt, type Size, type View } from "./viewport";

export interface Viewport {
  /** The box: put it on the element that holds the content (it gets the listeners). */
  ref: React.RefObject<HTMLDivElement | null>;
  box: Size;
  view: View;
  fit: () => void;
  actual: () => void;
  zoom: (factor: number) => void;
}

export function useViewport(content: Size): Viewport {
  const ref = useRef<HTMLDivElement | null>(null);
  const [box, setBox] = useState<Size>({ w: 0, h: 0 });
  const [free, setFree] = useState<View | null>(null); // null: fit
  const view = useMemo(() => (free ? clampView(free, content, box) : fitView(content, box)), [free, content, box]);
  // The handlers below are attached once; they read the latest sizes here.
  const live = useRef({ content, box });
  live.current = { content, box };
  // From the current view (the fit one when fitting), inside a state update.
  const update = (f: (v: View, content: Size, box: Size) => View) =>
    setFree((v) => {
      const { content, box } = live.current;
      return f(v ? clampView(v, content, box) : fitView(content, box), content, box);
    });
  const updateRef = useRef(update);
  updateRef.current = update;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setBox((b) => (b.w === el.clientWidth && b.h === el.clientHeight ? b : { w: el.clientWidth, h: el.clientHeight }));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    const at = (e: { clientX: number; clientY: number }) => {
      const r = el.getBoundingClientRect();
      return [e.clientX - r.left, e.clientY - r.top] as const;
    };
    const onWheel = (e: WheelEvent) => {
      e.preventDefault(); // zoom, not scroll the page
      const [x, y] = at(e);
      const f = wheelFactor(e.deltaY, e.deltaMode);
      updateRef.current((v, c, b) => zoomAt(v, f, x, y, c, b));
    };
    let drag: { id: number; x: number; y: number } | null = null;
    const onDown = (e: PointerEvent) => {
      if (e.button !== 0) return;
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
      el.setPointerCapture(e.pointerId);
      el.classList.add("dragging");
    };
    const onMove = (e: PointerEvent) => {
      if (!drag || e.pointerId !== drag.id) return;
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      drag.x = e.clientX;
      drag.y = e.clientY;
      if (dx || dy) updateRef.current((v, c, b) => panBy(v, dx, dy, c, b));
    };
    const onUp = (e: PointerEvent) => {
      if (!drag || e.pointerId !== drag.id) return;
      drag = null;
      el.classList.remove("dragging");
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const k = e.key;
      if (k === "+" || k === "=") updateRef.current((v, c, b) => zoomAt(v, 1.25, b.w / 2, b.h / 2, c, b));
      else if (k === "-" || k === "_") updateRef.current((v, c, b) => zoomAt(v, 0.8, b.w / 2, b.h / 2, c, b));
      else if (k === "0") setFree(null);
      else if (k === "1") updateRef.current(actualView);
      else return;
      // Handled here: not a dashboard shortcut too.
      e.preventDefault();
      e.stopPropagation();
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("pointerdown", onDown);
    el.addEventListener("pointermove", onMove);
    el.addEventListener("pointerup", onUp);
    el.addEventListener("pointercancel", onUp);
    el.addEventListener("keydown", onKey);
    return () => {
      ro.disconnect();
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("pointerdown", onDown);
      el.removeEventListener("pointermove", onMove);
      el.removeEventListener("pointerup", onUp);
      el.removeEventListener("pointercancel", onUp);
      el.removeEventListener("keydown", onKey);
    };
  }, []);

  return {
    ref, box, view,
    fit: () => setFree(null),
    actual: () => update(actualView),
    zoom: (f) => update((v, c, b) => zoomAt(v, f, b.w / 2, b.h / 2, c, b)),
  };
}
