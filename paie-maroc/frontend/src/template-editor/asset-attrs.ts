// Pure model of the stamp / signature blocks (no TipTap import: helpers.ts,
// loaded before the editor chunk, serialises them). See doc-assets.ts.
import { t as tr } from "../i18n";

export type AssetKind = "cachet" | "signature";
export type AssetAlign = "left" | "center" | "right";
export type DocAssetAttrs = {
  kind: AssetKind;
  signatory: string; // "" = default (first) signatory
  widthMm: number;
  align: AssetAlign;
  withCachet: boolean;
  caption: boolean;
};
export type AssetSignatory = {
  id: string;
  name: string;
  title: string;
  imagePng: string;
};
export type AssetSource = { stampPng: string; signatories: AssetSignatory[] };

export const ASSET_MIN_MM = 15;
export const ASSET_MAX_MM = 90;
export const ASSET_SIZES: Record<AssetKind, { label: string; mm: number }[]> = {
  cachet: [
    { get label() { return tr("tpl.sizePetit"); }, mm: 30 },
    { get label() { return tr("tpl.sizeMoyen"); }, mm: 40 },
    { get label() { return tr("tpl.sizeGrand"); }, mm: 50 },
  ],
  signature: [
    { get label() { return tr("tpl.sizePetite"); }, mm: 35 },
    { get label() { return tr("tpl.sizeMoyenne"); }, mm: 50 },
    { get label() { return tr("tpl.sizeGrande"); }, mm: 65 },
  ],
};
export const defaultWidthMm = (kind: AssetKind) =>
  kind === "cachet" ? 40 : 50;

export function clampWidthMm(value: unknown, kind: AssetKind) {
  const n = Number(value);
  if (!Number.isFinite(n) || value === "" || value === null)
    return defaultWidthMm(kind);
  return Math.round(Math.max(ASSET_MIN_MM, Math.min(ASSET_MAX_MM, n)));
}

// ---------- layout (mirror of hrdocs signoffLayout, in mm) ----------

export type Box = { x: number; y: number; w: number; h: number };
const NONE: Box = { x: 0, y: 0, w: 0, h: 0 };

/** Size of an image drawn widthMm wide (tall images: height capped at 1.2 × width). */
export function boxFor(
  natural: { w: number; h: number } | null,
  widthMm: number,
): Box {
  if (!natural || natural.w <= 0 || natural.h <= 0) return NONE;
  let w = widthMm;
  let h = (widthMm * natural.h) / natural.w;
  if (h > w * 1.2) {
    w = (w * 1.2 * w) / h;
    h = widthMm * 1.2;
  }
  return { x: 0, y: 0, w, h };
}

/** Signature and stamp placement: with both, the stamp overlaps the right half of the signature. */
export function signoffLayout(sig: Box, stamp: Box) {
  if (sig.w > 0 && stamp.w > 0) {
    const s = { ...stamp, x: sig.w * 0.5, y: 0 };
    const g = { ...sig, x: 0, y: stamp.h * 0.25 };
    return {
      sig: g,
      stamp: s,
      width: Math.max(g.w, s.x + s.w),
      height: Math.max(s.h, g.y + g.h),
    };
  }
  if (sig.w > 0) return { sig, stamp: NONE, width: sig.w, height: sig.h };
  return { sig: NONE, stamp, width: stamp.w, height: stamp.h };
}

/** What the PDF prints for a block (images + caption), given the letterhead assets. */
export function resolveAsset(a: DocAssetAttrs, source: AssetSource) {
  const signatory =
    a.kind === "signature"
      ? a.signatory
        ? source.signatories.find((s) => s.id === a.signatory)
        : source.signatories[0]
      : undefined;
  const signature = signatory?.imagePng || "";
  const stamp =
    a.kind === "cachet" || a.withCachet ? source.stampPng || "" : "";
  const showCaption = a.kind === "signature" && (a.caption || !signature);
  return {
    signature,
    stamp,
    signatureMm: a.widthMm,
    stampMm: a.kind === "cachet" ? a.widthMm : Math.round(a.widthMm * 0.8),
    known: a.kind === "cachet" || !!signatory || !a.signatory,
    name: showCaption ? signatory?.name || "" : "",
    title: showCaption ? signatory?.title || "" : "",
    fromDocument: showCaption && !signatory,
  };
}

export function assetLabel(
  a: Pick<DocAssetAttrs, "kind" | "signatory">,
  source: AssetSource,
) {
  if (a.kind === "cachet") return tr("tpl.cachetDeLaSociete");
  const s = a.signatory
    ? source.signatories.find((o) => o.id === a.signatory)
    : source.signatories[0];
  return s
    ? tr("tpl.signatureDe", { name: s.name || tr("tpl.sansNomLower") })
    : a.signatory
      ? tr("tpl.signatureSignataireSupprime")
      : tr("tpl.signatureDuSignataireParDefaut");
}

export function normalizeAttrs(
  raw: Partial<DocAssetAttrs> & Record<string, unknown>,
): DocAssetAttrs {
  const kind: AssetKind = raw.kind === "signature" ? "signature" : "cachet";
  const signatory =
    kind === "signature" &&
    /^[a-z0-9_-]{1,32}$/.test(String(raw.signatory ?? ""))
      ? String(raw.signatory)
      : "";
  return {
    kind,
    signatory,
    widthMm: clampWidthMm(raw.widthMm, kind),
    align: raw.align === "center" || raw.align === "right" ? raw.align : "left",
    withCachet: kind === "signature" && raw.withCachet === true,
    caption: kind === "signature" && raw.caption === true,
  };
}

/** Storage attributes, exactly those hrdocs.SanitizeHTML keeps. */
export function assetHtmlAttrs(
  raw: Partial<DocAssetAttrs> & Record<string, unknown>,
): Record<string, string> {
  const a = normalizeAttrs(raw);
  const out: Record<string, string> = {
    "data-doc-asset": a.kind,
    "data-width-mm": String(a.widthMm),
    "data-align": a.align,
  };
  if (a.signatory) out["data-signatory"] = a.signatory;
  if (a.withCachet) out["data-with-cachet"] = "true";
  if (a.caption) out["data-caption"] = "true";
  return out;
}
