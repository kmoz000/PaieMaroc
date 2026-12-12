// Converts a Word document (rendered to DOM by docx-preview) into the template
// HTML subset. The converter is a pure function on a DOM tree so it can be unit
// tested; importDocx() does the rendering.
import { MAX_IMAGE_BYTES, dataUrlBytes, escapeHtml, textToChips, toStorageHtml } from "./helpers";

export type ConvertResult = { html: string; warnings: string[] };

type Inline = { bold: boolean; italic: boolean; underline: boolean; strike: boolean };

const SKIP = new Set(["script", "style", "head", "title", "meta", "link", "noscript", "template", "iframe", "object", "embed", "canvas", "audio", "video"]);
const BLOCKS = new Set(["p", "h1", "h2", "h3", "h4", "h5", "h6", "div", "section", "article", "ul", "ol", "li", "table", "blockquote", "pre", "header", "footer", "hr"]);

type StyleReader = (el: Element) => CSSStyleDeclaration | null;

function defaultReader(el: Element): CSSStyleDeclaration | null {
  const view = el.ownerDocument?.defaultView;
  if (el.isConnected && view?.getComputedStyle) {
    try {
      return view.getComputedStyle(el);
    } catch {
      /* fall through */
    }
  }
  return (el as HTMLElement).style ?? null;
}

function headingLevel(el: Element): number {
  const tag = el.tagName.toLowerCase();
  const m = tag.match(/^h([1-6])$/);
  if (m) return Math.min(3, Number(m[1]));
  const cls = typeof el.className === "string" ? el.className : "";
  const c = cls.match(/(?:heading|titre)[-_ ]?([1-6])\b/i);
  if (c) return Math.min(3, Number(c[1]));
  if (/(?:^|[\s_])(title|titre)(?:$|\s)/i.test(cls)) return 1;
  return 0;
}

function listInfo(el: Element, read: StyleReader): { level: number; ordered: boolean } | null {
  const cls = typeof el.className === "string" ? el.className : "";
  const m = cls.match(/docx-num-(\d+)-(\d+)/);
  if (!m) return null;
  let ordered = false;
  if (el.isConnected) try {
    const before = el.ownerDocument?.defaultView?.getComputedStyle(el, "::before")?.content ?? "";
    ordered = /counter|\d/.test(before);
  } catch {
    ordered = false;
  }
  void read;
  return { level: Number(m[2]), ordered };
}

function alignOf(el: Element, read: StyleReader) {
  const s = read(el);
  const a = (s?.textAlign || (el as HTMLElement).style?.textAlign || el.getAttribute("align") || "").toLowerCase();
  if (a === "start") return "";
  if (["center", "right", "justify"].includes(a)) return a;
  return "";
}

export function convertDocxDom(root: Element, read: StyleReader = defaultReader): ConvertResult {
  const warnings = new Set<string>();
  const out: string[] = [];
  // Pending list items: flushed into nested <ul>/<ol>.
  let listItems: { level: number; ordered: boolean; html: string }[] = [];

  const flushList = () => {
    if (!listItems.length) return;
    let html = "";
    const stack: string[] = [];
    for (const item of listItems) {
      const tag = item.ordered ? "ol" : "ul";
      while (stack.length > item.level + 1) html += `</li></${stack.pop()}>`;
      if (stack.length === item.level + 1) html += "</li>";
      while (stack.length < item.level + 1) {
        html += `<${tag}>`;
        stack.push(tag);
      }
      html += `<li><p>${item.html}</p>`;
    }
    while (stack.length) html += `</li></${stack.pop()}>`;
    out.push(html);
    listItems = [];
  };

  const inlineState = (el: Element, parent: Inline): Inline => {
    const tag = el.tagName.toLowerCase();
    const s = read(el);
    const weight = s?.fontWeight ?? "";
    const deco = `${s?.textDecorationLine ?? ""} ${s?.textDecoration ?? ""}`;
    return {
      bold: parent.bold || tag === "b" || tag === "strong" || weight === "bold" || Number(weight) >= 600,
      italic: parent.italic || tag === "i" || tag === "em" || s?.fontStyle === "italic",
      underline: parent.underline || tag === "u" || /underline/.test(deco),
      strike: parent.strike || tag === "s" || tag === "strike" || tag === "del" || /line-through/.test(deco),
    };
  };

  const wrap = (html: string, state: Inline, parent: Inline) => {
    if (!html) return html;
    if (state.strike && !parent.strike) html = `<s>${html}</s>`;
    if (state.underline && !parent.underline) html = `<u>${html}</u>`;
    if (state.italic && !parent.italic) html = `<em>${html}</em>`;
    if (state.bold && !parent.bold) html = `<strong>${html}</strong>`;
    return html;
  };

  const image = (el: Element) => {
    const src = el.getAttribute("src") ?? "";
    if (!/^data:image\/(png|jpeg|jpg);base64,/i.test(src)) {
      warnings.add("Images dans un format non pris en charge (seuls PNG et JPEG sont conservés)");
      return "";
    }
    if (dataUrlBytes(src) > MAX_IMAGE_BYTES) {
      warnings.add("Images de plus de 600 Ko");
      return "";
    }
    const width = Math.round(parseFloat((el as HTMLElement).style?.width || el.getAttribute("width") || "")) || 0;
    return `<img src="${escapeHtml(src)}"${width > 0 ? ` style="width:${Math.min(700, width)}px"` : ""}>`;
  };

  const inline = (node: Node, parent: Inline): string => {
    if (node.nodeType === Node.TEXT_NODE) return escapeHtml((node.textContent ?? "").replace(/\s+/g, " "));
    if (node.nodeType !== Node.ELEMENT_NODE) return "";
    const el = node as Element;
    const tag = el.tagName.toLowerCase();
    if (SKIP.has(tag)) return "";
    if (tag === "br") return "<br>";
    if (tag === "img") return image(el);
    if (tag === "svg") {
      warnings.add("Formes et dessins");
      return "";
    }
    if (tag === "sup" || tag === "sub") warnings.add("Exposants / indices (convertis en texte normal)");
    if (tag === "a" && el.getAttribute("href")?.startsWith("#")) warnings.add("Renvois et champs Word");
    const state = inlineState(el, parent);
    let html = "";
    el.childNodes.forEach((c) => (html += inline(c, state)));
    return wrap(html, state, parent);
  };

  const none: Inline = { bold: false, italic: false, underline: false, strike: false };

  const blockInline = (el: Element, heading = false) => {
    // Inherited state of the block itself (e.g. a bold paragraph style) applies to its runs;
    // headings are bold already.
    const base = heading ? { ...none, bold: true } : none;
    const state = inlineState(el, base);
    let html = "";
    el.childNodes.forEach((c) => (html += inline(c, state)));
    return wrap(html.trim(), state, base);
  };

  const paragraph = (el: Element) => {
    const list = listInfo(el, read);
    const level = list ? 0 : headingLevel(el);
    const content = blockInline(el, level > 0);
    if (list) {
      listItems.push({ ...list, html: content });
      return;
    }
    flushList();
    const align = alignOf(el, read);
    const style = align ? ` style="text-align:${align}"` : "";
    const tag = level ? `h${level}` : "p";
    out.push(`<${tag}${style}>${content}</${tag}>`);
  };

  const table = (el: Element) => {
    flushList();
    const rows = Array.from(el.querySelectorAll("tr")).filter((tr) => tr.closest("table") === el);
    let html = "<table><tbody>";
    for (const tr of rows) {
      html += "<tr>";
      for (const cell of Array.from(tr.children)) {
        const tag = cell.tagName.toLowerCase();
        if (tag !== "td" && tag !== "th") continue;
        if (Number(cell.getAttribute("rowspan")) > 1) warnings.add("Cellules fusionnées verticalement");
        if (cell.querySelector("table")) warnings.add("Tableaux imbriqués");
        const span = Number(cell.getAttribute("colspan"));
        const colspan = span > 1 && span <= 20 ? ` colspan="${span}"` : "";
        const sub = convertDocxDom(cell, read);
        sub.warnings.forEach((w) => warnings.add(w));
        html += `<${tag}${colspan}>${sub.html || "<p></p>"}</${tag}>`;
      }
      html += "</tr>";
    }
    out.push(`${html}</tbody></table>`);
  };

  const walk = (el: Element) => {
    for (const child of Array.from(el.childNodes)) {
      if (child.nodeType === Node.TEXT_NODE) {
        const text = (child.textContent ?? "").trim();
        if (text) {
          flushList();
          out.push(`<p>${escapeHtml(text)}</p>`);
        }
        continue;
      }
      if (child.nodeType !== Node.ELEMENT_NODE) continue;
      const c = child as Element;
      const tag = c.tagName.toLowerCase();
      const cls = typeof c.className === "string" ? c.className : "";
      if (SKIP.has(tag)) continue;
      if (tag === "header" || /docx-header|docx-footer/.test(cls) || tag === "footer") {
        warnings.add("En-têtes et pieds de page Word (remplacés par l'en-tête de la société)");
        continue;
      }
      if (/docx-footnote|docx-endnote|footnotes|endnotes/.test(cls) || tag === "aside") {
        warnings.add("Notes de bas de page");
        continue;
      }
      if (tag === "svg") {
        warnings.add("Formes et dessins");
        continue;
      }
      if (/textbox|docx-shape/i.test(cls)) {
        warnings.add("Zones de texte et formes");
      }
      const s = read(c);
      if (s && Number(s.columnCount) > 1) warnings.add("Colonnes multiples");
      if (tag === "table") table(c);
      else if (tag === "ul" || tag === "ol") {
        flushList();
        const items = (list: Element, level: number) => {
          for (const li of Array.from(list.children)) {
            if (li.tagName.toLowerCase() !== "li") continue;
            const clone = li.cloneNode(true) as Element;
            clone.querySelectorAll("ul,ol").forEach((n) => n.remove());
            listItems.push({ level, ordered: list.tagName.toLowerCase() === "ol", html: blockInline(clone) });
            li.querySelectorAll(":scope > ul, :scope > ol").forEach((sub) => items(sub, level + 1));
          }
        };
        items(c, 0);
        flushList();
      } else if (tag === "hr") {
        flushList();
        out.push("<hr>");
      } else if (tag === "img") {
        flushList();
        const img = image(c);
        if (img) out.push(`<p>${img}</p>`);
      } else if (/^(p|h[1-6]|li|blockquote|pre)$/.test(tag)) {
        if (Array.from(c.children).some((k) => BLOCKS.has(k.tagName.toLowerCase()))) walk(c);
        else paragraph(c);
      } else if (BLOCKS.has(tag) || tag === "section" || tag === "article" || tag === "main" || tag === "body") {
        if (/docx-page-break|page-break/.test(cls)) {
          flushList();
          out.push('<div data-page-break="true"></div>');
          continue;
        }
        const hasBlock = Array.from(c.children).some((k) => BLOCKS.has(k.tagName.toLowerCase()));
        if (hasBlock) walk(c);
        else if ((c.textContent ?? "").trim() || c.querySelector("img")) paragraph(c);
      } else {
        // Loose inline content at block level.
        const html = inline(c, none).trim();
        if (html) {
          flushList();
          out.push(`<p>${html}</p>`);
        }
      }
    }
  };

  walk(root);
  flushList();
  return { html: textToChips(toStorageHtml(out.join(""))), warnings: [...warnings] };
}

/** Renders a .docx with docx-preview off-screen and converts it. */
export async function importDocx(file: File): Promise<ConvertResult> {
  const { renderAsync } = await import("docx-preview");
  const host = document.createElement("div");
  host.style.cssText = "position:fixed;left:-100000px;top:0;width:900px;background:#fff";
  const styles = document.createElement("div");
  document.body.appendChild(host);
  document.body.appendChild(styles);
  try {
    await renderAsync(await file.arrayBuffer(), host, styles, {
      inWrapper: false,
      ignoreWidth: true,
      ignoreHeight: true,
      breakPages: true,
      renderHeaders: true,
      renderFooters: true,
      renderFootnotes: true,
      renderEndnotes: true,
      useBase64URL: true,
      experimental: false,
    });
    const sections = Array.from(host.querySelectorAll("section.docx"));
    if (!sections.length) throw new Error("Ce document Word n'a produit aucun contenu lisible.");
    const parts: ConvertResult[] = sections.map((s) => convertDocxDom(s));
    const html = parts.map((p) => p.html).join('<div data-page-break="true"></div>');
    const warnings = [...new Set(parts.flatMap((p) => p.warnings))];
    if (host.querySelector("header")) warnings.push("En-têtes et pieds de page Word (remplacés par l'en-tête de la société)");
    return { html, warnings: [...new Set(warnings)] };
  } finally {
    host.remove();
    styles.remove();
  }
}
