// The shared viewport's React side (viewport.ts has the maths): a box
// that measures itself and zooms and pans its content. Fit by default,
// following the box and the content; wheel zooms around the pointer, drag
// pans, and with the box focused + - zoom, 0 fits and 1 is 1:1 (keys and
// buttons around the middle of the content in sight). Used by
// every grid-like view: pixels, heat, draw text frames, the replay screen.
// Under the box, a handle sets its height (ResizeHandle, useHeightChoice).
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { drawSpace } from "./runtab";
import { clampHeight, loadHeight, saveHeight, stepHeight } from "./boxheight";
import { actualView, clampView, fitView, panBy, PIXELS, shapeChanged, wheelFactor, zoomAt, zoomKey, type Cells, type Size, type View } from "./viewport";

export interface Viewport {
  /** The box: put it on the element that holds the content (it gets the listeners). */
  ref: React.RefObject<HTMLDivElement | null>;
  box: Size;
  view: View;
  fit: () => void;
  actual: () => void;
  zoom: (factor: number) => void;
}

/** Where a view starts, and goes back to when the content's shape changes a lot: fit, or 1:1 at the top left. */
export type Start = "fit" | "actual";

const atTopLeft: View = { scale: 1, x: 0, y: 0, fit: false };

/**
 * content: in cells; g: how big a cell is (memoise it). The view survives
 * new content of about the same shape (playing frames); it starts over
 * when the shape changes a lot (viewport.ts shapeChanged).
 */
export function useViewport(content: Size, g: Cells = PIXELS, start: Start = "fit"): Viewport {
  const ref = useRef<HTMLDivElement | null>(null);
  const [box, setBox] = useState<Size>({ w: 0, h: 0 });
  const initial = start === "actual" ? atTopLeft : null;
  const [free, setFree] = useState<View | null>(initial); // null: fit
  const view = useMemo(() => (free ? clampView(free, content, box, g) : fitView(content, box, g)), [free, content, box, g]);
  // The handlers below are attached once; they read the latest sizes here.
  const live = useRef({ content, box, g });
  live.current = { content, box, g };
  // The content's shape when the view was last set.
  const shape = useRef(content);
  const startRef = useRef(initial);
  startRef.current = initial;
  useLayoutEffect(() => {
    if (!shapeChanged(shape.current, content)) return;
    shape.current = content;
    setFree(startRef.current);
  }, [content]);
  // From the current view (the fit one when fitting), inside a state update.
  const update = (f: (v: View, content: Size, box: Size, g: Cells) => View) =>
    setFree((v) => {
      const { content, box, g } = live.current;
      shape.current = content;
      return f(v ? clampView(v, content, box, g) : fitView(content, box, g), content, box, g);
    });
  const updateRef = useRef(update);
  updateRef.current = update;
  const fit = () => { shape.current = live.current.content; setFree(null); };
  const fitRef = useRef(fit);
  fitRef.current = fit;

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
      updateRef.current((v, c, b, g) => zoomAt(v, f, x, y, c, b, g));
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
      if (dx || dy) updateRef.current((v, c, b, g) => panBy(v, dx, dy, c, b, g));
    };
    const onUp = (e: PointerEvent) => {
      if (!drag || e.pointerId !== drag.id) return;
      drag = null;
      el.classList.remove("dragging");
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const k = e.key;
      if (k === "+" || k === "=") updateRef.current((v, c, b, g) => zoomKey(v, 1.25, c, b, g));
      else if (k === "-" || k === "_") updateRef.current((v, c, b, g) => zoomKey(v, 0.8, c, b, g));
      else if (k === "0") fitRef.current();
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
    ref, box, view, fit,
    actual: () => update(actualView),
    zoom: (f) => update((v, c, b, g) => zoomKey(v, f, c, b, g)),
  };
}

/**
 * The buttons every zoomable view shows, with the keys in their titles.
 * what: the content ("drawing", "screen"); oneToOne: what 1:1 means; scale:
 * the current scale, as the view words it. onFit/onActual: also told when
 * the buttons are used (the replay remembers the choice).
 */
export function ZoomBar(props: { vp: Viewport; what: string; oneToOne: string; scale: string; onFit?: () => void; onActual?: () => void; children?: ReactNode }) {
  const { vp } = props;
  return (
    <div className="tabs">
      <button className={"link-btn" + (vp.view.fit ? " on" : "")} onClick={() => { vp.fit(); props.onFit?.(); }} title={`fit the ${props.what} (key 0)`}>[fit]</button>
      <button className="link-btn" onClick={() => { vp.actual(); props.onActual?.(); }} title={`${props.oneToOne} (key 1)`}>[1:1]</button>
      <button className="link-btn" onClick={() => vp.zoom(1.25)} title="zoom in (key +)">[+]</button>
      <button className="link-btn" onClick={() => vp.zoom(0.8)} title="zoom out (key -)">[-]</button>
      {props.children}
      <span className="muted">{props.scale} · wheel zooms, drag pans</span>
    </div>
  );
}

/**
 * The most a drawing may be tall: the window minus what sticks above it
 * (the solve strip, the open run's pinned row: CSS variables they set),
 * always with room left so the page still scrolls (the wheel zooms).
 */
export function drawHeight(): number {
  const cs = getComputedStyle(document.documentElement);
  const px = (v: string) => parseFloat(cs.getPropertyValue(v)) || 0;
  return drawSpace(window.innerHeight, px("--strip-h") + px("--pin-h"));
}

/** drawHeight, kept current: on window resizes and when what sticks above a drawing changes height. */
export function useDrawHeight(): number {
  const [h, setH] = useState(drawHeight);
  useEffect(() => {
    const update = () => setH(drawHeight());
    update();
    window.addEventListener("resize", update);
    // The strip and the pinned row publish their heights on the root's style.
    const mo = new MutationObserver(update);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["style"] });
    return () => { window.removeEventListener("resize", update); mo.disconnect(); };
  }, []);
  return h;
}

/** A box height the user chose (null: automatic), and setting it (save: remember it for the drawing). */
export interface HeightChoice { chosen: number | null; set: (h: number | null, save: boolean) => void }

/**
 * The box height chosen with the handle, remembered per drawing name
 * (boxheight.ts; no name: this view only). A view clamps it (boxHeight)
 * every render, so a smaller window or a taller strip shrinks the box
 * without forgetting what was picked.
 */
export function useHeightChoice(name: string | undefined): HeightChoice {
  const [pick, setPick] = useState(() => ({ name, h: name ? loadHeight(name) : null }));
  let chosen = pick.h;
  if (pick.name !== name) {
    chosen = name ? loadHeight(name) : null;
    setPick({ name, h: chosen });
  }
  return {
    chosen,
    set: (h, save) => {
      setPick({ name, h });
      if (save && name) saveHeight(name, h);
    },
  };
}

/**
 * The handle on a drawing box's bottom edge: drag (or ArrowUp/ArrowDown,
 * shift for bigger steps) sets the box's height within [min, max];
 * double-click goes back to the automatic height. A drag is remembered
 * when it ends, not on every move.
 */
export function ResizeHandle(props: { height: number; min: number; max: number; choice: HeightChoice }) {
  const { height, min, max, choice } = props;
  const drag = useRef<{ id: number; y: number; h: number; last: number | null } | null>(null);
  const [dragging, setDragging] = useState(false);
  const end = (e: React.PointerEvent) => {
    const d = drag.current;
    if (!d || d.id !== e.pointerId) return;
    drag.current = null;
    setDragging(false);
    if (d.last !== null) choice.set(d.last, true);
  };
  return (
    <div className={"box-grip" + (dragging ? " dragging" : "")} tabIndex={0} role="separator" aria-orientation="horizontal"
      aria-valuenow={height} aria-valuemin={Math.min(min, max)} aria-valuemax={max}
      aria-label="drawing height: drag to resize; double-click: automatic height; arrow keys step"
      title="drag to resize; double-click: automatic height"
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault(); // no text selection while dragging
        e.currentTarget.setPointerCapture(e.pointerId);
        drag.current = { id: e.pointerId, y: e.clientY, h: height, last: null };
        setDragging(true);
      }}
      onPointerMove={(e) => {
        const d = drag.current;
        if (!d || d.id !== e.pointerId) return;
        const h = clampHeight(d.h + e.clientY - d.y, min, max);
        if (h === (d.last ?? d.h)) return;
        d.last = h;
        choice.set(h, false);
      }}
      onPointerUp={end}
      onPointerCancel={end}
      onDoubleClick={() => choice.set(null, true)}
      onKeyDown={(e) => {
        if (e.ctrlKey || e.metaKey || e.altKey) return;
        const h = stepHeight(height, e.key, e.shiftKey, min, max);
        if (h === null) return;
        choice.set(h, true);
        // Handled here: not a page scroll or a dashboard shortcut too.
        e.preventDefault();
        e.stopPropagation();
      }} />
  );
}
