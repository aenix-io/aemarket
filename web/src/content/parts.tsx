// Small pieces the publishing screens share: a confirmation dialog, the
// file uploader with progress and the image crop preview.

import { useRef, useState, type ReactNode } from "react";

import { Icon, Modal } from "../ui";
import { imageSize, mediaUrl, uploadFile } from "./api";
import { errorText } from "./hooks";
import { cropBox, type Crop } from "./logic";
import type { Media } from "./types";

export function Confirm({ open, title, text, confirm, danger, onConfirm, onClose }: { open: boolean; title: string; text: ReactNode; confirm: string; danger?: boolean; onConfirm: () => void; onClose: () => void }) {
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={title}
      width={440}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button
            type="button"
            data-autofocus
            className={`ui-btn ${danger ? "cp-btn-danger" : "ui-btn-primary"}`}
            onClick={() => {
              onConfirm();
              onClose();
            }}
          >
            {confirm}
          </button>
        </>
      }
    >
      <p>{text}</p>
    </Modal>
  );
}

/** Uploader: a button that sends files to the blob store in resumable
 *  chunks and reports each one as Media. */
export function Uploader({ label, accept, multiple, onDone, disabled }: { label: string; accept?: string; multiple?: boolean; onDone: (m: Media) => void; disabled?: boolean }) {
  const ref = useRef<HTMLInputElement>(null);
  const [progress, setProgress] = useState<{ name: string; sent: number; total: number } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const send = async (files: FileList | null) => {
    setError(null);
    for (const f of Array.from(files ?? [])) {
      try {
        setProgress({ name: f.name, sent: 0, total: f.size });
        const dim = await imageSize(f);
        const m = await uploadFile(f, { onProgress: (sent, total) => setProgress({ name: f.name, sent, total }) });
        onDone({ ...m, name: m.name || f.name, type: m.type || f.type, width: m.width ?? dim?.width, height: m.height ?? dim?.height });
      } catch (e) {
        setError(`${f.name} was not uploaded: ${errorText(e)}. Try again.`);
      }
    }
    setProgress(null);
    if (ref.current) {
      ref.current.value = "";
    }
  };
  return (
    <span className="cp-uploader">
      <button type="button" className="ui-btn ui-btn-small" disabled={disabled || !!progress} onClick={() => ref.current?.click()}>
        <Icon name="attach" size={14} /> {label}
      </button>
      <input ref={ref} type="file" hidden accept={accept} multiple={multiple} onChange={(e) => void send(e.target.files)} aria-label={label} />
      {progress && (
        <span className="cp-progress" role="status">
          <progress max={progress.total || 1} value={progress.sent} /> <span className="ui-faint ui-tnum">{Math.round((progress.sent / (progress.total || 1)) * 100)}%</span>
        </span>
      )}
      {error && (
        <span className="ui-danger-text" role="alert">
          {error}
        </span>
      )}
    </span>
  );
}

/** CropPreview: how the feed of a destination cuts an image. */
export function CropPreview({ media, crop }: { media: Media; crop: Crop }) {
  const box = cropBox(media.width ?? 0, media.height ?? 0, crop.ratio);
  const ratio = crop.ratio || (media.width && media.height ? media.width / media.height : 1);
  return (
    <figure className="cp-crop">
      <div className="cp-crop-frame" style={{ aspectRatio: String(ratio) }}>
        <img
          src={mediaUrl(media.sha)}
          alt=""
          style={{
            width: `${100 / box.w}%`,
            height: `${100 / box.h}%`,
            left: `${(-box.x / box.w) * 100}%`,
            top: `${(-box.y / box.h) * 100}%`,
          }}
        />
      </div>
      <figcaption className="ui-faint">{crop.label}</figcaption>
    </figure>
  );
}
