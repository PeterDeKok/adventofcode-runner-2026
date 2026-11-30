// Public mode in the components (publicmode.ts has the fakes): the page's
// Faker while the mode is on, and the cover for what cannot be faked.
import { createContext, useContext, type ReactNode } from "react";
import { HIDDEN, OFF_TO, type Faker } from "./publicmode";

/** The page's fakes while public mode is on; null: off, everything as it is. */
export const PublicCtx = createContext<Faker | null>(null);
export const usePublic = (): Faker | null => useContext(PublicCtx);

/**
 * A link button that would send a shown (faked) value back: in public mode
 * it stays in place, dimmed and off, and its title says why; off, it is the
 * plain button with its own title.
 */
export function sendBtn(pub: boolean, what: string, title?: string): { className: string; disabled?: boolean; title?: string } {
  return pub ? { className: "link-btn public-off", disabled: true, title: OFF_TO(what) } : { className: "link-btn", title };
}

/** The switch, on the Settings view: what it does and what it turns off. */
export function PublicCard(props: { on: boolean; onPublic: (on: boolean) => void }) {
  return (
    <div className="card plain">
      <div className="title"><span>public mode</span><span>this browser</span></div>
      <p className="settings-help">
        <button className={`link-btn${props.on ? " on" : ""}`} aria-pressed={props.on} onClick={() => props.onPublic(!props.on)}>
          [public mode: {props.on ? "on" : "off"}]
        </button>
      </p>
      <p className="settings-help">For screenshots: answers, your input and everything drawn from it, run output, timings, names and paths show as fakes, and so do the puzzle's story (filler words in its own layout) and the samples. The same value always gets the same fake, timings are scaled. Nothing on the server changes.</p>
      <p className="settings-help muted">While it is on, submitting, committing, adding, confirming, editing or dropping samples, naming inputs and saving settings are off (they would send a fake). Also <code>public on</code> / <code>public off</code> in the command bar.</p>
    </div>
  );
}

/**
 * A drawing that cannot be faked convincingly (pixels, heat, a chart, an
 * image or page the run wrote): it stays in place, under an opaque cover
 * that says why. Off: the drawing as it is.
 */
export function Covered(props: { on: boolean; what: string; children: ReactNode }) {
  if (!props.on) return <>{props.children}</>;
  return (
    <div className="public-covered">
      {props.children}
      <div className="public-cover" role="note">{HIDDEN}: {props.what}</div>
    </div>
  );
}
