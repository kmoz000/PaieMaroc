import { useId, useRef, useState, type ChangeEvent } from "react";
import { IMAGE_ACCEPT, imageKind, readImageDataURL } from "./image-file";
import { createPortal } from "react-dom";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import "./picture.css";

/** Largest accepted upload; the server re-checks and re-encodes (internal/imgasset). */
export const MAX_PICTURE_BYTES = 2 * 1024 * 1024;

/** Client-side check before the upload: PNG or JPEG, 2 MB at most ("" = fine). */
export function pictureFileError(file: { type: string; size: number }): string {
  if (!/^image\/(png|jpeg)$/.test(file.type)) return t("pic.formatError");
  if (file.size > MAX_PICTURE_BYTES) return t("pic.sizeError");
  return "";
}

/** Image source of a stored employee photo or thumbnail (base64 JPEG). */
export function photoSrc(photo?: string): string | undefined {
  if (!photo) return undefined;
  return /^(data:|blob:|https?:)/.test(photo) ? photo : `data:image/jpeg;base64,${photo}`;
}

/** Initials of a person ("Amine El Idrissi" → "AE"). */
export function personInitials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  return (words.slice(0, 2).map((w) => w[0]).join("") || "?").toLocaleUpperCase();
}

/**
 * Round avatar of a person: the photo when there is one (a button that opens
 * the zoom view), else the initials (not interactive).
 */
export function PersonAvatar({
  name,
  src,
  size = "md",
  onZoom,
}: {
  name: string;
  src?: string;
  size?: "md" | "lg";
  onZoom?: () => void;
}) {
  if (src && onZoom) {
    return (
      <button type="button" className={`person-avatar ${size} photo`} onClick={onZoom} aria-label={t("pic.zoom", { name })}>
        <img src={src} alt="" />
      </button>
    );
  }
  if (src) {
    return (
      <span className={`person-avatar ${size} photo`}>
        <img src={src} alt={t("pic.photoOf", { name })} />
      </span>
    );
  }
  return (
    <span className={`person-avatar ${size}`} aria-hidden="true">
      {personInitials(name)}
    </span>
  );
}

/**
 * Zoom view of a photo: a modal (.backdrop, so the dialog manager handles
 * Escape, the focus trap and returning focus to the photo that opened it);
 * a click outside the picture closes it.
 */
export function PhotoLightbox({ src, name, onClose }: { src: string; name: string; onClose: () => void }) {
  // Portal: last in the document, so it is the topmost dialog; React events
  // still bubble to the dialog underneath, hence stopPropagation.
  return createPortal(
    <div
      className="backdrop photo-lightbox"
      onMouseDown={(event) => {
        event.stopPropagation();
        if (event.target === event.currentTarget) onClose();
      }}
      onClick={(event) => event.stopPropagation()}
    >
      <div className="photo-lightbox-frame" role="dialog" aria-modal="true" aria-label={t("pic.photoOf", { name })}>
        <img src={src} alt={t("pic.photoOf", { name })} />
        <div className="photo-lightbox-foot">
          <span>{name}</span>
          <button type="button" className="button secondary small" onClick={onClose} data-dialog-close>
            {t("common.close")}
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

/**
 * Optional picture of a record (site logo, employee photo): label above, a
 * square preview, then « Choisir une image » / « Remplacer » and « Retirer ».
 * onPick receives the file as a data URL and returns once the server stored
 * it; errors are shown under the field. Disabled with a reason when the
 * record does not exist yet.
 */
export function PictureField({
  label,
  hint,
  src,
  shape = "square",
  disabledReason,
  onPick,
  onRemove,
}: {
  label: string;
  hint: string;
  src?: string;
  shape?: "square" | "round";
  /** Set when the picture cannot be changed yet (record not saved). */
  disabledReason?: string;
  onPick: (dataURL: string) => Promise<void>;
  onRemove: () => Promise<void>;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const disabled = Boolean(disabledReason) || busy;

  const run = async (work: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await work();
    } catch (reason) {
      setError(translateError(reason));
    } finally {
      setBusy(false);
    }
  };
  const pick = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    // The format comes from the bytes: Windows may report an empty File.type.
    void imageKind(file)
      .catch(() => "" as const)
      .then((kind) => {
        const problem = pictureFileError({ type: kind === "png" || kind === "jpeg" ? `image/${kind}` : file.type, size: file.size });
        if (problem) return setError(problem);
        // Unknown bytes with a PNG/JPEG type still go to the server, which decides.
        const format = kind === "png" || kind === "jpeg" ? kind : file.type === "image/jpeg" ? "jpeg" : "png";
        void run(async () => onPick(await readImageDataURL(file, format)));
      });
  };

  return (
    <div className="picture-field" role="group" aria-labelledby={`${id}-label`}>
      <span className="control-label" id={`${id}-label`}>
        {label}
      </span>
      <div className="picture-field-row">
        <span className={`picture-preview ${shape}${src ? "" : " empty"}`}>{src && <img src={src} alt="" />}</span>
        <div className="picture-field-actions">
          <input ref={input} type="file" accept={IMAGE_ACCEPT} hidden onChange={pick} aria-label={label} />
          <button type="button" className="button secondary small" disabled={disabled} onClick={() => input.current?.click()}>
            {src ? t("pic.replace") : t("pic.choose")}
          </button>
          <button
            type="button"
            className="button secondary small"
            disabled={disabled || !src}
            onClick={() => void run(onRemove)}
          >
            {t("pic.remove")}
          </button>
        </div>
      </div>
      <small className={error ? "picture-field-error" : "picture-field-hint"} role={error ? "alert" : undefined}>
        {error || disabledReason || hint}
      </small>
    </div>
  );
}
