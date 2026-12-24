// Image uploads (logo, cachet, signatures, template images).
//
// Windows decides both the file dialog's filter and File.type from the
// registry (HKCR\.png "Content Type"), which other software often rewrites or
// clears: `accept="image/png"` can then hide every PNG in the dialog, and
// File.type comes back "" or "image/x-png" / "image/pjpeg". So the dialog
// filter lists extensions too, and the format is read from the file's bytes.
import { t } from "./i18n";

/** `accept` for PNG/JPEG pickers: extensions first (Windows filters on them). */
export const IMAGE_ACCEPT = ".png,.jpg,.jpeg,.jpe,.jfif,image/png,image/jpeg";
/** Same, with SVG (logo and header/footer images). */
export const IMAGE_ACCEPT_SVG = `${IMAGE_ACCEPT},.svg,image/svg+xml`;

export type ImageKind = "png" | "jpeg" | "svg" | "";

/** The image format from the file's first bytes (SVG by name or content). */
export async function imageKind(file: Blob & { name?: string }): Promise<ImageKind> {
  const head = await readHead(file.slice(0, 512));
  if (head.length >= 8 && head[0] === 0x89 && head[1] === 0x50 && head[2] === 0x4e && head[3] === 0x47) return "png";
  if (head.length >= 3 && head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) return "jpeg";
  const name = (file.name ?? "").toLowerCase();
  const text = new TextDecoder().decode(head).replace(/^﻿/, "").trimStart().toLowerCase();
  if (name.endsWith(".svg") || file.type === "image/svg+xml" || text.startsWith("<svg") || (text.startsWith("<?xml") && text.includes("<svg")))
    return "svg";
  return "";
}

function readHead(blob: Blob): Promise<Uint8Array> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer));
    reader.onerror = () => reject(new Error(t("tpl.lectureDuFichierImpossible")));
    reader.readAsArrayBuffer(blob);
  });
}

/** Reads the file as a data URL whose MIME matches its real format. */
export function readImageDataURL(file: Blob, kind: "png" | "jpeg"): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const url = String(reader.result);
      const comma = url.indexOf(",");
      resolve(`data:image/${kind};base64,${comma >= 0 ? url.slice(comma + 1) : url}`);
    };
    reader.onerror = () => reject(new Error(t("tpl.lectureDuFichierImpossible")));
    reader.readAsDataURL(file);
  });
}
