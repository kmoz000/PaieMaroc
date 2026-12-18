// Pure helpers of the HR template editor. No TipTap / pdfjs imports here: this
// module is loaded by the settings page before the editor chunk.

import { assetHtmlAttrs } from "./asset-attrs";

export type Placeholder = { key: string; label: string; example: string; category?: string; block?: boolean };

export type PageSetup = {
  marginTop: number;
  marginRight: number;
  marginBottom: number;
  marginLeft: number;
  landscape: boolean;
  hideHeader: boolean;
  hideFooter: boolean;
  fontFamily: string;
  fontSize: number;
  lineHeight: number;
};

export type DocTemplate = {
  id: string;
  title: string;
  body: string;
  format: string;
  page: PageSetup;
  needsExitDate: boolean;
  builtin: boolean;
  modified: boolean;
};

export type TemplateIssue = { placeholder?: string; message: string };
export type TemplateVersion = { savedAt: string; author: string; title: string; body: string; format: string; page: PageSetup };

export const FONTS = ["Arial", "Helvetica", "Times New Roman", "Georgia", "Courier New"];
export const DEFAULT_MARGIN_MM = 20;

export const DEFAULT_PAGE: PageSetup = {
  marginTop: 0,
  marginRight: 0,
  marginBottom: 0,
  marginLeft: 0,
  landscape: false,
  hideHeader: false,
  hideFooter: false,
  fontFamily: "Helvetica",
  fontSize: 11,
  lineHeight: 1.35,
};

/** Fills a possibly partial page setup with defaults. */
export function normalizePage(page?: Partial<PageSetup> | null): PageSetup {
  const p = { ...DEFAULT_PAGE, ...(page ?? {}) };
  if (!FONTS.includes(p.fontFamily)) p.fontFamily = DEFAULT_PAGE.fontFamily;
  if (!(p.fontSize >= 8 && p.fontSize <= 16)) p.fontSize = DEFAULT_PAGE.fontSize;
  if (!(p.lineHeight >= 1 && p.lineHeight <= 2.5)) p.lineHeight = DEFAULT_PAGE.lineHeight;
  return p;
}

/** Margin in mm, 0 meaning the 20 mm default. */
export const marginMM = (value: number) => (value > 0 ? value : DEFAULT_MARGIN_MM);

export const MM = 96 / 25.4; // px per mm at 100 %
export const PT = 96 / 72; // px per pt

/** Builds a safe template identifier from a title: "Ordre de mission" → "ordre_de_mission". */
export function templateIdFromTitle(title: string) {
  const id = title
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 40);
  return id.length >= 3 ? id : `modele_${id || "perso"}`.slice(0, 40);
}

/** Inserts text at a caret and returns the new value and caret position. */
export function insertAt(value: string, start: number, end: number, text: string) {
  return { value: value.slice(0, start) + text + value.slice(end), caret: start + text.length };
}

/** Placeholder keys used in a body (HTML chips or {{key}} text). */
export function usedPlaceholders(body: string) {
  const keys = [
    ...[...body.matchAll(/data-placeholder\s*=\s*["']\s*([a-z_.]+)\s*["']/gi)].map((m) => m[1]),
    ...[...body.matchAll(/\{\{\s*([a-z_.]+)\s*\}\}/g)].map((m) => m[1]),
  ];
  return [...new Set(keys)];
}

/** Placeholder keys used in a body (HTML or legacy text) that the server does not know. */
export function unknownPlaceholders(body: string, placeholders: Placeholder[]) {
  const known = new Set(placeholders.map((p) => p.key));
  return usedPlaceholders(body).filter((key) => !known.has(key));
}

export function escapeHtml(text: string) {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

/** Mirrors hrdocs.LegacyToHTML: blank-line paragraphs, **bold**, {{key}}. */
export function legacyToHtml(body: string) {
  return body
    .replace(/\r\n/g, "\n")
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean)
    .map((p) => {
      const html = escapeHtml(p)
        .replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>")
        .replace(/\{\{\s*([a-z_.]+)\s*\}\}/g, '<span data-placeholder="$1">{{$1}}</span>')
        .replace(/\n/g, "<br>");
      return `<p style="text-align:justify">${html}</p>`;
    })
    .join("");
}

/** HTML body of any template, converting the legacy plain-text format. */
export function templateHtml(t: Pick<DocTemplate, "body" | "format">) {
  return t.format === "html" ? t.body : legacyToHtml(t.body ?? "");
}

// ---------- CSS value normalisation (same rules as hrdocs.cleanStyle) ----------

export function normalizeColor(value: string | null | undefined): string {
  const v = (value ?? "").trim().toLowerCase();
  if (/^#[0-9a-f]{6}$/.test(v)) return v;
  if (/^#[0-9a-f]{3}$/.test(v)) return `#${v[1]}${v[1]}${v[2]}${v[2]}${v[3]}${v[3]}`;
  const m = v.match(/^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})\s*(?:,\s*([0-9.]+)\s*)?\)$/);
  if (m) {
    if (m[4] !== undefined && Number(m[4]) === 0) return "";
    return `#${[m[1], m[2], m[3]].map((n) => Math.min(255, Number(n)).toString(16).padStart(2, "0")).join("")}`;
  }
  return "";
}

export function normalizeFont(value: string | null | undefined): string {
  const first = (value ?? "").split(",")[0].trim().replace(/^["']|["']$/g, "").trim().toLowerCase();
  return FONTS.find((f) => f.toLowerCase() === first) ?? "";
}

/** Font size in pt (6–48) from "12pt" / "16px", or 0. */
export function parseFontSizePt(value: string | null | undefined): number {
  const m = (value ?? "").trim().toLowerCase().match(/^([0-9]*\.?[0-9]+)\s*(pt|px)$/);
  if (!m) return 0;
  let pt = Number(m[1]);
  if (m[2] === "px") pt = pt * 0.75;
  pt = Math.round(pt * 2) / 2;
  return pt >= 6 && pt <= 48 ? pt : 0;
}

function parsePx(value: string) {
  const m = value.trim().toLowerCase().match(/^([0-9]*\.?[0-9]+)\s*(px)?$/);
  return m ? Number(m[1]) : 0;
}

const BLOCK_STYLE_TAGS = new Set(["p", "h1", "h2", "h3", "li", "td", "th"]);

/** Keeps the allowed CSS declarations of an element, normalised. */
export function cleanStyle(style: string, tag: string): string {
  const block = BLOCK_STYLE_TAGS.has(tag);
  const out: string[] = [];
  const seen = new Set<string>();
  for (const declaration of style.split(";")) {
    const idx = declaration.indexOf(":");
    if (idx < 0) continue;
    const name = declaration.slice(0, idx).trim().toLowerCase();
    const value = declaration.slice(idx + 1).replace(/!important/i, "").trim();
    if (seen.has(name) || /[\\<>{}`]/.test(value) || /url\(|expression/i.test(value)) continue;
    let clean = "";
    switch (name) {
      case "text-align":
        if (block && ["left", "center", "right", "justify"].includes(value.toLowerCase())) clean = value.toLowerCase();
        break;
      case "font-family": {
        const font = tag !== "img" ? normalizeFont(value) : "";
        if (font) clean = font.includes(" ") ? `'${font}'` : font;
        break;
      }
      case "font-size": {
        const pt = tag !== "img" ? parseFontSizePt(value) : 0;
        if (pt) clean = `${pt}pt`;
        break;
      }
      case "color":
      case "background-color":
        if (tag !== "img") clean = normalizeColor(value);
        break;
      case "line-height": {
        const f = Number(value);
        if (block && value !== "" && f >= 0.8 && f <= 3) clean = String(Math.round(f * 100) / 100);
        break;
      }
      case "margin-left": {
        const px = parsePx(value);
        if (block && px > 0 && px <= 400) clean = `${Math.round(px)}px`;
        break;
      }
      case "width": {
        const px = parsePx(value);
        if (tag === "img" && px > 0) clean = `${Math.min(700, Math.round(px))}px`;
        break;
      }
    }
    if (clean) {
      seen.add(name);
      out.push(`${name}:${clean}`);
    }
  }
  return out.join(";");
}

// ---------- storage serialiser ----------

export const MAX_IMAGE_BYTES = 600 * 1024;

const DROPPED = new Set([
  "script", "style", "iframe", "object", "embed", "svg", "math", "template", "head", "title", "noscript", "form",
  "input", "button", "select", "textarea", "link", "meta", "base", "frame", "frameset", "applet", "audio", "video",
  "canvas", "colgroup", "col",
]);
const RENAME: Record<string, string> = {
  b: "strong", i: "em", strike: "s", del: "s", thead: "tbody", tfoot: "tbody", h4: "h3", h5: "h3", h6: "h3",
  blockquote: "p", pre: "p", section: "p", article: "p", header: "p", footer: "p",
  mark: "span", font: "span", sub: "span", sup: "span", small: "span", code: "span", label: "span",
};
const KEPT = new Set(["p", "h1", "h2", "h3", "li", "ul", "ol", "table", "tbody", "tr", "td", "th", "strong", "em", "u", "s", "span"]);

/** Decoded byte size of a base64 data URL. */
export function dataUrlBytes(src: string) {
  const comma = src.indexOf(",");
  const b64 = src.slice(comma + 1).replace(/\s/g, "");
  return Math.floor((b64.length * 3) / 4) - (b64.endsWith("==") ? 2 : b64.endsWith("=") ? 1 : 0);
}

export function isAllowedImageSrc(src: string) {
  return /^data:image\/(png|jpeg|jpg);base64,/i.test(src) && dataUrlBytes(src) <= MAX_IMAGE_BYTES;
}

function parseFragment(html: string): HTMLElement {
  const doc = new DOMParser().parseFromString(`<!doctype html><html><body>${html}</body></html>`, "text/html");
  return doc.body;
}

type Out = { html: string };

function serializeChildren(node: Node, out: Out) {
  node.childNodes.forEach((child) => serializeNode(child, out));
}

function serializeNode(node: Node, out: Out) {
  if (node.nodeType === Node.TEXT_NODE) {
    out.html += escapeHtml(node.textContent ?? "");
    return;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return;
  const el = node as HTMLElement;
  const source = el.tagName.toLowerCase();
  if (DROPPED.has(source)) return;
  const tag = RENAME[source] ?? source;
  if (tag === "div") {
    if (el.hasAttribute("data-page-break") || /page-break/.test(el.className)) out.html += '<div data-page-break="true"></div>';
    else if (el.hasAttribute("data-doc-asset")) {
      const kind = el.getAttribute("data-doc-asset");
      if (kind === "cachet" || kind === "signature") {
        const attrs = assetHtmlAttrs({
          kind,
          signatory: el.getAttribute("data-signatory") ?? "",
          widthMm: el.getAttribute("data-width-mm") ?? "",
          align: el.getAttribute("data-align") as never,
          withCachet: el.getAttribute("data-with-cachet") === "true",
          caption: el.getAttribute("data-caption") === "true",
        } as never);
        out.html += `<div ${Object.entries(attrs).map(([k, v]) => `${k}="${escapeHtml(v)}"`).join(" ")}></div>`;
      }
    } else serializeChildren(el, out);
    return;
  }
  if (tag === "br" || tag === "hr") {
    out.html += `<${tag}>`;
    return;
  }
  if (tag === "img") {
    const width = cleanStyle(`width:${el.style.width || el.getAttribute("width") || ""}`, "img");
    const style = width ? ` style="${width}"` : "";
    if (el.getAttribute("data-logo") === "company") out.html += `<img data-logo="company"${style}>`;
    else {
      const src = el.getAttribute("src") ?? "";
      if (isAllowedImageSrc(src)) out.html += `<img src="${escapeHtml(src)}"${style}>`;
    }
    return;
  }
  if (!KEPT.has(tag)) {
    serializeChildren(el, out);
    return;
  }
  let styleText = el.getAttribute("style") ?? "";
  if (source === "mark" && !/background/.test(styleText)) styleText += `;background-color:${el.getAttribute("data-color") || "#fff176"}`;
  if (source === "font" && el.getAttribute("color")) styleText += `;color:${el.getAttribute("color")}`;
  const style = cleanStyle(styleText, tag);
  if (tag === "span") {
    const key = (el.getAttribute("data-placeholder") ?? "").trim();
    if (el.hasAttribute("data-placeholder")) {
      if (/^[a-z_.]{2,40}$/.test(key)) out.html += `<span data-placeholder="${key}"${style ? ` style="${style}"` : ""}>{{${key}}}</span>`;
      return;
    }
    if (!style) {
      serializeChildren(el, out);
      return;
    }
  }
  if (tag === "table") {
    const borders = el.getAttribute("data-borders") === "none" ? ' data-borders="none"' : "";
    out.html += style ? `<table${borders} style="${style}"><tbody>` : `<table${borders}><tbody>`;
    const rows: HTMLElement[] = [];
    const collect = (n: Element) => {
      for (const c of Array.from(n.children)) {
        const t = c.tagName.toLowerCase();
        if (t === "tr") rows.push(c as HTMLElement);
        else if (["tbody", "thead", "tfoot"].includes(t)) collect(c);
      }
    };
    collect(el);
    for (const row of rows) {
      out.html += "<tr>";
      for (const cell of Array.from(row.children)) {
        const ct = cell.tagName.toLowerCase();
        if (ct !== "td" && ct !== "th") continue;
        serializeNode(cell, out);
      }
      out.html += "</tr>";
    }
    out.html += "</tbody></table>";
    return;
  }
  let attrs = style ? ` style="${style}"` : "";
  if (tag === "td" || tag === "th") {
    const span = Number(el.getAttribute("colspan"));
    if (Number.isInteger(span) && span > 1 && span <= 20) attrs += ` colspan="${span}"`;
  }
  out.html += `<${tag}${attrs}>`;
  serializeChildren(el, out);
  out.html += `</${tag}>`;
}

/** Converts editor (or any) HTML to the storage allowlist understood by hrdocs.SanitizeHTML. */
export function toStorageHtml(html: string): string {
  const out: Out = { html: "" };
  serializeChildren(parseFragment(html), out);
  return out.html;
}

/** Turns literal {{key}} text into placeholder chips so the editor shows them as fields. */
export function textToChips(html: string): string {
  if (!/\{\{/.test(html)) return html;
  const body = parseFragment(html);
  const walker = body.ownerDocument.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  const targets: Text[] = [];
  while (walker.nextNode()) {
    const t = walker.currentNode as Text;
    if (/\{\{\s*[a-z_.]+\s*\}\}/.test(t.data) && !t.parentElement?.closest("[data-placeholder]")) targets.push(t);
  }
  for (const t of targets) {
    const frag = body.ownerDocument.createDocumentFragment();
    let last = 0;
    for (const m of t.data.matchAll(/\{\{\s*([a-z_.]+)\s*\}\}/g)) {
      frag.append(t.data.slice(last, m.index));
      const span = body.ownerDocument.createElement("span");
      span.setAttribute("data-placeholder", m[1]);
      span.textContent = `{{${m[1]}}}`;
      frag.append(span);
      last = (m.index ?? 0) + m[0].length;
    }
    frag.append(t.data.slice(last));
    t.replaceWith(frag);
  }
  return body.innerHTML;
}

export function countWords(text: string) {
  return (text.match(/[\p{L}\p{N}][\p{L}\p{N}'’.-]*/gu) ?? []).length;
}

// ---------- pagination ----------

export type PageGeometry = {
  /** Content height of pages 2+ (px). */
  contentHeight: number;
  /** Content height of page 1 (px, shorter when the letterhead is shown). */
  firstContentHeight: number;
  /** Distance between the end of one content area and the start of the next (px). */
  gap: number;
};
export type LayoutBox = { top: number; height: number; breakAfter?: boolean };

/** Start (in content coordinates) of the content area of page k. */
export function pageStart(k: number, g: PageGeometry) {
  return k === 0 ? 0 : g.firstContentHeight + g.gap + (k - 1) * (g.contentHeight + g.gap);
}
export function pageEnd(k: number, g: PageGeometry) {
  return pageStart(k, g) + (k === 0 ? g.firstContentHeight : g.contentHeight);
}

/**
 * Computes the extra space to push before each block so no block crosses a page
 * boundary (blocks taller than a page overflow) and forced breaks start a new page.
 * Input boxes are in natural (unpushed) content coordinates.
 */
export function paginate(boxes: LayoutBox[], g: PageGeometry): { spacers: number[]; pages: number; pageOf: number[] } {
  const spacers = boxes.map(() => 0);
  const pageOf = boxes.map(() => 0);
  if (!(g.contentHeight > 0) || !(g.firstContentHeight > 0)) return { spacers, pages: 1, pageOf };
  let shift = 0;
  let page = 0;
  let forceNext = false;
  boxes.forEach((box, i) => {
    let top = box.top + shift;
    const push = () => {
      const target = pageStart(page + 1, g);
      const extra = Math.max(0, target - top);
      spacers[i] += extra;
      shift += extra;
      top += extra;
      page += 1;
    };
    if (forceNext) {
      push();
      forceNext = false;
    }
    while (top >= pageEnd(page, g) - 0.5) push();
    if (top + box.height > pageEnd(page, g) + 0.5 && top > pageStart(page, g) + 0.5) push();
    pageOf[i] = page;
    let bottom = top + box.height;
    while (bottom > pageEnd(page, g) + 0.5) {
      page += 1; // oversized block overflows onto the next page(s)
      bottom = Math.max(bottom, pageStart(page, g));
    }
    if (box.breakAfter) forceNext = true;
  });
  if (forceNext) page += 1;
  return { spacers, pages: page + 1, pageOf };
}
