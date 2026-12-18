// Stamp (« cachet ») and signature blocks of the template editor. They
// reference the letterhead assets by id; hrdocs renders the same layout in the
// PDF (render.go signoffLayout / pdf.go signoff). Serialised as
//   <div data-doc-asset="cachet|signature" data-width-mm data-align
//        data-signatory data-with-cachet="true" data-caption="true"></div>
import { Node } from "@tiptap/core";
import {
  assetHtmlAttrs,
  assetLabel,
  boxFor,
  defaultWidthMm,
  normalizeAttrs,
  resolveAsset,
  signoffLayout,
  type AssetKind,
  type AssetSource,
  type DocAssetAttrs,
} from "./asset-attrs";
import { MM } from "./helpers";

export * from "./asset-attrs";

declare module "@tiptap/core" {
  interface Commands<ReturnType> {
    docAsset: {
      insertDocAsset: (
        attrs: Partial<DocAssetAttrs> & { kind: AssetKind },
      ) => ReturnType;
      updateDocAsset: (attrs: Partial<DocAssetAttrs>) => ReturnType;
    };
  }
}

function loadSize(src: string): Promise<{ w: number; h: number } | null> {
  if (!src) return Promise.resolve(null);
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => resolve({ w: img.naturalWidth, h: img.naturalHeight });
    img.onerror = () => resolve(null);
    img.src = src;
  });
}

const png = (b64: string) => `data:image/png;base64,${b64}`;

// Node views repaint when the letterhead (assets) loads or changes.
const views = new Set<() => void>();
export function refreshAssetViews() {
  views.forEach((repaint) => repaint());
}

export async function paintAsset(
  dom: HTMLElement,
  a: DocAssetAttrs,
  source: AssetSource,
) {
  const r = resolveAsset(a, source);
  const [sigSize, stampSize] = await Promise.all([
    loadSize(r.signature && png(r.signature)),
    loadSize(r.stamp && png(r.stamp)),
  ]);
  const layout = signoffLayout(
    boxFor(sigSize, r.signatureMm),
    boxFor(stampSize, r.stampMm),
  );
  dom.replaceChildren();
  dom.className = `wd-asset wd-asset-${a.align}`;
  dom.title = assetLabel(a, source);
  if (layout.width > 0) {
    const group = document.createElement("div");
    group.className = "wd-asset-group";
    group.style.width = `${layout.width * MM}px`;
    group.style.height = `${layout.height * MM}px`;
    for (const [box, b64, alt] of [
      [layout.sig, r.signature, "Signature"],
      [layout.stamp, r.stamp, "Cachet"],
    ] as const) {
      if (!box.w) continue;
      const img = document.createElement("img");
      img.alt = alt;
      img.src = png(b64);
      img.draggable = false;
      Object.assign(img.style, {
        left: `${box.x * MM}px`,
        top: `${box.y * MM}px`,
        width: `${box.w * MM}px`,
        height: `${box.h * MM}px`,
      });
      group.append(img);
    }
    dom.append(group);
  }
  if (r.name || r.title || r.fromDocument) {
    const caption = document.createElement("div");
    caption.className = "wd-asset-caption";
    const name = document.createElement("strong");
    name.textContent = r.fromDocument ? "Nom du signataire" : r.name;
    caption.append(name);
    const title = r.fromDocument ? "Qualité (saisis à la génération)" : r.title;
    if (title) {
      const line = document.createElement("div");
      line.textContent = title;
      caption.append(line);
    }
    dom.append(caption);
  }
  if (layout.width === 0 && !r.name && !r.title && !r.fromDocument) {
    const missing = document.createElement("div");
    missing.className = "wd-asset-missing";
    missing.textContent =
      "Cachet non configuré : rien ne sera imprimé (Paramètres société › En-tête des documents)";
    dom.append(missing);
  } else if (a.kind === "signature" && !r.signature) {
    const note = document.createElement("div");
    note.className = "wd-asset-note";
    note.textContent = r.known
      ? "Pas d'image de signature : seul le texte sera imprimé"
      : "Signataire supprimé : le signataire du document sera imprimé";
    dom.append(note);
  }
}

export const DocAsset = Node.create<{ source: () => AssetSource }>({
  name: "docAsset",
  group: "block",
  atom: true,
  selectable: true,
  draggable: true,
  addOptions() {
    return { source: () => ({ stampPng: "", signatories: [] }) };
  },
  addAttributes() {
    const data = (name: string) => (el: HTMLElement) => el.getAttribute(name);
    return {
      kind: {
        default: "cachet",
        parseHTML: (el) =>
          el.getAttribute("data-doc-asset") === "signature"
            ? "signature"
            : "cachet",
        renderHTML: () => ({}),
      },
      signatory: {
        default: "",
        parseHTML: (el) => data("data-signatory")(el) ?? "",
        renderHTML: () => ({}),
      },
      widthMm: {
        default: 40,
        parseHTML: (el) => Number(el.getAttribute("data-width-mm")) || null,
        renderHTML: () => ({}),
      },
      align: {
        default: "left",
        parseHTML: (el) =>
          ["center", "right"].includes(el.getAttribute("data-align") ?? "")
            ? el.getAttribute("data-align")
            : "left",
        renderHTML: () => ({}),
      },
      withCachet: {
        default: false,
        parseHTML: (el) => el.getAttribute("data-with-cachet") === "true",
        renderHTML: () => ({}),
      },
      caption: {
        default: false,
        parseHTML: (el) => el.getAttribute("data-caption") === "true",
        renderHTML: () => ({}),
      },
    };
  },
  parseHTML() {
    return [{ tag: "div[data-doc-asset]", priority: 60 }];
  },
  renderHTML({ node }) {
    return ["div", assetHtmlAttrs(node.attrs as DocAssetAttrs)];
  },
  addNodeView() {
    return ({ node: initial }) => {
      let node = initial;
      const dom = document.createElement("div");
      dom.contentEditable = "false";
      dom.setAttribute("data-doc-asset", node.attrs.kind);
      const repaint = () =>
        void paintAsset(dom, normalizeAttrs(node.attrs), this.options.source());
      views.add(repaint);
      repaint();
      return {
        dom,
        update: (next) => {
          if (next.type !== node.type) return false;
          node = next;
          repaint();
          return true;
        },
        destroy: () => views.delete(repaint),
      };
    };
  },
  addCommands() {
    return {
      insertDocAsset:
        (attrs) =>
        ({ chain }) =>
          chain()
            .focus()
            .insertContent({
              type: this.name,
              attrs: normalizeAttrs({
                widthMm: defaultWidthMm(attrs.kind),
                ...attrs,
              }),
            })
            .run(),
      updateDocAsset:
        (attrs) =>
        ({ commands }) =>
          commands.updateAttributes(this.name, attrs),
    };
  },
});
