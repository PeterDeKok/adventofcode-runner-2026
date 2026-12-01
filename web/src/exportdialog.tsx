// Export a canvas view (the replay, a drawing): [save frame] saves the
// frame shown as a PNG with the last choices, [export…] opens the dialog
// (a frame or a video, the size, the length, the caption, a preview).
import { useEffect, useRef, useState } from "react";
import { loadSettings, progressText, saveSettings, type ExportCtx, type ExportSettings } from "./exportmodel";
import { copyBlocked, copyPng, fontsReady, readTheme, recordMovie, renderStill, saveBlob, stillPng, videoBlocked, type Movie, type Recording, type Still } from "./exportdraw";

const storage = (): Storage | undefined => { try { return window.localStorage; } catch { return undefined; } };
const message = (e: unknown) => String(e instanceof Error ? e.message : e);

/**
 * [save frame] and [export…], for a view's controls. still: the frame
 * shown (null: nothing to export yet); movie: where something moves, a
 * fresh player of it; blocked: why nothing can be exported (public mode's
 * covered views).
 */
export function ExportButtons(props: { still: Still | null; movie?: () => Movie; ctx: ExportCtx; blocked?: string | null }) {
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  const off = props.blocked ?? (props.still ? null : "nothing to export yet");
  useEffect(() => {
    if (!note) return;
    const t = setTimeout(() => setNote(null), 2500);
    return () => clearTimeout(t);
  }, [note]);
  const saveFrame = async () => {
    if (!props.still) return;
    try {
      const { blob, name } = await stillPng(props.still, { ...loadSettings(storage()), what: "frame" }, props.ctx);
      saveBlob(blob, name);
      setNote("saved");
    } catch (e) {
      setNote(message(e));
    }
  };
  return (
    <>
      <button className="link-btn" disabled={!!off} title={off ?? "save this frame as a PNG (as last exported: [export…] changes how)"} onClick={() => void saveFrame()}>[save frame]</button>
      <button className="link-btn" disabled={!!off} title={off ?? "export this frame or a video, with a preview"} onClick={() => setOpen(true)}>[export…]</button>
      {note && <span className="muted" role="status">{note}</span>}
      {open && props.still && <ExportDialog still={props.still} movie={props.movie} ctx={props.ctx} onClose={() => setOpen(false)} />}
    </>
  );
}

type Progress = { phase: "preparing" | "recording"; done: number; total: number };

function ExportDialog(props: { still: Still; movie?: () => Movie; ctx: ExportCtx; onClose: () => void }) {
  const { still, movie, ctx, onClose } = props;
  const [settings, setSettingsState] = useState<ExportSettings>(() => loadSettings(storage()));
  const set = (patch: Partial<ExportSettings>) => setSettingsState((s) => { const n = { ...s, ...patch }; saveSettings(storage(), n); return n; });
  const noVideo = movie ? videoBlocked() : "nothing moves here";
  const video = settings.what === "video" && !noVideo;
  const noCopy = copyBlocked();
  const [status, setStatus] = useState<{ text: string; bad?: boolean } | null>(null);
  const [progress, setProgress] = useState<Progress | null>(null);
  const rec = useRef<Recording | null>(null);

  // The preview: the frame shown, as it would be saved.
  const preview = useRef<HTMLCanvasElement>(null);
  const [size, setSize] = useState("");
  useEffect(() => {
    let live = true;
    void fontsReady().then(() => {
      if (!live || !preview.current) return;
      const l = renderStill(preview.current, still, { ...settings, what: "frame" }, ctx, readTheme());
      setSize(`${l.w} × ${l.h} px`);
    });
    return () => { live = false; };
  }, [still, settings, ctx]);

  // Keys: esc closes (and cancels a recording); none reach the page's own keys while open.
  const close = useRef(onClose);
  close.current = () => { rec.current?.cancel(); onClose(); };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      e.stopPropagation();
      if (e.key === "Escape") { e.preventDefault(); close.current(); }
    };
    window.addEventListener("keydown", onKey, true);
    return () => { window.removeEventListener("keydown", onKey, true); rec.current?.cancel(); };
  }, []);

  const save = async () => {
    setStatus(null);
    if (!video) {
      try {
        const { blob, name } = await stillPng(still, settings, ctx);
        saveBlob(blob, name);
        setStatus({ text: `saved ${name}` });
      } catch (e) { setStatus({ text: message(e), bad: true }); }
      return;
    }
    if (!movie || rec.current) return;
    const r = recordMovie(movie, settings, ctx, setProgress);
    rec.current = r;
    try {
      const out = await r.done;
      if (out) {
        saveBlob(out.blob, out.name);
        setStatus({ text: `saved ${out.name}${out.note ? ` · ${out.note}` : ""}` });
      } else setStatus({ text: "cancelled" });
    } catch (e) {
      setStatus({ text: message(e), bad: true });
    } finally {
      if (rec.current === r) rec.current = null;
      setProgress(null);
    }
  };
  const copy = async () => {
    setStatus(null);
    try {
      const { blob } = await stillPng(still, settings, ctx);
      await copyPng(blob);
      setStatus({ text: "copied" });
    } catch (e) { setStatus({ text: message(e), bad: true }); }
  };

  const radio = <K extends keyof ExportSettings>(key: K, value: ExportSettings[K], label: string, disabled?: string | null) => (
    <label className={settings[key] === value ? "picked" : undefined} title={disabled ?? undefined}>
      <input type="radio" name={`export-${key}`} checked={settings[key] === value} disabled={!!disabled || !!progress} onChange={() => set({ [key]: value } as Partial<ExportSettings>)} />
      <b>{label}</b>{disabled && <span className="muted">{disabled}</span>}
    </label>
  );
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-labelledby="export-title">
      <div className="modal export-modal">
        <div id="export-title" className="muted">-- export {ctx.name ?? "replay"} --</div>
        <div className="export-choices">
          <fieldset className="commit-types">
            <legend className="field-label">what</legend>
            {radio("what", "frame", "this frame")}
            {movie && radio("what", "video", "video", noVideo)}
          </fieldset>
          <fieldset className="commit-types">
            <legend className="field-label">frame</legend>
            {radio("frame", "fit", "fit to content")}
            {radio("frame", "hd", "1920×1080")}
          </fieldset>
          {video && (
            <fieldset className="commit-types">
              <legend className="field-label">length</legend>
              {radio("length", "short", "~10 s")}
              {radio("length", "own", "own pace")}
            </fieldset>
          )}
          <fieldset className="commit-types">
            <legend className="field-label">caption</legend>
            <label className={settings.caption ? "picked" : undefined}>
              <input type="checkbox" checked={settings.caption} disabled={!!progress} onChange={() => set({ caption: !settings.caption })} /> <b>caption</b>
            </label>
          </fieldset>
        </div>
        <div className="export-preview">
          <canvas ref={preview} aria-label="preview" />
        </div>
        <div className="hint">{size}{video ? " · the frame shown now; the video is cropped to everything it shows" : ""}</div>
        {progress && (
          <p className="warn" role="status">
            {progress.phase === "preparing" ? `preparing ${progress.done}/${progress.total} frames…` : progressText(progress.done, progress.total)}
            {" "}<button className="link-btn" onClick={() => rec.current?.cancel()}>[cancel]</button>
            <br /><span className="muted">keep this tab visible: browsers slow down background tabs and the video would stutter</span>
          </p>
        )}
        {status && <p className={status.bad ? "bad" : "muted"} role="status">{status.text}</p>}
        <div className="actions">
          <button className="ghost-btn" onClick={() => close.current()}>[esc] {progress ? "cancel" : "close"}</button>
          {!video && <button className="ghost-btn" disabled={!!noCopy} title={noCopy ?? "copy the image"} onClick={() => void copy()}>[copy]</button>}
          <button className="primary" disabled={!!progress} onClick={() => void save()}>[save]</button>
        </div>
      </div>
    </div>
  );
}
