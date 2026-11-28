// The shared viewport's React side (viewport.ts has the maths): a box
// that measures itself and fits its content into it.
import { useEffect, useMemo, useRef, useState } from "react";
import { fitView, type Size, type View } from "./viewport";

export interface Viewport {
  /** The box: put it on the element that holds the content. */
  ref: React.RefObject<HTMLDivElement | null>;
  box: Size;
  view: View;
}

export function useViewport(content: Size): Viewport {
  const ref = useRef<HTMLDivElement | null>(null);
  const [box, setBox] = useState<Size>({ w: 0, h: 0 });
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setBox((b) => (b.w === el.clientWidth && b.h === el.clientHeight ? b : { w: el.clientWidth, h: el.clientHeight }));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const view = useMemo(() => fitView(content, box), [content, box]);
  return { ref, box, view };
}
