// « En-tête et pied de page » designer (Paramètres société › En-tête des
// documents). Word-like: text boxes edited with the template editor's TipTap
// setup, images, lines and column blocks placed in millimetres on an A4 page,
// with handles, numeric position/size, anchors, z-order, crop and margins.
// « Aperçu PDF » renders the unsaved layout with the backend PDF writer used
// by every document, so the preview is the generated PDF. Loaded lazily.
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent } from "react";
import { imageKind, type ImageKind } from "../image-file";
import { pickFile } from "../file-pick";
import { translateError } from "../i18n/errors";
import { createPortal } from "react-dom";
import { EditorContent, useEditor, useEditorState, type Editor } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import TextAlign from "@tiptap/extension-text-align";
import { TextStyle } from "@tiptap/extension-text-style";
import { GetLetterheadDesigner, NormalizeLetterheadImage, PreviewLetterheadPDF, SaveLetterheadEdit } from "../../wailsjs/go/main/App";
import { confirmDialog } from "../ui-dialogs";
import { TemplateField, WordTextStyle, type FieldContext } from "./extensions";
import { AlignIcon, Btn, FONT_SIZES, Group, I, Popover, Swatches } from "./ribbon";
import { FONTS, MM, toStorageHtml } from "./helpers";
import PdfPreview from "./pdf-preview";
import { staticHtml } from "./frame-view";

export { staticHtml };
import {
  FRAME_COLORS,
  MARGIN,
  MAX_BAND_MM,
  MAX_IMAGES,
  MAX_ITEMS,
  PAGE_H,
  PAGE_W,
  clamp,
  countImages,
  emptyFrame,
  fieldValues,
  formatMM,
  freeze,
  imageRatio,
  newId,
  newItem,
  normalizeFrames,
  parseMM,
  placed,
  pngSize,
  resized,
  restack,
  type Anchor,
  type BandKey,
  type Frame,
  type FrameItem,
  type FrameKind,
  type Frames,
  type ZMove,
} from "./frames";
import "./template-editor.css";
import "./header-footer-editor.css";
import { Select } from "../ds-select";
import { t as tr } from "../i18n";

export type DesignerLetterhead = {
  logoPng: string;
  tagline: string;
  legalForm: string;
  capital: string;
  phone: string;
  email: string;
  website: string;
  layout?: Frames | null;
  [key: string]: unknown;
};
export type DesignerCompany = { name: string; address: string; city: string; ice: string; if: string; rc: string; patente: string; affiliateCnss: string };
type Field = { key: string; label: string; example: string };
type Selection = { band: BandKey; id: string } | null;
type Editing = { band: BandKey; id: string; col: number } | null;
type Drag = {
  band: BandKey;
  id: string;
  mode: "move" | "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw";
  startX: number;
  startY: number;
  origin: FrameItem;
  moved: boolean;
};

const errorText = (reason: unknown) => String(reason).replace(/^Error:\s*/, "");
const PX = MM; // px per mm at 100 %
const SNAP = 0.5; // mm
const snap = (v: number, free: boolean) => (free ? Math.round(v * 100) / 100 : Math.round(v / SNAP) * SNAP);
const BAND_LABEL = {
  header: "tpl.hfEnTete",
  footer: "tpl.hfPiedDePage",
  firstHeader: "tpl.hfEnTete1re",
  firstFooter: "tpl.hfPied1re",
} as const satisfies Record<BandKey, string>;

async function fileToDataURL(file: File, kind: ImageKind): Promise<string> {
  if (kind === "svg") {
    const url = URL.createObjectURL(file);
    try {
      const image = new Image();
      await new Promise<void>((resolve, reject) => {
        image.onload = () => resolve();
        image.onerror = () => reject(new Error("SVG illisible"));
        image.src = url;
      });
      const width = image.naturalWidth || 1200;
      const height = image.naturalHeight || 600;
      const scale = 1800 / Math.max(width, height);
      const canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(width * scale));
      canvas.height = Math.max(1, Math.round(height * scale));
      const context = canvas.getContext("2d");
      if (!context) throw new Error(tr("tpl.canvasIndisponible"));
      context.drawImage(image, 0, 0, canvas.width, canvas.height);
      return canvas.toDataURL("image/png");
    } finally {
      URL.revokeObjectURL(url);
    }
  }
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error(tr("tpl.lectureDuFichierImpossible")));
    reader.readAsDataURL(file);
  });
}

/** Millimetre input that accepts « 12,5 ». */
function MMInput({ label, value, set, min = -50, max = 420, step = 0.5, suffix = "mm", disabled }: {
  label: string; value: number; set: (v: number) => void; min?: number; max?: number; step?: number; suffix?: string; disabled?: boolean;
}) {
  const [text, setText] = useState(formatMM(value));
  useEffect(() => setText(formatMM(value)), [value]);
  const commit = () => {
    const v = parseMM(text);
    if (v === null) return setText(formatMM(value));
    set(clamp(v, min, max));
  };
  return (
    <label className="hf-num" title={label}>
      <span>{label}</span>
      <input
        type="text"
        inputMode="decimal"
        aria-label={`${label} (${suffix})`}
        value={text}
        disabled={disabled}
        onChange={(e) => setText(e.target.value)}
        onFocus={(e) => e.target.select()}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === "Enter") commit();
          if (e.key === "ArrowUp" || e.key === "ArrowDown") {
            e.preventDefault();
            set(clamp(value + (e.key === "ArrowUp" ? step : -step) * (e.shiftKey ? 10 : 1), min, max));
          }
        }}
      />
      <em>{suffix}</em>
    </label>
  );
}

function ColorPicker({ label, value, onPick, none }: { label: string; value?: string; onPick: (c: string | null) => void; none?: string }) {
  return (
    <Popover label={label} icon={<span className="hf-color-chip" style={{ background: value || "transparent" }} />}>
      {(close) => (
        <div className="hf-color-pop">
          <Swatches colors={FRAME_COLORS} none={none ?? tr("tpl.aucune")} onPick={(c) => { onPick(c); close(); }} />
          <label className="hf-custom-color">
            {tr("tpl.personnalisee")}
            <input type="color" value={value || "#02522a"} onChange={(e) => onPick(e.target.value)} aria-label={tr("tpl.labelPersonnalisee", { label })} />
          </label>
        </div>
      )}
    </Popover>
  );
}

function TextTools({ editor, fields, insertField }: { editor: Editor | null; fields: Field[]; insertField: (key: string) => void }) {
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) =>
      e
        ? {
            bold: e.isActive("bold"),
            italic: e.isActive("italic"),
            underline: e.isActive("underline"),
            strike: e.isActive("strike"),
            align: (["left", "center", "right", "justify"] as const).find((a) => e.isActive({ textAlign: a })) ?? "left",
            font: (e.getAttributes("textStyle").fontFamily as string) || "",
            size: Number(e.getAttributes("textStyle").fontSize) || 0,
            color: (e.getAttributes("textStyle").color as string) || "",
          }
        : null,
  });
  const dis = !editor || !s;
  const chain = () => editor!.chain().focus();
  return (
    <>
      <Group label={tr("tpl.texte")}>
        <div className="wd-row">
          <Select className="wd-select" aria-label={tr("tpl.police")} disabled={dis} value={s?.font || ""} onChange={(e) => chain().setStyleAttr("fontFamily", e.target.value || null).run()}>
            <option value="">{tr("tpl.helveticaDefaut")}</option>
            {FONTS.map((f) => <option key={f} value={f}>{f}</option>)}
          </Select>
          <Select className="wd-select wd-size" aria-label={tr("tpl.taille")} disabled={dis} value={s?.size || ""} onChange={(e) => chain().setStyleAttr("fontSize", e.target.value || null).run()}>
            <option value="">9</option>
            {[6, 7, 7.5, 8, 8.5, ...FONT_SIZES].filter((v, i, a) => a.indexOf(v) === i).sort((a, b) => a - b).map((v) => <option key={v} value={v}>{String(v).replace(".", ",")}</option>)}
          </Select>
        </div>
        <div className="wd-row">
          <Btn label={tr("tpl.gras")} icon={I.bold} active={s?.bold} disabled={dis} onClick={() => chain().toggleBold().run()} />
          <Btn label={tr("tpl.italique")} icon={I.italic} active={s?.italic} disabled={dis} onClick={() => chain().toggleItalic().run()} />
          <Btn label={tr("tpl.souligne")} icon={I.underline} active={s?.underline} disabled={dis} onClick={() => chain().toggleUnderline().run()} />
          <Btn label={tr("tpl.barre")} icon={I.strike} active={s?.strike} disabled={dis} onClick={() => chain().toggleStrike().run()} />
          <ColorPicker label={tr("tpl.couleurDuTexte")} value={s?.color} none={tr("tpl.automatique")} onPick={(c) => chain().setStyleAttr("color", c).run()} />
        </div>
      </Group>
      <Group label={tr("tpl.paragraphe")}>
        <div className="wd-row">
          {(["left", "center", "right", "justify"] as const).map((a) => (
            <Btn key={a} label={tr(({ left: "tpl.hfAlignerAGauche", center: "tpl.hfCentrer", right: "tpl.hfAlignerADroite", justify: "tpl.hfJustifier" } as const)[a])} icon={<AlignIcon kind={a} />} active={s?.align === a} disabled={dis} onClick={() => chain().setTextAlign(a).run()} />
          ))}
        </div>
        <div className="wd-row">
          <Btn label={tr("tpl.listeAPuces")} icon="•≡" disabled={dis} onClick={() => chain().toggleBulletList().run()} />
          <Btn label={tr("tpl.titre")} icon="T1" disabled={dis} onClick={() => chain().toggleHeading({ level: 3 }).run()} />
        </div>
      </Group>
      <Group label={tr("tpl.champsDynamiques")}>
        <Popover label={tr("tpl.insererUnChampShort")} icon={<span className="wd-btn-text">{tr("tpl.champBraces")}</span>}>
          {(close) => (
            <div className="hf-field-list" role="listbox" aria-label={tr("tpl.champs")}>
              {fields.map((f) => (
                <button key={f.key} type="button" role="option" aria-selected={false} onMouseDown={(e) => e.preventDefault()} onClick={() => { insertField(f.key); close(); }}>
                  <strong>{f.label}</strong>
                  <small>{f.example || `{{${f.key}}}`}</small>
                </button>
              ))}
            </div>
          )}
        </Popover>
        <Btn label={tr("tpl.numeroDePage")} wide icon="#" onClick={() => insertField("page")} />
        <Btn label={tr("tpl.pageNSurN")} wide icon="n/N" onClick={() => { insertField("page"); insertField("pages"); }} />
      </Group>
    </>
  );
}

export default function HeaderFooterEditor({
  letterhead,
  company,
  legalLine,
  close,
  saved,
}: {
  letterhead: DesignerLetterhead;
  company: DesignerCompany;
  legalLine: string;
  close: () => void;
  saved: (next: DesignerLetterhead) => void;
}) {
  const [frames, setFrames] = useState<Frames>(
    () =>
      normalizeFrames(letterhead.layout) ?? {
        enabled: true, firstPageDifferent: false,
        header: emptyFrame(30), footer: emptyFrame(15), firstHeader: emptyFrame(30), firstFooter: emptyFrame(15),
      },
  );
  const [defaults, setDefaults] = useState<Frames | null>(null);
  const [fields, setFields] = useState<Field[]>([]);
  const [page, setPage] = useState<"first" | "other">("other");
  const [selection, setSelection] = useState<Selection>(null);
  const [editing, setEditing] = useState<Editing>(null);
  const [zoom, setZoom] = useState(1);
  const [showPreview, setShowPreview] = useState(true);
  const [pdf, setPdf] = useState("");
  const [previewState, setPreviewState] = useState("");
  const [notice, setNotice] = useState<{ kind: "info" | "error" | "success"; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [dirty, setDirty] = useState(false);
  // Asks Go for the image (desktop) or a detached input (browser): file-pick.ts.
  const chooseImage = () => {
    pickFile("image-svg").then((f) => f && pickImage(f), (e) => setNotice({ kind: "error", text: translateError(e) }));
  };
  const replaceTarget = useRef<Selection>(null);
  const drag = useRef<Drag | null>(null);
  const editingRef = useRef<Editing>(null);
  editingRef.current = editing;
  const history = useRef<Frames[]>([]);
  const future = useRef<Frames[]>([]);

  const values = useMemo(() => fieldValues(company, letterhead, legalLine), [company, letterhead, legalLine]);
  const valuesRef = useRef(values);
  valuesRef.current = values;
  const fieldsRef = useRef<Field[]>([]);
  fieldsRef.current = fields;

  useEffect(() => {
    GetLetterheadDesigner()
      .then((d) => {
        setFields(d.fields as Field[]);
        setDefaults(normalizeFrames(d.default));
        if (!letterhead.layout) {
          const start = normalizeFrames(d.default);
          if (start) setFrames(start);
        }
      })
      .catch((reason) => setNotice({ kind: "error", text: errorText(reason) }));
  }, [letterhead.layout]);

  const bandsOfPage: [BandKey, BandKey] = page === "first" && frames.firstPageDifferent ? ["firstHeader", "firstFooter"] : ["header", "footer"];

  // ---------- state updates (with undo) ----------
  const update = useCallback((recipe: (f: Frames) => Frames, record = true) => {
    setFrames((current) => {
      const next = recipe(current);
      if (next === current) return current;
      if (record) {
        history.current = [...history.current.slice(-79), current];
        future.current = [];
      }
      return next;
    });
    setDirty(true);
  }, []);
  const updateBand = useCallback((band: BandKey, recipe: (b: Frame) => Frame, record = true) => update((f) => ({ ...f, [band]: recipe(f[band]) }), record), [update]);
  const updateItem = useCallback(
    (band: BandKey, id: string, recipe: (i: FrameItem) => FrameItem, record = true) =>
      updateBand(band, (b) => ({ ...b, items: b.items.map((i) => (i.id === id ? recipe(i) : i)) }), record),
    [updateBand],
  );
  const undo = () => {
    const previous = history.current.pop();
    if (!previous) return;
    setFrames((current) => {
      future.current.push(current);
      return previous;
    });
  };
  const redo = () => {
    const next = future.current.pop();
    if (!next) return;
    setFrames((current) => {
      history.current.push(current);
      return next;
    });
  };

  const selected = selection ? frames[selection.band].items.find((i) => i.id === selection.id) ?? null : null;

  // ---------- rich text (TipTap) ----------
  const fieldContext = useMemo<FieldContext>(
    () => ({
      info: (key) => {
        const f = fieldsRef.current.find((x) => x.key === key);
        return { label: f?.label ?? key, example: valuesRef.current[key] || f?.example || "", block: false, known: Boolean(f) || key in valuesRef.current };
      },
      showExamples: () => true,
    }),
    [],
  );
  const editor = useEditor({
    extensions: [
      StarterKit.configure({ blockquote: false, code: false, codeBlock: false, link: false, horizontalRule: false, heading: { levels: [1, 2, 3] } }),
      TextStyle,
      WordTextStyle,
      TextAlign.configure({ types: ["heading", "paragraph"], alignments: ["left", "center", "right", "justify"] }),
      TemplateField.configure({ context: fieldContext }),
    ],
    content: "",
    onUpdate: ({ editor: e }) => {
      const target = editingRef.current;
      if (!target) return;
      const html = toStorageHtml(e.getHTML());
      updateItem(target.band, target.id, (item) =>
        item.kind === "columns"
          ? { ...item, columns: (item.columns ?? []).map((c, n) => (n === target.col ? { ...c, html } : c)) }
          : { ...item, html },
        false,
      );
    },
  });

  const startEditing = (band: BandKey, item: FrameItem, col = 0) => {
    if (item.kind !== "text" && item.kind !== "columns") return;
    history.current = [...history.current.slice(-79), frames];
    future.current = [];
    setSelection({ band, id: item.id });
    setEditing({ band, id: item.id, col });
    const html = item.kind === "columns" ? item.columns?.[col]?.html ?? "" : item.html ?? "";
    editor?.commands.setContent(html || "<p></p>", { emitUpdate: false });
    requestAnimationFrame(() => editor?.commands.focus("end"));
  };
  const stopEditing = () => setEditing(null);

  const insertField = (key: string) => {
    if (editing && editor) {
      editor.chain().focus().insertField(key, false).run();
      return;
    }
    // No text box being edited: a new box holding the field.
    const band = selection?.band ?? bandsOfPage[0];
    const item = newItem("text", frames[band], { html: `<p><span data-placeholder="${key}">{{${key}}}</span></p>`, w: 60, h: 6 });
    addItem(band, item);
  };

  // ---------- items ----------
  const addItem = (band: BandKey, item: FrameItem) => {
    if (frames[band].items.length >= MAX_ITEMS) return setNotice({ kind: "error", text: tr("tpl.maxItemsParBande", { max: MAX_ITEMS }) });
    updateBand(band, (b) => ({ ...b, items: [...b.items, item] }));
    setSelection({ band, id: item.id });
    setEditing(null);
  };
  const insert = (kind: FrameKind, extra: Partial<FrameItem> = {}) => {
    const band = selection?.band ?? bandsOfPage[0];
    addItem(band, newItem(kind, frames[band], extra));
  };
  const removeSelected = () => {
    if (!selection) return;
    updateBand(selection.band, (b) => ({ ...b, items: b.items.filter((i) => i.id !== selection.id) }));
    setSelection(null);
    setEditing(null);
  };
  const duplicateSelected = () => {
    if (!selection || !selected) return;
    const copy = { ...freeze(selected), id: newId(selected.kind), x: placed(selected).x + 3, y: selected.y + 3 };
    addItem(selection.band, { ...copy, z: Math.max(...frames[selection.band].items.map((i) => i.z), 0) + 1 });
  };
  const setSel = (patch: Partial<FrameItem>) => selection && updateItem(selection.band, selection.id, (i) => ({ ...i, ...patch }));
  const restackSel = (move: ZMove) => selection && updateBand(selection.band, (b) => ({ ...b, items: restack(b.items, selection.id, move) }));
  const setAnchor = (anchor: Anchor) =>
    selection &&
    updateItem(selection.band, selection.id, (i) => {
      const frozen = anchor === "free" ? freeze(i) : i;
      const w = anchor === "full" ? PAGE_W - MARGIN.left - MARGIN.right : frozen.w || 40;
      return { ...frozen, anchor, w };
    });

  async function pickImage(file: File | undefined) {
    if (!file) return;
    if (file.size > 6 * 1024 * 1024) return setNotice({ kind: "error", text: tr("tpl.imageTropVolumineuse") });
    const kind = await imageKind(file).catch(() => "" as const);
    if (!kind) return setNotice({ kind: "error", text: tr("tpl.formatsAcceptes") });
    const target = replaceTarget.current;
    replaceTarget.current = null;
    if (!target && countImages(frames) >= MAX_IMAGES) return setNotice({ kind: "error", text: tr("tpl.maxImages", { max: MAX_IMAGES }) });
    setBusy(true);
    try {
      const image = await NormalizeLetterheadImage(await fileToDataURL(file, kind));
      const size = pngSize(image);
      const ratio = size ? size.width / size.height : 2;
      if (target) {
        updateItem(target.band, target.id, (i) => resized({ ...i, image, cropTop: 0, cropRight: 0, cropBottom: 0, cropLeft: 0 }, i.w, i.h, "w"));
      } else {
        const band = selection?.band ?? bandsOfPage[0];
        const h = Math.min(18, Math.max(6, frames[band].heightMm - 4));
        const w = Math.min(PAGE_W - MARGIN.left - MARGIN.right, h * ratio);
        addItem(band, newItem("image", frames[band], { image, w: Math.round(w * 10) / 10, h: Math.round((w / ratio) * 10) / 10, y: 2 }));
      }
      setNotice({ kind: "info", text: tr("tpl.imageAjoutee") });
    } catch (reason) {
      setNotice({ kind: "error", text: errorText(reason) });
    } finally {
      setBusy(false);
    }
  }

  // ---------- drag / resize ----------
  const scale = PX * zoom;
  const onItemPointerDown = (event: ReactPointerEvent, band: BandKey, item: FrameItem, mode: Drag["mode"]) => {
    if (editing && editing.id === item.id && mode === "move") return; // typing inside the box
    event.preventDefault();
    event.stopPropagation();
    setSelection({ band, id: item.id });
    if (editing && editing.id !== item.id) setEditing(null);
    drag.current = { band, id: item.id, mode, startX: event.clientX, startY: event.clientY, origin: item, moved: false };
    (event.target as Element).setPointerCapture?.(event.pointerId);
  };
  useEffect(() => {
    const move = (event: PointerEvent) => {
      const d = drag.current;
      if (!d) return;
      const dx = (event.clientX - d.startX) / scale;
      const dy = (event.clientY - d.startY) / scale;
      if (!d.moved && Math.abs(dx) < 0.3 && Math.abs(dy) < 0.3) return;
      if (!d.moved) {
        history.current = [...history.current.slice(-79), frames];
        future.current = [];
        d.moved = true;
      }
      const free = event.altKey;
      // Moving sideways or resizing a side frees an anchored item at its place.
      const horizontal = (d.mode === "move" && Math.abs(dx) >= 0.5) || /[ew]/.test(d.mode);
      const o = horizontal && d.origin.anchor !== "free" ? freeze(d.origin) : d.origin;
      const p = placed(o);
      let { x, y, w, h } = { x: p.x, y: o.y, w: p.w, h: o.h };
      if (d.mode === "move") {
        if (horizontal) x = snap(p.x + dx, free);
        y = snap(o.y + dy, free);
      } else {
        if (d.mode.includes("e")) w = snap(p.w + dx, free);
        if (d.mode.includes("w")) {
          w = snap(p.w - dx, free);
          x = snap(p.x + dx, free);
        }
        if (d.mode.includes("s")) h = snap(o.h + dy, free);
        if (d.mode.includes("n")) {
          h = snap(o.h - dy, free);
          y = snap(o.y + dy, free);
        }
      }
      const minSize = o.kind === "line" ? 0 : 2;
      const keepRatio = o.kind === "image" && (o.keepRatio || event.shiftKey) && d.mode !== "move";
      updateItem(
        d.band,
        d.id,
        () => {
          const next: FrameItem = { ...o, y: clamp(y, -20, MAX_BAND_MM), h: Math.max(minSize, clamp(h, 0, MAX_BAND_MM)) };
          if (horizontal) {
            next.x = clamp(x, -50, 420);
            next.w = Math.max(minSize, clamp(w, 0, 420));
          }
          if (keepRatio) {
            const ratio = imageRatio({ ...o, keepRatio: true }) ?? p.w / Math.max(o.h, 0.1);
            if (/^[ns]$/.test(d.mode)) next.w = clamp(next.h * ratio, 1, 420);
            else next.h = clamp(next.w / ratio, 1, MAX_BAND_MM);
            if (d.mode.includes("n")) next.y = clamp(o.y + o.h - next.h, -20, MAX_BAND_MM);
            if (d.mode.includes("w")) next.x = clamp(p.x + p.w - next.w, -50, 420);
          }
          return next;
        },
        false,
      );
      setDirty(true);
    };
    const up = () => {
      drag.current = null;
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    return () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
  }, [scale, frames, updateItem]);

  // Band height by dragging its inner edge.
  const bandDrag = useRef<{ band: BandKey; startY: number; origin: number; sign: number } | null>(null);
  useEffect(() => {
    const move = (event: PointerEvent) => {
      const d = bandDrag.current;
      if (!d) return;
      const next = clamp(snap(d.origin + (d.sign * (event.clientY - d.startY)) / scale, event.altKey), 0, MAX_BAND_MM);
      updateBand(d.band, (b) => ({ ...b, heightMm: next }), false);
    };
    const up = () => (bandDrag.current = null);
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    return () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
  }, [scale, updateBand]);

  // ---------- keyboard ----------
  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement;
      if (target.closest("input, select, textarea") || editingRef.current) {
        if (event.key === "Escape" && editingRef.current) {
          event.preventDefault();
          setEditing(null);
        }
        return;
      }
      if ((event.ctrlKey || event.metaKey) && (event.key ?? "").toLowerCase() === "z") {
        event.preventDefault();
        if (event.shiftKey) {
          redo();
        } else {
          undo();
        }
        return;
      }
      if (!selection || !selected) return;
      const step = event.shiftKey ? 5 : SNAP;
      const nudge: Record<string, [number, number]> = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] };
      if (nudge[event.key]) {
        event.preventDefault();
        const [dx, dy] = nudge[event.key];
        updateItem(selection.band, selection.id, (i) => {
          const base = dx !== 0 ? freeze(i) : i;
          return { ...base, x: clamp(base.x + dx, -50, 420), y: clamp(base.y + dy, -20, MAX_BAND_MM) };
        });
      } else if (event.key === "Delete" || event.key === "Backspace") {
        event.preventDefault();
        removeSelected();
      } else if ((event.ctrlKey || event.metaKey) && (event.key ?? "").toLowerCase() === "d") {
        event.preventDefault();
        duplicateSelected();
      } else if (event.key === "Enter" && (selected.kind === "text" || selected.kind === "columns")) {
        event.preventDefault();
        startEditing(selection.band, selected);
      } else if (event.key === "Escape") {
        setSelection(null);
      }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  // ---------- live PDF preview (the backend writer) ----------
  const previewSeq = useRef(0);
  useEffect(() => {
    if (!showPreview) return;
    const seq = ++previewSeq.current;
    setPreviewState(tr("tpl.miseAJourDeLapercu"));
    const timer = window.setTimeout(() => {
      PreviewLetterheadPDF({ ...letterhead, layout: { ...frames, enabled: true } } as never)
        .then((file) => {
          if (seq !== previewSeq.current) return;
          setPdf(file.pdfBase64);
          setPreviewState(tr("tpl.apercuPdfPages", { count: file.pages }));
        })
        .catch((reason) => seq === previewSeq.current && setPreviewState(errorText(reason)));
    }, 600);
    return () => window.clearTimeout(timer);
  }, [frames, showPreview, letterhead]);

  async function save() {
    setBusy(true);
    try {
      // Only the layout is written over the stored letterhead (its other
      // fields may have changed meanwhile on another poste).
      const next = await SaveLetterheadEdit(letterhead as never, { ...letterhead, layout: frames } as never);
      saved(next as unknown as DesignerLetterhead);
      setDirty(false);
      setNotice({ kind: "success", text: frames.enabled ? "En-tête et pied de page enregistrés : ils s’appliquent à tous les documents PDF." : "Enregistré (désactivé : l’en-tête classique reste utilisé)." });
    } catch (reason) {
      setNotice({ kind: "error", text: errorText(reason) });
    } finally {
      setBusy(false);
    }
  }
  const requestClose = async () => {
    if (dirty && !(await confirmDialog({ message: tr("tpl.fermerSansEnregistrerQuestion"), confirmLabel: tr("tpl.fermerSansEnregistrer"), danger: true }))) return;
    close();
  };

  // ---------- rendering ----------
  const renderItem = (band: BandKey, item: FrameItem, top: number) => {
    const p = placed(item);
    const isSelected = selection?.band === band && selection.id === item.id;
    const isEditing = editing?.band === band && editing.id === item.id;
    const style: CSSProperties = {
      left: p.x * PX,
      top: (top + item.y) * PX,
      width: Math.max(p.w, item.kind === "line" ? 0 : 1) * PX,
      height: Math.max(item.h, item.kind === "line" ? 0 : 1) * PX,
      zIndex: 10 + item.z + (isSelected ? 200 : 0),
    };
    let body = null;
    if (item.kind === "line") {
      const thickness = Math.max(item.thickness || 0.3, 0.1) * PX;
      style.height = item.orientation === "v" ? item.h * PX : 0;
      style.width = item.orientation === "v" ? 0 : p.w * PX;
      body = (
        <span
          className="hf-rule"
          style={item.orientation === "v" ? { borderLeft: `${thickness}px solid ${item.color || "#02522a"}`, height: "100%" } : { borderTop: `${thickness}px solid ${item.color || "#02522a"}`, width: "100%" }}
        />
      );
    } else if (item.kind === "image") {
      const size = item.image ? pngSize(item.image) : null;
      const cl = (item.cropLeft ?? 0) / 100, cr = (item.cropRight ?? 0) / 100, ct = (item.cropTop ?? 0) / 100, cb = (item.cropBottom ?? 0) / 100;
      const visibleW = Math.max(0.01, 1 - cl - cr), visibleH = Math.max(0.01, 1 - ct - cb);
      body = (
        <span className="hf-image-clip">
          <img
            alt=""
            draggable={false}
            src={`data:image/png;base64,${item.image}`}
            style={{
              width: `${100 / visibleW}%`,
              height: `${100 / visibleH}%`,
              left: `${(-cl / visibleW) * 100}%`,
              top: `${(-ct / visibleH) * 100}%`,
            }}
            data-natural={size ? `${size.width}x${size.height}` : undefined}
          />
        </span>
      );
    } else {
      const boxStyle: CSSProperties = {
        padding: (item.padding ?? 0) * PX,
        border: item.border ? `${item.border * PX}px solid ${item.borderColor || "#c9cfdb"}` : undefined,
        background: item.background || undefined,
        justifyContent: item.valign === "middle" ? "center" : item.valign === "bottom" ? "flex-end" : "flex-start",
      };
      const cells = item.kind === "columns" ? item.columns ?? [] : [{ weight: 1, html: item.html ?? "" }];
      body = (
        <span className={`hf-box${item.kind === "columns" ? " hf-columns" : ""}`} style={boxStyle}>
          {cells.map((cell, col) => {
            const editingCell = isEditing && (item.kind !== "columns" || editing?.col === col);
            return (
              <span
                key={col}
                className={`hf-cell${editingCell ? " editing" : ""}`}
                style={{ flex: `${cell.weight} 1 0`, justifyContent: boxStyle.justifyContent }}
                onDoubleClick={(e) => {
                  e.stopPropagation();
                  startEditing(band, item, col);
                }}
              >
                {editingCell ? (
                  <EditorContent editor={editor} className="hf-rich hf-tiptap" />
                ) : (
                  <span className="hf-rich" dangerouslySetInnerHTML={{ __html: staticHtml(cell.html, values) }} />
                )}
              </span>
            );
          })}
        </span>
      );
    }
    return (
      <div
        key={item.id}
        className={`hf-item hf-${item.kind}${isSelected ? " selected" : ""}${isEditing ? " editing" : ""}`}
        style={style}
        role="button"
        tabIndex={0}
        aria-label={`${tr(({ text: "tpl.zoneDeTexte", image: "tpl.image", line: "tpl.ligne", columns: "tpl.colonnes" } as const)[item.kind])} (${tr(BAND_LABEL[band])})`}
        aria-pressed={isSelected}
        onPointerDown={(e) => onItemPointerDown(e, band, item, "move")}
        onDoubleClick={() => startEditing(band, item)}
      >
        {body}
        {isSelected && !isEditing && (
          <>
            {(item.kind === "line"
              ? item.orientation === "v"
                ? (["n", "s"] as const)
                : (["e", "w"] as const)
              : (["nw", "n", "ne", "e", "se", "s", "sw", "w"] as const)
            ).map((h) => (
              <span key={h} className={`hf-handle hf-${h}`} onPointerDown={(e) => onItemPointerDown(e, band, item, h)} aria-hidden="true" />
            ))}
          </>
        )}
      </div>
    );
  };

  const renderBand = (band: BandKey, footer: boolean) => {
    const frame = frames[band];
    const top = footer ? PAGE_H - frame.heightMm : 0;
    return (
      <>
        <div
          className={`hf-band${footer ? " footer" : " header"}${selection?.band === band ? " active" : ""}`}
          style={{ top: top * PX, height: frame.heightMm * PX }}
          onPointerDown={() => {
            setSelection(null);
            setEditing(null);
          }}
        >
          <span className="hf-band-label">{tr(BAND_LABEL[band])} · {formatMM(frame.heightMm)} mm</span>
          <span
            className="hf-band-edge"
            title={tr("tpl.glisserPourChangerLaHauteur")}
            onPointerDown={(e) => {
              e.stopPropagation();
              history.current = [...history.current.slice(-79), frames];
              bandDrag.current = { band, startY: e.clientY, origin: frame.heightMm, sign: footer ? -1 : 1 };
            }}
          />
        </div>
        {frame.items.map((item) => renderItem(band, item, top))}
      </>
    );
  };

  const sel = selected;
  const selPlaced = sel ? placed(sel) : null;
  const [headerBand, footerBand] = bandsOfPage;

  const content = (
    <div className="hf-overlay" role="dialog" aria-modal="true" aria-label={tr("tpl.enTeteEtPiedDePageDesDocuments")}>
      <div className="hf-shell">
        <header className="hf-top">
          <div className="hf-title">
            <strong>{tr("tpl.enTeteEtPiedDePage")}</strong>
            <small>{tr("tpl.appliquesAuxAttestations")}</small>
          </div>
          <label className="hf-switch">
            <input type="checkbox" checked={frames.enabled} onChange={(e) => update((f) => ({ ...f, enabled: e.target.checked }))} />
            Utiliser cet en-tête et ce pied de page
          </label>
          <div className="hf-top-actions">
            <button type="button" className="wd-mini" onClick={undo} disabled={!history.current.length} title={tr("tpl.annulerCtrlZ")}>{tr("tpl.annulerArrow")}</button>
            <button type="button" className="wd-mini" onClick={redo} disabled={!future.current.length} title={tr("tpl.retablirCtrlMajZ")}>{tr("tpl.retablirArrow")}</button>
            <button
              type="button"
              className="wd-mini"
              disabled={!defaults}
              onClick={async () => {
                if (!defaults) return;
                if (frames.header.items.length + frames.footer.items.length > 0 && !(await confirmDialog({ message: tr("tpl.remplacerParEnTeteClassique"), confirmLabel: tr("tpl.remplacer"), danger: true }))) return;
                update(() => ({ ...defaults, enabled: frames.enabled, firstPageDifferent: frames.firstPageDifferent }));
                setSelection(null);
              }}
            >
              {tr("tpl.partirDeLenTeteClassique")}
            </button>
            <button type="button" className="wd-mini" onClick={() => setShowPreview((v) => !v)} aria-pressed={showPreview}>
              {showPreview ? tr("tpl.masquerLapercuPdf") : tr("tpl.apercuPdf")}
            </button>
            <button type="button" className="button primary" disabled={busy} onClick={() => void save()}>{tr("common.save")}</button>
            <button type="button" className="button secondary" onClick={requestClose}>{tr("common.close")}</button>
          </div>
        </header>

        <div className="wd-ribbon hf-ribbon">
          <div className="wd-panel">
            <Group label={tr("tpl.inserer")}>
              <div className="wd-row">
                <Btn label={tr("tpl.zoneDeTexte")} wide icon="T" onClick={() => insert("text")} />
                <Btn label={tr("tpl.imageEllipsis")} wide icon="🖼" disabled={busy} onClick={() => { replaceTarget.current = null; chooseImage(); }} />
              </div>
              <div className="wd-row">
                <Btn label={tr("tpl.ligneHorizontale")} icon="―" onClick={() => insert("line", { orientation: "h" })} />
                <Btn label={tr("tpl.ligneVerticale")} icon="│" onClick={() => insert("line", { orientation: "v" })} />
                <Popover label={tr("tpl.colonnes")} icon={<span className="wd-btn-text">{tr("tpl.colonnesIcon")}</span>}>
                  {(closePop) => (
                    <div className="hf-col-pick">
                      {[2, 3, 4].map((n) => (
                        <button key={n} type="button" className="wd-mini" onClick={() => {
                          insert("columns", { columns: Array.from({ length: n }, (_, k) => ({ weight: 1, html: `<p style="text-align: ${k === 0 ? "left" : k === n - 1 ? "right" : "center"}">Colonne ${k + 1}</p>` })) });
                          closePop();
                        }}>{tr("tpl.nColonnes", { n })}</button>
                      ))}
                    </div>
                  )}
                </Popover>
              </div>
            </Group>
            <TextTools editor={editing ? editor : null} fields={fields} insertField={insertField} />
            <Group label={tr("tpl.bandes")}>
              <div className="wd-row">
                <MMInput label={tr("tpl.hfEnTete")} value={frames[headerBand].heightMm} min={0} max={MAX_BAND_MM} set={(v) => updateBand(headerBand, (b) => ({ ...b, heightMm: v }))} />
                <MMInput label={tr("tpl.pied")} value={frames[footerBand].heightMm} min={0} max={MAX_BAND_MM} set={(v) => updateBand(footerBand, (b) => ({ ...b, heightMm: v }))} />
              </div>
              <div className="wd-row">
                <label className="hf-check">
                  <input
                    type="checkbox"
                    checked={frames.firstPageDifferent}
                    onChange={(e) =>
                      update((f) => ({
                        ...f,
                        firstPageDifferent: e.target.checked,
                        // Start the first page from the current bands.
                        ...(e.target.checked && !f.firstHeader.items.length && !f.firstFooter.items.length ? { firstHeader: f.header, firstFooter: f.footer } : {}),
                      }))
                    }
                  />
                  {tr("tpl.premierePageDifferente")}
                </label>
              </div>
            </Group>
          </div>
          <div className="wd-panel hf-panel-2" aria-label={tr("tpl.elementSelectionne")}>
            {!sel ? (
              <p className="hf-hint">
                {tr("tpl.selectionnezUnElement")}
              </p>
            ) : (
              <>
                <Group label={tr("tpl.positionEtTaille")}>
                  <div className="wd-row">
                    <MMInput label="X" value={selPlaced!.x} disabled={sel.anchor !== "free"} set={(v) => setSel({ x: v })} />
                    <MMInput label="Y" value={sel.y} min={-20} max={MAX_BAND_MM} set={(v) => setSel({ y: v })} />
                  </div>
                  <div className="wd-row">
                    <MMInput label="L" value={selPlaced!.w} min={0} disabled={sel.anchor === "full" || (sel.kind === "line" && sel.orientation === "v")} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized(i, v, i.h, "w"))} />
                    <MMInput label="H" value={sel.h} min={0} max={MAX_BAND_MM} disabled={sel.kind === "line" && sel.orientation !== "v"} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized(i, i.w, v, "h"))} />
                  </div>
                </Group>
                <Group label={tr("tpl.alignementSurLaPage")}>
                  <div className="wd-row">
                    {([["free", "tpl.libreX"], ["left", "tpl.margeGauche"], ["center", "tpl.centre"], ["right", "tpl.margeDroite"], ["full", "tpl.pleineLargeur"]] as const).map(([a, label]) => (
                      <Btn key={a} label={tr(label)} active={sel.anchor === a} icon={{ free: "✥", left: "⇤", center: "↔", right: "⇥", full: "⟷" }[a]} onClick={() => setAnchor(a)} />
                    ))}
                  </div>
                </Group>
                <Group label={tr("tpl.ordre")}>
                  <div className="wd-row">
                    <Btn label={tr("tpl.premierPlan")} icon="⇈" onClick={() => restackSel("front")} />
                    <Btn label={tr("tpl.avancer")} icon="↑" onClick={() => restackSel("forward")} />
                    <Btn label={tr("tpl.reculer")} icon="↓" onClick={() => restackSel("backward")} />
                    <Btn label={tr("tpl.arrierePlan")} icon="⇊" onClick={() => restackSel("back")} />
                  </div>
                  <div className="wd-row">
                    <Btn label={tr("tpl.dupliquerCtrlD")} icon="⧉" onClick={duplicateSelected} />
                    <Btn label={tr("tpl.supprimerSuppr")} icon="🗑" onClick={removeSelected} />
                  </div>
                </Group>
                {(sel.kind === "text" || sel.kind === "columns") && (
                  <Group label={tr("tpl.cadre")}>
                    <div className="wd-row">
                      <MMInput label={tr("tpl.margeInt")} value={sel.padding ?? 0} min={0} max={20} set={(v) => setSel({ padding: v })} />
                      <MMInput label={tr("tpl.bordure")} value={sel.border ?? 0} min={0} max={3} step={0.1} set={(v) => setSel({ border: v })} />
                    </div>
                    <div className="wd-row">
                      <ColorPicker label={tr("tpl.couleurDeBordure")} value={sel.borderColor} onPick={(c) => setSel({ borderColor: c ?? "" })} />
                      <ColorPicker label={tr("tpl.fond")} value={sel.background} onPick={(c) => setSel({ background: c ?? "" })} />
                      {(["top", "middle", "bottom"] as const).map((v) => (
                        <Btn key={v} label={tr(({ top: "tpl.texteEnHaut", middle: "tpl.texteAuMilieu", bottom: "tpl.texteEnBas" } as const)[v])} icon={{ top: "⤒", middle: "↕", bottom: "⤓" }[v]} active={(sel.valign ?? "top") === v} onClick={() => setSel({ valign: v })} />
                      ))}
                      <Btn label={tr("tpl.modifierLeTexte")} icon="✎" onClick={() => selection && startEditing(selection.band, sel)} />
                    </div>
                  </Group>
                )}
                {sel.kind === "columns" && (
                  <Group label={tr("tpl.colonnesLargeurs")}>
                    <div className="wd-row">
                      {(sel.columns ?? []).map((c, n) => (
                        <MMInput key={n} label={`C${n + 1}`} suffix="part" value={c.weight} min={0.1} max={100} step={0.5}
                          set={(v) => setSel({ columns: (sel.columns ?? []).map((x, k) => (k === n ? { ...x, weight: v } : x)) })} />
                      ))}
                    </div>
                    <div className="wd-row">
                      <Btn label={tr("tpl.ajouterUneColonne")} icon="+" disabled={(sel.columns?.length ?? 0) >= 6} onClick={() => setSel({ columns: [...(sel.columns ?? []), { weight: 1, html: "<p></p>" }] })} />
                      <Btn label={tr("tpl.retirerLaDerniereColonne")} icon="−" disabled={(sel.columns?.length ?? 0) <= 1} onClick={() => setSel({ columns: (sel.columns ?? []).slice(0, -1) })} />
                    </div>
                  </Group>
                )}
                {sel.kind === "image" && (
                  <>
                    <Group label={tr("tpl.image")}>
                      <div className="wd-row">
                        <label className="hf-check">
                          <input type="checkbox" checked={Boolean(sel.keepRatio)} onChange={(e) => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, keepRatio: e.target.checked }, i.w, i.h, "w"))} />
                          {tr("tpl.conserverLesProportions")}
                        </label>
                      </div>
                      <div className="wd-row">
                        <Btn label={tr("tpl.tailleDorigine")} icon="1:1" onClick={() => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, keepRatio: true }, i.w, i.h, "w"))} />
                        <Btn label={tr("tpl.remplacerLimage")} wide icon="⟳" onClick={() => { replaceTarget.current = selection; chooseImage(); }} />
                      </div>
                    </Group>
                    <Group label={tr("tpl.rogner")}>
                      <div className="wd-row">
                        <MMInput label={tr("tpl.haut")} suffix="%" value={sel.cropTop ?? 0} min={0} max={45} step={1} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, cropTop: v }, i.w, i.h, "w"))} />
                        <MMInput label={tr("tpl.bas")} suffix="%" value={sel.cropBottom ?? 0} min={0} max={45} step={1} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, cropBottom: v }, i.w, i.h, "w"))} />
                      </div>
                      <div className="wd-row">
                        <MMInput label={tr("tpl.gauche")} suffix="%" value={sel.cropLeft ?? 0} min={0} max={45} step={1} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, cropLeft: v }, i.w, i.h, "w"))} />
                        <MMInput label={tr("tpl.droite")} suffix="%" value={sel.cropRight ?? 0} min={0} max={45} step={1} set={(v) => selection && updateItem(selection.band, selection.id, (i) => resized({ ...i, cropRight: v }, i.w, i.h, "w"))} />
                      </div>
                    </Group>
                  </>
                )}
                {sel.kind === "line" && (
                  <Group label={tr("tpl.ligne")}>
                    <div className="wd-row">
                      <MMInput label={tr("tpl.epaisseur")} value={sel.thickness ?? 0.3} min={0.1} max={5} step={0.1} set={(v) => setSel({ thickness: v })} />
                      <ColorPicker label={tr("tpl.couleurDeLaLigne")} value={sel.color} onPick={(c) => setSel({ color: c ?? "#02522a" })} />
                    </div>
                  </Group>
                )}
              </>
            )}
          </div>
        </div>

        {notice && (
          <div className={`wd-notice ${notice.kind}`} role={notice.kind === "error" ? "alert" : "status"}>
            <span>{notice.text}</span>
            <button type="button" className="wd-mini" onClick={() => setNotice(null)}>OK</button>
          </div>
        )}

        <div className="hf-body">
          <div className="hf-canvas-col">
            <div className="hf-canvas-bar">
              {frames.firstPageDifferent ? (
                <div role="tablist" aria-label={tr("tpl.pageAffichee")} className="hf-page-tabs">
                  <button type="button" role="tab" aria-selected={page === "first"} className={page === "first" ? "active" : ""} onClick={() => { setPage("first"); setSelection(null); setEditing(null); }}>{tr("tpl.premierePage")}</button>
                  <button type="button" role="tab" aria-selected={page === "other"} className={page === "other" ? "active" : ""} onClick={() => { setPage("other"); setSelection(null); setEditing(null); }}>{tr("tpl.pagesSuivantes")}</button>
                </div>
              ) : (
                <span className="hf-hint">{tr("tpl.toutesLesPages")}</span>
              )}
              <label className="hf-zoom">
                {tr("tpl.zoom")}
                <input type="range" min={0.5} max={2} step={0.05} value={zoom} onChange={(e) => setZoom(Number(e.target.value))} aria-label={tr("tpl.zoom")} />
                <span>{Math.round(zoom * 100)} %</span>
              </label>
            </div>
            <div className="hf-scroll" onPointerDown={(e) => { if (e.target === e.currentTarget) { setSelection(null); setEditing(null); } }}>
              <div className="hf-page-frame" style={{ width: PAGE_W * PX * zoom, height: PAGE_H * PX * zoom }}>
                <div className="hf-page" style={{ width: PAGE_W * PX, height: PAGE_H * PX, transform: `scale(${zoom})` }} data-testid="hf-page">
                  <div className="hf-margins" style={{ left: MARGIN.left * PX, right: MARGIN.right * PX, top: Math.max(20, frames[headerBand].heightMm + 2) * PX, bottom: Math.max(20, frames[footerBand].heightMm + 2) * PX }}>
                    <span>{tr("tpl.corpsDuDocument")}</span>
                  </div>
                  {renderBand(headerBand, false)}
                  {renderBand(footerBand, true)}
                </div>
              </div>
            </div>
          </div>
          {showPreview && (
            <aside className="hf-preview" aria-label={tr("tpl.apercuPdf")}>
              <div className="hf-preview-head">{previewState || tr("tpl.apercuPdf")}</div>
              <div className="hf-preview-pages">{pdf ? <PdfPreview pdfBase64={pdf} zoom={0.55} /> : null}</div>
            </aside>
          )}
        </div>
      </div>
    </div>
  );
  return createPortal(content, document.body);
}
