// Public mode in the components (publicmode.ts has the fakes): the page's
// Faker while the mode is on, and the cover for what cannot be faked.
import { createContext, useContext, type ReactNode } from "react";
import { HIDDEN, type Faker } from "./publicmode";

/** The page's fakes while public mode is on; null: off, everything as it is. */
export const PublicCtx = createContext<Faker | null>(null);
export const usePublic = (): Faker | null => useContext(PublicCtx);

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
      <p className="settings-help">For screenshots: answers, your input and everything drawn from it, run output, timings, names and paths show as fakes; the story stays. The same value always gets the same fake, timings are scaled. Nothing on the server changes.</p>
      <p className="settings-help muted">While it is on, submitting, committing, naming inputs and saving settings are off (they would send a fake). Also <code>public on</code> / <code>public off</code> in the command bar.</p>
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
