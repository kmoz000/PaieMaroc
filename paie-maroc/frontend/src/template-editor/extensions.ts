// TipTap extensions of the template editor. Every attribute renders only CSS
// that hrdocs.SanitizeHTML keeps (see helpers.cleanStyle).
import { Extension, Node, mergeAttributes } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import TextAlign from "@tiptap/extension-text-align";
import { TextStyle } from "@tiptap/extension-text-style";
import { Table, TableCell, TableHeader, TableRow } from "@tiptap/extension-table";
import Image from "@tiptap/extension-image";
import { NodeSelection, Plugin, PluginKey, type EditorState, type Transaction } from "@tiptap/pm/state";
import { Decoration, DecorationSet, type EditorView } from "@tiptap/pm/view";
import type { Node as PMNode } from "@tiptap/pm/model";
import { CellSelection } from "@tiptap/pm/tables";
import { normalizeColor, normalizeFont, paginate, parseFontSizePt, type LayoutBox, type PageGeometry } from "./helpers";
import { DocAsset, type AssetSource } from "./doc-assets";
import { t as i18nT } from "../i18n";

declare module "@tiptap/core" {
  interface Commands<ReturnType> {
    wordStyle: {
      setStyleAttr: (name: "fontFamily" | "fontSize" | "color" | "backgroundColor", value: string | null) => ReturnType;
      setLineHeight: (value: number | null) => ReturnType;
      indent: () => ReturnType;
      outdent: () => ReturnType;
    };
    templateField: {
      insertField: (key: string, block: boolean) => ReturnType;
    };
    pageBreak: {
      insertPageBreak: () => ReturnType;
    };
  }
}

// ---------- text style attributes (span style) ----------

export const WordTextStyle = Extension.create({
  name: "wordStyle",
  addGlobalAttributes() {
    return [
      {
        types: ["textStyle"],
        attributes: {
          fontFamily: {
            default: null,
            parseHTML: (el) => normalizeFont(el.style.fontFamily) || null,
            renderHTML: (a) => (a.fontFamily ? { style: `font-family: '${a.fontFamily}'` } : {}),
          },
          fontSize: {
            default: null,
            parseHTML: (el) => parseFontSizePt(el.style.fontSize) || null,
            renderHTML: (a) => (a.fontSize ? { style: `font-size: ${a.fontSize}pt` } : {}),
          },
          color: {
            default: null,
            parseHTML: (el) => normalizeColor(el.style.color) || null,
            renderHTML: (a) => (a.color ? { style: `color: ${a.color}` } : {}),
          },
          backgroundColor: {
            default: null,
            parseHTML: (el) => normalizeColor(el.style.backgroundColor) || null,
            renderHTML: (a) => (a.backgroundColor ? { style: `background-color: ${a.backgroundColor}` } : {}),
          },
        },
      },
      {
        types: ["paragraph", "heading"],
        attributes: {
          lineHeight: {
            default: null,
            parseHTML: (el) => {
              const v = Number(el.style.lineHeight);
              return el.style.lineHeight && v >= 0.8 && v <= 3 ? v : null;
            },
            renderHTML: (a) => (a.lineHeight ? { style: `line-height: ${a.lineHeight}` } : {}),
          },
          indent: {
            default: 0,
            parseHTML: (el) => {
              const px = parseFloat(el.style.marginLeft);
              return px > 0 ? Math.min(400, Math.round(px)) : 0;
            },
            renderHTML: (a) => (a.indent ? { style: `margin-left: ${a.indent}px` } : {}),
          },
        },
      },
    ];
  },
  addCommands() {
    const blockUpdate = (fn: (attrs: Record<string, unknown>) => Record<string, unknown>) =>
      ({ tr, state, dispatch }: { tr: Transaction; state: EditorState; dispatch?: (tr: Transaction) => void }) => {
        const { from, to } = state.selection;
        let changed = false;
        state.doc.nodesBetween(from, to, (node, pos) => {
          if (node.type.name === "paragraph" || node.type.name === "heading") {
            tr.setNodeMarkup(pos, undefined, { ...node.attrs, ...fn(node.attrs) });
            changed = true;
          }
        });
        if (changed && dispatch) dispatch(tr);
        return changed;
      };
    return {
      setStyleAttr:
        (name, value) =>
        ({ chain }) => {
          if (value === null || value === "") return chain().setMark("textStyle", { [name]: null }).removeEmptyTextStyle().run();
          return chain().setMark("textStyle", { [name]: value }).run();
        },
      setLineHeight: (value) => blockUpdate(() => ({ lineHeight: value })),
      indent:
        () =>
        ({ editor, commands }) => {
          if (editor.isActive("listItem")) return commands.sinkListItem("listItem");
          return blockUpdate((a) => ({ indent: Math.min(400, (Number(a.indent) || 0) + 24) }))({
            tr: editor.state.tr,
            state: editor.state,
            dispatch: (tr) => editor.view.dispatch(tr),
          });
        },
      outdent:
        () =>
        ({ editor, commands }) => {
          if (editor.isActive("listItem")) return commands.liftListItem("listItem");
          return blockUpdate((a) => ({ indent: Math.max(0, (Number(a.indent) || 0) - 24) }))({
            tr: editor.state.tr,
            state: editor.state,
            dispatch: (tr) => editor.view.dispatch(tr),
          });
        },
    };
  },
  addKeyboardShortcuts() {
    return {
      "Mod-e": () => this.editor.commands.setTextAlign("center"),
      "Mod-l": () => this.editor.commands.setTextAlign("left"),
      "Mod-r": () => this.editor.commands.setTextAlign("right"),
      "Mod-j": () => this.editor.commands.setTextAlign("justify"),
      "Mod-y": () => this.editor.commands.redo(),
      Tab: () => (this.editor.isActive("listItem") ? this.editor.commands.sinkListItem("listItem") : false),
    };
  },
});

// ---------- placeholder chip ----------

export type FieldInfo = { label: string; example: string; block: boolean; known: boolean };
export type FieldContext = { info: (key: string) => FieldInfo; showExamples: () => boolean };

export function paintChip(dom: HTMLElement, key: string, ctx: FieldContext) {
  const info = ctx.info(key);
  dom.textContent = info.known ? (ctx.showExamples() ? info.example || info.label : info.label) : `{{${key}}}`;
  dom.className = `wd-chip${info.block ? " wd-chip-block" : ""}${info.known ? "" : " wd-chip-unknown"}`;
  dom.title = info.known ? `{{${key}}} — ${info.label}` : `Champ inconnu : {{${key}}}`;
}

export const TemplateField = Node.create<{ context: FieldContext }>({
  name: "templateField",
  group: "inline",
  inline: true,
  atom: true,
  selectable: true,
  draggable: false,
  addOptions() {
    return { context: { info: (key) => ({ label: key, example: "", block: false, known: false }), showExamples: () => false } };
  },
  addAttributes() {
    return {
      key: {
        default: "",
        parseHTML: (el) => (el.getAttribute("data-placeholder") ?? "").trim(),
        renderHTML: (a) => ({ "data-placeholder": a.key }),
      },
    };
  },
  parseHTML() {
    return [{ tag: "span[data-placeholder]", priority: 100 }];
  },
  renderHTML({ node, HTMLAttributes }) {
    return ["span", mergeAttributes(HTMLAttributes), `{{${node.attrs.key}}}`];
  },
  renderText({ node }) {
    return `{{${node.attrs.key}}}`;
  },
  addNodeView() {
    return ({ node }) => {
      const dom = document.createElement("span");
      dom.contentEditable = "false";
      dom.dataset.chipKey = node.attrs.key;
      paintChip(dom, node.attrs.key, this.options.context);
      return { dom };
    };
  },
  addCommands() {
    return {
      insertField:
        (key, block) =>
        ({ chain, state }) => {
          const field = { type: this.name, attrs: { key } };
          if (!block) return chain().focus().insertContent(field).run();
          const { $from } = state.selection;
          const emptyPara = $from.parent.type.name === "paragraph" && $from.parent.content.size === 0;
          if (emptyPara) return chain().focus().insertContent(field).run();
          return chain().focus().insertContent([{ type: "paragraph", content: [field] }]).run();
        },
    };
  },
});

// ---------- page break ----------

export const PageBreak = Node.create({
  name: "pageBreak",
  group: "block",
  atom: true,
  selectable: true,
  parseHTML() {
    return [{ tag: "div[data-page-break]" }];
  },
  renderHTML() {
    return ["div", { "data-page-break": "true" }];
  },
  addNodeView() {
    return () => {
      const dom = document.createElement("div");
      dom.className = "wd-page-break";
      dom.contentEditable = "false";
      dom.setAttribute("data-page-break", "true");
      const label = document.createElement("span");
      label.textContent = i18nT("tpl.sautDePage");
      dom.append(label);
      return { dom };
    };
  },
  addCommands() {
    return {
      insertPageBreak:
        () =>
        ({ chain }) =>
          chain().focus().insertContent([{ type: this.name }, { type: "paragraph" }]).run(),
    };
  },
  addKeyboardShortcuts() {
    return { "Mod-Enter": () => this.editor.commands.insertPageBreak() };
  },
});

// ---------- images (data URLs and the company logo) ----------

export const TemplateImage = Image.extend<{ logoSrc: () => string } & Record<string, unknown>>({
  addOptions() {
    return { ...this.parent?.(), inline: true, allowBase64: true, logoSrc: () => "" } as never;
  },
  addAttributes() {
    return {
      src: { default: null, parseHTML: (el) => el.getAttribute("src") },
      logo: { default: false, parseHTML: (el) => el.getAttribute("data-logo") === "company", renderHTML: () => ({}) },
      width: {
        default: null,
        parseHTML: (el) => {
          const px = parseFloat(el.style.width || el.getAttribute("width") || "");
          return px > 0 ? Math.min(700, Math.round(px)) : null;
        },
        renderHTML: () => ({}),
      },
    };
  },
  parseHTML() {
    return [{ tag: "img[data-logo]" }, { tag: "img[src]" }];
  },
  renderHTML({ node }) {
    const style = node.attrs.width ? { style: `width: ${node.attrs.width}px` } : {};
    if (node.attrs.logo) return ["img", { "data-logo": "company", ...style }];
    return ["img", { src: node.attrs.src, ...style }];
  },
  addNodeView() {
    return ({ node }) => {
      const logoSrc = (this.options as unknown as { logoSrc: () => string }).logoSrc;
      const img = document.createElement("img");
      img.className = node.attrs.logo ? "wd-img wd-logo" : "wd-img";
      const src = node.attrs.logo ? logoSrc() : node.attrs.src;
      if (src) img.src = src;
      else img.alt = "Logo de la société";
      if (node.attrs.width) img.style.width = `${node.attrs.width}px`;
      img.draggable = false;
      return { dom: img };
    };
  },
});

// ---------- pagination ----------

export type PaginationOptions = {
  geometry: () => PageGeometry | null;
  onPages: (pages: number) => void;
};

type PadState = { pads: Map<number, number>; decos: DecorationSet };
export const paginationKey = new PluginKey<PadState>("wordPagination");

function buildDecos(doc: PMNode, pads: Map<number, number>) {
  const decos: Decoration[] = [];
  pads.forEach((size, pos) => {
    const node = doc.nodeAt(pos);
    if (node && size > 0) decos.push(Decoration.node(pos, pos + node.nodeSize, { style: `padding-top: ${size}px`, class: "wd-pushed" }));
  });
  return DecorationSet.create(doc, decos);
}

/** Top-level layout units: blocks, list items (so long lists split) and tables. */
function layoutUnits(doc: PMNode) {
  const units: { pos: number; node: PMNode }[] = [];
  doc.forEach((node, offset) => {
    if (node.type.name === "bulletList" || node.type.name === "orderedList") {
      node.forEach((child, childOffset) => units.push({ pos: offset + 1 + childOffset, node: child }));
    } else units.push({ pos: offset, node });
  });
  return units;
}

function measure(view: EditorView, options: PaginationOptions) {
  const geometry = options.geometry();
  const state = paginationKey.getState(view.state);
  if (!geometry || !state || !view.dom.isConnected) return;
  const units = layoutUnits(view.state.doc);
  const root = view.dom as HTMLElement;
  const rootTop = root.getBoundingClientRect().top;
  const scale = root.offsetHeight > 0 ? root.getBoundingClientRect().height / root.offsetHeight : 1;
  if (!(scale > 0) || root.offsetHeight === 0) return;
  const boxes: LayoutBox[] = [];
  let before = 0;
  for (const unit of units) {
    const el = view.nodeDOM(unit.pos) as HTMLElement | null;
    const own = state.pads.get(unit.pos) ?? 0;
    if (!el || !(el instanceof HTMLElement)) {
      boxes.push({ top: boxes.length ? boxes[boxes.length - 1].top + boxes[boxes.length - 1].height : 0, height: 0 });
      continue;
    }
    const rect = el.getBoundingClientRect();
    const top = (rect.top - rootTop) / scale - before;
    boxes.push({ top, height: Math.max(0, rect.height / scale - own), breakAfter: unit.node.type.name === "pageBreak" });
    before += own;
  }
  const result = paginate(boxes, geometry);
  const pads = new Map<number, number>();
  result.spacers.forEach((size, i) => {
    if (size > 0.5) pads.set(units[i].pos, Math.round(size * 10) / 10);
  });
  options.onPages(result.pages);
  const same = pads.size === state.pads.size && [...pads].every(([pos, size]) => Math.abs((state.pads.get(pos) ?? -99) - size) < 1);
  if (!same) view.dispatch(view.state.tr.setMeta(paginationKey, pads).setMeta("addToHistory", false));
}

export const Pagination = Extension.create<PaginationOptions>({
  name: "wordPagination",
  addOptions() {
    return { geometry: () => null, onPages: () => undefined };
  },
  addProseMirrorPlugins() {
    const options = this.options;
    return [
      new Plugin<PadState>({
        key: paginationKey,
        state: {
          init: (_, state) => ({ pads: new Map(), decos: DecorationSet.create(state.doc, []) }),
          apply(tr, value, _old, newState) {
            const meta = tr.getMeta(paginationKey) as Map<number, number> | undefined;
            if (meta instanceof Map) return { pads: meta, decos: buildDecos(newState.doc, meta) };
            if (!tr.docChanged) return value;
            const pads = new Map<number, number>();
            value.pads.forEach((size, pos) => {
              const mapped = tr.mapping.mapResult(pos);
              if (!mapped.deleted) pads.set(mapped.pos, size);
            });
            return { pads, decos: buildDecos(newState.doc, pads) };
          },
        },
        props: {
          decorations: (state) => paginationKey.getState(state)?.decos,
        },
        view: (view) => {
          let frame = 0;
          const schedule = () => {
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(() => measure(view, options));
          };
          const RO = (window as unknown as { ResizeObserver?: typeof ResizeObserver }).ResizeObserver;
          const observer = RO ? new RO(schedule) : null;
          observer?.observe(view.dom);
          schedule();
          (view.dom as HTMLElement & { repaginate?: () => void }).repaginate = schedule;
          return {
            update: (v, prev) => {
              if (v.state.doc !== prev.doc) schedule();
            },
            destroy: () => {
              cancelAnimationFrame(frame);
              observer?.disconnect();
            },
          };
        },
      }),
    ];
  },
});

// ---------- selection helpers ----------

/** Selects the first chip of a placeholder key and returns its position, or -1. */
export function selectField(view: EditorView, key: string) {
  let found = -1;
  view.state.doc.descendants((node, pos) => {
    if (found >= 0) return false;
    if (node.type.name === "templateField" && node.attrs.key === key) found = pos;
    return true;
  });
  if (found >= 0) {
    view.dispatch(view.state.tr.setSelection(NodeSelection.create(view.state.doc, found)).scrollIntoView());
    view.focus();
  }
  return found;
}

// ---------- tables: optional borders (layout tables, e.g. two signature columns) ----------

export const TemplateTable = Table.extend({
  addAttributes() {
    return {
      ...this.parent?.(),
      borders: {
        default: true,
        parseHTML: (el) => el.getAttribute("data-borders") !== "none",
        renderHTML: (a) => (a.borders === false ? { "data-borders": "none" } : {}),
      },
    };
  },
});

/** Cells can be merged only within one row: the PDF supports colspan, not rowspan. */
export function canMergeInRow(state: EditorState) {
  const sel = state.selection;
  if (!(sel instanceof CellSelection)) return false;
  return sel.$anchorCell.before(sel.$anchorCell.depth) === sel.$headCell.before(sel.$headCell.depth) && sel.$anchorCell.pos !== sel.$headCell.pos;
}

/** True when the cursor is in a table cell that already holds a stamp/signature (the PDF draws one per cell). */
export function cellHasAsset(state: EditorState) {
  const { $from } = state.selection;
  for (let depth = $from.depth; depth > 0; depth--) {
    const node = $from.node(depth);
    if (node.type.name === "tableCell" || node.type.name === "tableHeader") {
      let found = false;
      node.descendants((child) => {
        if (child.type.name === "docAsset") found = true;
        return !found;
      });
      return found;
    }
  }
  return false;
}

export type BuildOptions = {
  context: FieldContext;
  logoSrc: () => string;
  assets: () => AssetSource;
  pagination: PaginationOptions;
};

export function buildExtensions(o: BuildOptions) {
  return [
    StarterKit.configure({
      blockquote: false,
      code: false,
      codeBlock: false,
      link: false,
      heading: { levels: [1, 2, 3] },
    }),
    TextStyle,
    WordTextStyle,
    TextAlign.configure({ types: ["heading", "paragraph"], alignments: ["left", "center", "right", "justify"] }),
    TemplateTable.configure({ resizable: false, allowTableNodeSelection: true }),
    TableRow,
    TableHeader,
    TableCell,
    TemplateField.configure({ context: o.context }),
    PageBreak,
    TemplateImage.configure({ logoSrc: o.logoSrc } as never),
    DocAsset.configure({ source: o.assets }),
    Pagination.configure(o.pagination),
  ];
}
