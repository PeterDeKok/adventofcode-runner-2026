// The story's text with its samples where you read them: a badge under
// each example block that became a sample, the expected answer in the text
// underlined in the badge's colour (hovering one lights the other), and
// [use as sample] on the other blocks. storysamples.ts has the logic.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { Run, Sample } from "./api";
import { answerAfter, badge, mapStory, sampleKey, type Token } from "./storysamples";
import { sendBtn, usePublic } from "./publicview";

export interface StorySamples {
  samples: Sample[]; runs: Run[]; codeHash?: string;
  /** The sample c confirms (its key), to show the key beside it. */
  cKey: string | null;
  onConfirm: (s: Sample) => void;
  /** [edit]: that sample's form in the inputs tab. */
  onEdit: (s: Sample) => void;
  /** [use as sample]: the add-a-sample form, filled in. */
  onUse: (input: string, answer: string) => void;
  /** The samples' keys in story order, when it changes (c's order). */
  onOrder: (order: string[]) => void;
}

const SLOT = "sample-slot";

/** The story's articles (sanitized HTML) with the sample badges; ids part-1, part-2 for scrolling to a part. */
export function StoryText(props: { articles: string[]; onGo: (year: number, day: number) => void; ss: StorySamples }) {
  const { ss } = props;
  // Public mode: the story and the samples show as fakes, so the sends from here are off (and say why).
  const pub = !!usePublic();
  const root = useRef<HTMLDivElement>(null);
  // The blocks and answers in page order, and the elements they are.
  const [found, setFound] = useState<{ tokens: Token[]; els: HTMLElement[] }>({ tokens: [], els: [] });
  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const tokens: Token[] = [];
    const els: HTMLElement[] = [];
    el.querySelectorAll("article").forEach((art, a) => {
      art.querySelectorAll<HTMLElement>("pre, code em, em code").forEach((x) => {
        if (x.tagName === "PRE") {
          // A slot after each block, for its badge (React renders into it).
          if (!x.nextElementSibling?.classList.contains(SLOT)) {
            const slot = document.createElement("div");
            slot.className = SLOT;
            x.after(slot);
          }
          tokens.push({ kind: "block", article: a, text: x.textContent ?? "" });
          els.push(x);
        } else if (!x.closest("pre")) {
          tokens.push({ kind: "em", article: a, text: x.textContent ?? "" });
          els.push(x);
        }
      });
    });
    setFound({ tokens, els });
  }, [props.articles]);
  const map = useMemo(() => mapStory(found.tokens, ss.samples), [found, ss.samples]);
  const order = map.order.join(" ");
  const onOrder = ss.onOrder;
  useEffect(() => { onOrder(order ? order.split(" ") : []); }, [order, onOrder]);
  const badges = useMemo(() => {
    const out = new Map<string, ReturnType<typeof badge>>();
    for (const s of ss.samples) out.set(sampleKey(s), badge(s, ss.runs, ss.codeHash));
    return out;
  }, [ss.samples, ss.runs, ss.codeHash]);
  const [hot, setHot] = useState<string | null>(null);
  // The expected answers in the text: underlined in their badge's colour, lit while either is hovered.
  useEffect(() => {
    found.els.forEach((el, i) => {
      const key = map.answerAt[i];
      el.classList.remove("sample-ans", "unconfirmed", "pass", "fail", "stale", "idle", "hot");
      if (key === undefined) { delete el.dataset.sample; return; }
      el.dataset.sample = key;
      el.classList.add("sample-ans", badges.get(key)?.tone ?? "idle");
      if (key === hot) el.classList.add("hot");
    });
  }, [found, map, badges, hot]);
  return (
    <div className="story" ref={root}
      onMouseOver={(e) => { const k = (e.target as HTMLElement).closest<HTMLElement>("[data-sample]")?.dataset.sample; if (k) setHot(k); }}
      onMouseOut={(e) => { if ((e.target as HTMLElement).closest("[data-sample]")) setHot(null); }}
      onClick={(e) => {
        // Links to other puzzles (data-aoc-day, set by the server) open here;
        // ctrl/cmd/middle click still opens a new tab.
        const a = (e.target as HTMLElement).closest("a[data-aoc-day]");
        if (!a || e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
        const [y, d] = (a.getAttribute("data-aoc-day") ?? "").split("/").map(Number);
        if (y && d) { e.preventDefault(); props.onGo(y, d); }
      }}>
      {/* The HTML is the cached AoC page, sanitized server-side to a tag allowlist. */}
      {props.articles.map((html, i) => <article key={i} id={`part-${i + 1}`} dangerouslySetInnerHTML={{ __html: html }} />)}
      {found.tokens.map((t, i) => {
        if (t.kind !== "block") return null;
        const slot = found.els[i].nextElementSibling;
        if (!(slot instanceof HTMLElement) || !slot.classList.contains(SLOT)) return null;
        const taken = map.byBlock[i] ?? [];
        return createPortal(
          taken.length === 0 ? (
            <div className="sample-use">
              <button {...sendBtn(pub, "add a sample", "add this block as a sample (the inputs tab's form, filled in)")} onClick={() => ss.onUse(t.text, answerAfter(found.tokens, i))}>[use as sample]</button>
            </div>
          ) : (
            <div className="sample-badges">
              {taken.map((s) => {
                const k = sampleKey(s);
                const b = badges.get(k);
                if (!b) return null;
                return (
                  <div key={k} className={`sample-badge ${b.tone}${hot === k ? " hot" : ""}`} onMouseEnter={() => setHot(k)} onMouseLeave={() => setHot(null)}>
                    {b.tone === "pass" && "✓ "}{b.tone === "fail" && "✗ "}{b.stale && <span className="stale-mark" title="its latest run was on older code">◷ </span>}
                    <span className="head">{b.head}</span> <span className="note">· {b.note}</span>
                    {s.provenance === "suggested" && <> · <button {...sendBtn(pub, "confirm a sample")} onClick={() => ss.onConfirm(s)}>[confirm]</button>{ss.cKey === k && <> <kbd>c</kbd></>}</>}
                    {" · "}<button {...sendBtn(pub, "edit a sample", "this sample's form in the inputs tab")} onClick={() => ss.onEdit(s)}>[edit]</button>
                  </div>
                );
              })}
            </div>
          ),
          slot, `slot-${i}`,
        );
      })}
    </div>
  );
}
