// Copying text (a file's path) to the clipboard: the Clipboard API where
// the page has it (a secure context: 127.0.0.1 and localhost are), else a
// selected, hidden text area and execCommand("copy"), which older or
// stricter browsers still allow on a click.

/** What copyText needs from the page (tests pass fakes). */
export interface CopyEnv {
  nav: { clipboard?: { writeText(t: string): Promise<void> } };
  doc: {
    createElement(tag: "textarea"): { value: string; style: object; setAttribute(k: string, v: string): void; select(): void; remove(): void };
    body: { appendChild(el: never): unknown };
    execCommand(cmd: string): boolean;
  };
}

/** Copies text; false when neither way worked (the caller shows the text to copy by hand). */
export async function copyText(text: string, env?: CopyEnv): Promise<boolean> {
  const e = env ?? { nav: navigator, doc: document as unknown as CopyEnv["doc"] };
  try {
    if (e.nav.clipboard?.writeText) {
      await e.nav.clipboard.writeText(text);
      return true;
    }
  } catch {
    // refused (no permission, not focused): try the old way
  }
  const ta = e.doc.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  Object.assign(ta.style, { position: "fixed", top: "0", left: "0", opacity: "0" });
  e.doc.body.appendChild(ta as never);
  ta.select();
  let ok = false;
  try {
    ok = e.doc.execCommand("copy");
  } catch {
    ok = false;
  }
  ta.remove();
  return ok;
}
