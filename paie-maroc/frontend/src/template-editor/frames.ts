// Model of the designed « en-tête » / « pied de page » (Go: hrdocs/frames.go).
// Positions are millimetres: X from the left edge of the page, Y from the top
// of the band. The backend sanitizes and clamps on save and on render; these
// helpers keep the editor within the same limits so what you place is what
// the PDF draws.

export type FrameKind = "text" | "image" | "line" | "columns";
export type Anchor = "free" | "left" | "center" | "right" | "full";
export type FrameColumn = { weight: number; html: string };
export type FrameItem = {
  id: string;
  kind: FrameKind;
  anchor: Anchor;
  x: number;
  y: number;
  w: number;
  h: number;
  z: number;
  html?: string;
  columns?: FrameColumn[];
  padding?: number;
  valign?: "top" | "middle" | "bottom";
  border?: number;
  borderColor?: string;
  background?: string;
  image?: string;
  keepRatio?: boolean;
  cropTop?: number;
  cropRight?: number;
  cropBottom?: number;
  cropLeft?: number;
  color?: string;
  thickness?: number;
  orientation?: "h" | "v";
};
export type Frame = { heightMm: number; items: FrameItem[] };
export type Frames = {
  enabled: boolean;
  firstPageDifferent: boolean;
  header: Frame;
  footer: Frame;
  firstHeader: Frame;
  firstFooter: Frame;
};
export type BandKey = "header" | "footer" | "firstHeader" | "firstFooter";

export const PAGE_W = 210;
export const PAGE_H = 297;
/** Margins of the HR documents (PageSetup defaults), used to place anchored items. */
export const MARGIN = { left: 20, right: 20 };
export const MAX_BAND_MM = 120;
export const MAX_ITEMS = 40;
export const MAX_IMAGES = 8;

/** Radex palette first, then print-friendly neutrals and accents. */
export const FRAME_COLORS = [
  "#02522a", "#0d7440", "#1f9257", "#76f982", "#0b2e1b", "#16281e",
  "#313d36", "#55607a", "#63706a", "#c9d4cd", "#ffffff", "#1e5aa8", "#b54708", "#a92846",
];

const round = (v: number) => Math.round(v * 100) / 100;
export const clamp = (v: number, lo: number, hi: number) => (Number.isFinite(v) ? round(Math.max(lo, Math.min(hi, v))) : lo);

/** Parses a millimetre value typed the French way ("12,5"). */
export function parseMM(text: string): number | null {
  const v = Number(text.replace(/\s/g, "").replace(",", "."));
  return text.trim() === "" || !Number.isFinite(v) ? null : v;
}
export const formatMM = (v: number) => String(round(v)).replace(".", ",");

export const emptyFrame = (heightMm: number): Frame => ({ heightMm, items: [] });

export function normalizeFrames(raw: unknown): Frames | null {
  if (!raw || typeof raw !== "object") return null;
  const value = raw as Partial<Frames>;
  const band = (b: Partial<Frame> | undefined, h: number): Frame => ({
    heightMm: typeof b?.heightMm === "number" ? b.heightMm : h,
    items: Array.isArray(b?.items) ? b!.items.map((i) => ({ ...i, anchor: i.anchor || "free" })) : [],
  });
  return {
    enabled: Boolean(value.enabled),
    firstPageDifferent: Boolean(value.firstPageDifferent),
    header: band(value.header, 30),
    footer: band(value.footer, 15),
    firstHeader: band(value.firstHeader, 30),
    firstFooter: band(value.firstFooter, 15),
  };
}

/** X and width of an item on the page (same rule as Go FrameItem.placed). */
export function placed(item: Pick<FrameItem, "anchor" | "x" | "w">, pageW = PAGE_W, left = MARGIN.left, right = MARGIN.right) {
  switch (item.anchor) {
    case "left":
      return { x: left, w: item.w };
    case "center":
      return { x: (pageW - item.w) / 2, w: item.w };
    case "right":
      return { x: pageW - right - item.w, w: item.w };
    case "full":
      return { x: left, w: pageW - left - right };
    default:
      return { x: item.x, w: item.w };
  }
}

/** Freezes an anchored item at its current place (dragging makes it free). */
export function freeze(item: FrameItem): FrameItem {
  const p = placed(item);
  return { ...item, anchor: "free", x: round(p.x), w: round(p.w) };
}

let counter = 0;
export const newId = (kind: string) => `${kind}-${Date.now().toString(36)}-${(counter++).toString(36)}`;

export const topZ = (items: FrameItem[]) => items.reduce((z, i) => Math.max(z, i.z), 0);

export function newItem(kind: FrameKind, band: Frame, extra: Partial<FrameItem> = {}): FrameItem {
  const z = topZ(band.items) + 1;
  const h = band.heightMm;
  const base = { id: newId(kind), kind, anchor: "free" as Anchor, x: MARGIN.left, y: 2, w: 60, h: 10, z };
  switch (kind) {
    case "text":
      return { ...base, y: Math.min(4, Math.max(0, h - 10)), w: 80, h: Math.min(12, Math.max(5, h - 2)), html: "<p>Votre texte</p>", padding: 1, valign: "top", ...extra };
    case "columns":
      return {
        ...base, anchor: "full", y: 2, h: Math.min(12, Math.max(5, h - 4)), padding: 1, valign: "top",
        columns: [{ weight: 1, html: "<p>Colonne 1</p>" }, { weight: 1, html: '<p style="text-align: center">Colonne 2</p>' }, { weight: 1, html: '<p style="text-align: right">Colonne 3</p>' }],
        ...extra,
      };
    case "line":
      return extra.orientation === "v"
        ? { ...base, x: 105, y: 1, w: 0, h: Math.max(4, h - 2), thickness: 0.3, color: "#02522a", orientation: "v", ...extra }
        : { ...base, anchor: "full", y: Math.max(0, h - 2), w: PAGE_W - MARGIN.left - MARGIN.right, h: 0, thickness: 0.3, color: "#02522a", orientation: "h", ...extra };
    case "image":
      return { ...base, w: 40, h: 15, keepRatio: true, ...extra };
  }
}

/** Width/height of a base64 PNG (IHDR), or null. */
export function pngSize(base64: string): { width: number; height: number } | null {
  try {
    const head = atob(base64.slice(0, 44));
    if (head.slice(1, 4) !== "PNG") return null;
    const num = (o: number) => ((head.charCodeAt(o) << 24) | (head.charCodeAt(o + 1) << 16) | (head.charCodeAt(o + 2) << 8) | head.charCodeAt(o + 3)) >>> 0;
    const width = num(16), height = num(20);
    return width > 0 && height > 0 ? { width, height } : null;
  } catch {
    return null;
  }
}

/** Visible aspect ratio (width / height) of an image item after its crop. */
export function imageRatio(item: FrameItem): number | null {
  const size = item.image ? pngSize(item.image) : null;
  if (!size) return null;
  const w = size.width * (1 - ((item.cropLeft ?? 0) + (item.cropRight ?? 0)) / 100);
  const h = size.height * (1 - ((item.cropTop ?? 0) + (item.cropBottom ?? 0)) / 100);
  return w > 0 && h > 0 ? w / h : null;
}

/** Applies a size change, keeping the ratio of images that ask for it. */
export function resized(item: FrameItem, w: number, h: number, driver: "w" | "h" = "w"): FrameItem {
  let width = clamp(w, 0, PAGE_W * 2);
  let height = clamp(h, 0, MAX_BAND_MM);
  const ratio = item.kind === "image" && item.keepRatio ? imageRatio(item) : null;
  if (ratio) {
    if (driver === "w") height = clamp(width / ratio, 0, MAX_BAND_MM);
    else width = clamp(height * ratio, 0, PAGE_W * 2);
  }
  return { ...item, w: width, h: height };
}

export type ZMove = "front" | "forward" | "backward" | "back";

/** Re-stacks items (z is renumbered 1..n so the order stays explicit). */
export function restack(items: FrameItem[], id: string, move: ZMove): FrameItem[] {
  const order = [...items].sort((a, b) => a.z - b.z);
  const index = order.findIndex((i) => i.id === id);
  if (index < 0) return items;
  const [item] = order.splice(index, 1);
  const target = move === "front" ? order.length : move === "back" ? 0 : move === "forward" ? Math.min(order.length, index + 1) : Math.max(0, index - 1);
  order.splice(target, 0, item);
  const z = new Map(order.map((i, n) => [i.id, n + 1]));
  return items.map((i) => ({ ...i, z: z.get(i.id) ?? i.z }));
}

export function countImages(frames: Frames): number {
  return (["header", "footer", "firstHeader", "firstFooter"] as BandKey[]).reduce(
    (n, key) => n + frames[key].items.filter((i) => i.kind === "image").length,
    0,
  );
}

/** Values shown for the dynamic fields in the editor (same as the backend). */
export type FieldValues = Record<string, string>;
export function fieldValues(
  company: { name: string; address: string; city: string; ice: string; if: string; rc: string; patente: string; affiliateCnss: string },
  letterhead: { legalForm: string; capital: string; tagline: string; phone: string; email: string; website: string },
  legal: string,
  today = new Date(),
): FieldValues {
  const capital = letterhead.capital.trim();
  const contacts = [letterhead.phone && `Tél. ${letterhead.phone}`, letterhead.email, letterhead.website].filter(Boolean).join(" · ");
  return {
    "societe.nom": company.name,
    "societe.forme": letterhead.legalForm,
    "societe.capital": /^\d[\d\s]*$/.test(capital) ? `${Number(capital.replace(/\s/g, "")).toLocaleString("fr-FR").replace(/[  ]/g, " ")} MAD` : capital,
    "societe.slogan": letterhead.tagline,
    "societe.ice": company.ice,
    "societe.if": company.if,
    "societe.rc": company.rc,
    "societe.cnss": company.affiliateCnss,
    "societe.patente": company.patente,
    "societe.adresse": company.address,
    "societe.ville": company.city,
    "societe.telephone": letterhead.phone,
    "societe.email": letterhead.email,
    "societe.site_web": letterhead.website,
    "societe.coordonnees": contacts,
    mentions_legales: legal,
    date: today.toLocaleDateString("fr-FR"),
    page: "1",
    pages: "2",
  };
}
