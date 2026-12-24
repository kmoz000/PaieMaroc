// Word-like WYSIWYG editor of the HR document templates (Paramètres › Modèles).
// Loaded lazily by ../template-editor.tsx.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { readImageDataURL } from "../image-file";
import { EditorContent, useEditor, type Editor } from "@tiptap/react";
import {
  CheckDocumentTemplate,
  DeleteDocumentTemplate,
  GetCompanySettings,
  GetLetterhead,
  ListDocumentTemplateHistory,
  ListDocumentTemplates,
  ListEmployees,
  PreviewHRDocumentPDF,
  SaveDocumentTemplate,
  SaveTemplatePreviewPDF,
} from "../../wailsjs/go/main/App";
import { confirmDialog, promptDialog } from "../ui-dialogs";
import {
  FONTS,
  MM,
  countWords,
  marginMM,
  normalizePage,
  templateHtml,
  templateIdFromTitle,
  textToChips,
  toStorageHtml,
  unknownPlaceholders,
  usedPlaceholders,
  type DocTemplate,
  type PageGeometry,
  type PageSetup,
  type Placeholder,
  type TemplateIssue,
  type TemplateVersion,
} from "./helpers";
import { buildExtensions, paintChip, selectField, type FieldContext } from "./extensions";
import { refreshAssetViews, type AssetSignatory, type AssetSource } from "./doc-assets";
import Ribbon from "./ribbon";
import PdfPreview from "./pdf-preview";
import BuiltinPayslipModel from "./builtin-payslip";
import { importDocx } from "./docx-import";
import { FrameBandView } from "./frame-view";
import { fieldValues, normalizeFrames, type Frames } from "./frames";
import "./template-editor.css";
import { Select } from "../ds-select";
import { BusyButton } from "../form-controls";
import { intlLocale, t as tr } from "../i18n";

type Company = { name: string; address: string; city: string; ice: string; if: string; rc: string; patente: string; affiliateCnss: string };
type Letterhead = {
  logoPng: string;
  logoPosition: string;
  tagline: string;
  legalForm: string;
  capital: string;
  phone: string;
  email: string;
  website: string;
  footerLine: string;
  hideFooter: boolean;
  /** Designed header/footer: when enabled it replaces the classic letterhead on every page. */
  layout?: Frames | null;
  stampPng?: string;
  signatories?: AssetSignatory[];
};
type EmployeeOption = { id: string; firstName: string; lastName: string };
type Draft = { savedAt: string; title: string; body: string; page: PageSetup };
type Notice = { kind: "info" | "error" | "success"; text: string } | null;
type Suggest = { query: string; from: number; to: number; x: number; y: number; index: number } | null;

const PAGE_GAP = 28; // px between pages (unscaled)
const CATEGORY_ORDER = ["Salarié", "Contrat", "Paie", "Société", "STC", "Document"];
const draftKey = (id: string) => `paiemaroc.template-draft.${id}`;
const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : tr("tpl.operationImpossible");
const today = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const cssFont = (f: string) =>
  ({
    Arial: "Arial, Helvetica, sans-serif",
    Helvetica: "Helvetica, Arial, sans-serif",
    "Times New Roman": "'Times New Roman', Times, serif",
    Georgia: "Georgia, 'Times New Roman', serif",
    "Courier New": "'Courier New', Courier, monospace",
  })[f] ?? "Helvetica, Arial, sans-serif";

/** The editor DOM, or null while TipTap is not mounted (v3 throws on early view access). */
function viewDom(editor: Editor | null | undefined): HTMLElement | null {
  try {
    return editor && !editor.isDestroyed ? (editor.view.dom as HTMLElement) : null;
  } catch {
    return null;
  }
}

function assetSource(l: Letterhead | null): AssetSource {
  return { stampPng: l?.stampPng ?? "", signatories: l?.signatories ?? [] };
}

function readDraft(id: string): Draft | null {
  try {
    const raw = localStorage.getItem(draftKey(id));
    return raw ? (JSON.parse(raw) as Draft) : null;
  } catch {
    return null;
  }
}

function capitalText(capital: string) {
  const c = capital.trim();
  if (!c) return "";
  const digits = c.replace(/[\s .,]/g, "");
  if (/^\d+$/.test(digits) && !/[.,]/.test(c)) return `${new Intl.NumberFormat("fr-FR").format(Number(digits))} MAD`;
  return c;
}

/** Same legal line as hrdocs.FooterLine. */
export function footerLine(c: Company | null, l: Letterhead | null) {
  if (l?.footerLine?.trim()) return l.footerLine.trim();
  const parts: string[] = [];
  const add = (prefix: string, value?: string) => {
    if (value?.trim()) parts.push(prefix + value.trim());
  };
  add("", c?.name);
  add("", l?.legalForm);
  add("au capital de ", l ? capitalText(l.capital ?? "") : "");
  add("RC ", c?.rc);
  add("IF ", c?.if);
  add("ICE ", c?.ice);
  add("CNSS ", c?.affiliateCnss);
  add("Patente ", c?.patente);
  add("", [c?.address?.trim(), c?.city?.trim()].filter(Boolean).join(", "));
  return parts.join(" · ");
}

function freshTemplate(id: string, title: string): DocTemplate {
  const safe = title.replace(/[<>&"]/g, "");
  return {
    id,
    title,
    body:
      `<h1 style="text-align:center">${safe}</h1>` +
      `<p style="text-align:justify">Nous soussignés, <span data-placeholder="societe.nom">{{societe.nom}}</span>, …</p>` +
      `<p>Fait pour servir et valoir ce que de droit.</p>` +
      `<p style="text-align:right"><span data-placeholder="lieu_date">{{lieu_date}}</span></p>` +
      `<p><span data-placeholder="bloc_signature">{{bloc_signature}}</span></p>`,
    format: "html",
    page: normalizePage(null),
    needsExitDate: false,
    builtin: false,
    modified: false,
  };
}

const ZOOM_STORAGE_KEY = "paiemaroc.templateEditor.zoom";

const clampZoom = (value: number) => Math.max(0.5, Math.min(2, Math.round(value * 100) / 100));

/** Zoom that fits the page width in a canvas `width` px wide (24 px margin each side). */
export function fitZoom(width: number, pageWidth: number): number {
  return Math.max(0.5, Math.min(2, Math.floor(((width - 48) / pageWidth) * 100) / 100));
}

/** Saved zoom: "fit" (default) or a manual factor. */
export function readStoredZoom(): "fit" | number {
  try {
    const value = window.localStorage.getItem(ZOOM_STORAGE_KEY);
    const n = Number(value);
    if (value && value !== "fit" && Number.isFinite(n) && n >= 0.5 && n <= 2) return n;
  } catch {
    // storage unavailable
  }
  return "fit";
}

function storeZoom(value: string) {
  try {
    window.localStorage.setItem(ZOOM_STORAGE_KEY, value);
  } catch {
    // not persisted
  }
}

export default function TemplateWorkspace({ isAdmin }: { isAdmin: boolean }) {
  const [templates, setTemplates] = useState<DocTemplate[]>([]);
  const [placeholders, setPlaceholders] = useState<Placeholder[]>([]);
  const [fonts, setFonts] = useState<string[]>(FONTS);
  const [current, setCurrent] = useState<DocTemplate | null>(null);
  const [unsaved, setUnsaved] = useState<string[]>([]);
  const [dirty, setDirty] = useState(false);
  const [company, setCompany] = useState<Company | null>(null);
  const [letterhead, setLetterhead] = useState<Letterhead | null>(null);
  const [notice, setNotice] = useState<Notice>(null);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [issues, setIssues] = useState<TemplateIssue[]>([]);
  const [side, setSide] = useState<"champs" | "verif" | "historique">("champs");
  const [search, setSearch] = useState("");
  // Zoom: "fit page width" by default (no cut page on narrow windows); a manual
  // zoom is remembered on this computer, as is going back to "Largeur de page".
  const [zoomMode, setZoomMode] = useState<"fit" | "manual">(() => (readStoredZoom() === "fit" ? "fit" : "manual"));
  const [zoom, setZoomValue] = useState(() => {
    const stored = readStoredZoom();
    return stored === "fit" ? 1 : stored;
  });
  const setZoom = useCallback((value: number | ((current: number) => number)) => {
    setZoomMode("manual");
    setZoomValue((current) => {
      const next = clampZoom(typeof value === "function" ? value(current) : value);
      storeZoom(String(next));
      return next;
    });
  }, []);
  const [showRuler, setShowRuler] = useState(true);
  const [showExamples, setShowExamples] = useState(false);
  const [pages, setPages] = useState(1);
  const [pageNo, setPageNo] = useState(1);
  const [words, setWords] = useState(0);
  const [lhHeight, setLhHeight] = useState(0);
  const [draftOffer, setDraftOffer] = useState<Draft | null>(null);
  const [history, setHistory] = useState<TemplateVersion[] | null>(null);
  const [historyView, setHistoryView] = useState<number>(-1);
  const [employees, setEmployees] = useState<EmployeeOption[]>([]);
  const [employeeId, setEmployeeId] = useState("");
  const [previewOpen, setPreviewOpen] = useState(false);
  // The built-in payslip entry (read-only preview); the editor stays mounted.
  const [payslipModel, setPayslipModel] = useState(false);
  const [preview, setPreview] = useState<{ pdf: string; pages: number } | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [previewBusy, setPreviewBusy] = useState(false);
  const [suggest, setSuggest] = useState<Suggest>(null);
  const [loadKey, setLoadKey] = useState(0);
  const [changeTick, setChangeTick] = useState(0);

  const placeholdersRef = useRef<Placeholder[]>([]);
  const showExamplesRef = useRef(false);
  const letterheadRef = useRef<Letterhead | null>(null);
  const geometryRef = useRef<PageGeometry | null>(null);
  const initialContent = useRef("<p></p>");
  const suggestRef = useRef<Suggest>(null);
  const suggestItemsRef = useRef<Placeholder[]>([]);
  const pageHRef = useRef(297 * MM);
  const lhRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLDivElement | null>(null);
  const [canvasEl, setCanvasEl] = useState<HTMLDivElement | null>(null);
  const stackRef = useRef<HTMLDivElement>(null);
  const docxInput = useRef<HTMLInputElement>(null);
  const editorRef = useRef<Editor | null>(null);
  placeholdersRef.current = placeholders;
  showExamplesRef.current = showExamples;
  letterheadRef.current = letterhead;
  // Stamp / signature blocks show the real images once the letterhead is loaded.
  useEffect(() => refreshAssetViews(), [letterhead]);
  suggestRef.current = suggest;

  const fieldContext = useMemo<FieldContext>(
    () => ({
      info: (key) => {
        const p = placeholdersRef.current.find((x) => x.key === key);
        if (p) return { label: p.label, example: p.example, block: Boolean(p.block), known: true };
        return { label: key, example: "", block: false, known: placeholdersRef.current.length === 0 };
      },
      showExamples: () => showExamplesRef.current,
    }),
    [],
  );

  const page = useMemo(() => normalizePage(current?.page), [current?.page]);
  const readOnly = !isAdmin;

  // ---------- editor ----------

  const pickSuggestion = useCallback((p: Placeholder) => {
    const e = editorRef.current;
    const s = suggestRef.current;
    if (!e || !s) return;
    e.chain().focus().deleteRange({ from: s.from, to: s.to }).run();
    e.commands.insertField(p.key, Boolean(p.block));
    setSuggest(null);
  }, []);

  const updateSuggest = useCallback((e: Editor) => {
    const { state, view } = e;
    const { $from, empty } = state.selection;
    if (!empty || !e.isEditable) return setSuggest(null);
    const before = $from.parent.textBetween(Math.max(0, $from.parentOffset - 40), $from.parentOffset, undefined, "￼");
    const m = before.match(/\{\{\s*([a-zA-Zéèêàâçùûôî_. ]*)$/);
    if (!m) return setSuggest(null);
    let coords = { left: 0, bottom: 0 };
    try {
      coords = view.coordsAtPos($from.pos);
    } catch {
      /* no layout (tests) */
    }
    setSuggest((prev) => ({ query: m[1], from: $from.pos - m[0].length, to: $from.pos, x: coords.left, y: coords.bottom + 4, index: prev?.query === m[1] ? prev.index : 0 }));
  }, []);

  const updateStatus = useCallback((e: Editor) => {
    setWords(countWords(e.state.doc.textBetween(0, e.state.doc.content.size, " ", " ")));
    const stack = stackRef.current;
    if (!stack) return;
    try {
      const coords = e.view.coordsAtPos(e.state.selection.from);
      const rect = stack.getBoundingClientRect();
      const scale = stack.offsetHeight ? rect.height / stack.offsetHeight : 1;
      const y = (coords.top - rect.top) / (scale || 1);
      setPageNo(Math.max(1, Math.floor(y / (pageHRef.current + PAGE_GAP)) + 1));
    } catch {
      /* no layout (tests) */
    }
  }, []);

  const editor = useEditor(
    {
      extensions: buildExtensions({
        context: fieldContext,
        logoSrc: () => (letterheadRef.current?.logoPng ? `data:image/png;base64,${letterheadRef.current.logoPng}` : ""),
        assets: () => assetSource(letterheadRef.current),
        pagination: {
          geometry: () => geometryRef.current,
          onPages: (n) => setPages((p) => (p === n ? p : n)),
        },
      }),
      content: initialContent.current,
      editable: isAdmin,
      immediatelyRender: true,
      shouldRerenderOnTransaction: false,
      editorProps: {
        attributes: { class: "wd-doc", spellcheck: "true", lang: "fr", "aria-label": "Contenu du modèle" },
        handleKeyDown: (_view, event) => {
          const s = suggestRef.current;
          const items = suggestItemsRef.current;
          if (!s || !items.length) return false;
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            const delta = event.key === "ArrowDown" ? 1 : -1;
            setSuggest({ ...s, index: (s.index + delta + items.length) % items.length });
            return true;
          }
          if ((event.key === "Enter" || event.key === "Tab") && items[s.index]) {
            pickSuggestion(items[s.index]);
            return true;
          }
          if (event.key === "Escape") {
            setSuggest(null);
            return true;
          }
          return false;
        },
      },
      onCreate: ({ editor: e }) => {
        editorRef.current = e;
        updateStatus(e);
      },
      onUpdate: ({ editor: e }) => {
        setDirty(true);
        setChangeTick((t) => t + 1);
        updateSuggest(e);
        updateStatus(e);
      },
      onSelectionUpdate: ({ editor: e }) => {
        updateSuggest(e);
        updateStatus(e);
      },
    },
    [loadKey],
  );
  editorRef.current = editor;

  useEffect(() => {
    if (editor && editor.isEditable !== isAdmin) editor.setEditable(isAdmin);
  }, [editor, isAdmin]);

  const refreshChips = useCallback(() => {
    const dom = viewDom(editorRef.current);
    dom?.querySelectorAll<HTMLElement>("[data-chip-key]").forEach((el) => paintChip(el, el.dataset.chipKey ?? "", fieldContext));
  }, [fieldContext]);

  useEffect(refreshChips, [placeholders, showExamples, editor, refreshChips, changeTick]);

  useEffect(() => {
    // Logo images read the letterhead lazily: repaint them when it arrives.
    const src = letterhead?.logoPng ? `data:image/png;base64,${letterhead.logoPng}` : "";
    if (src) viewDom(editor)?.querySelectorAll<HTMLImageElement>("img.wd-logo").forEach((img) => (img.src = src));
  }, [letterhead, editor, changeTick]);

  // ---------- data loading ----------

  const loadIntoEditor = useCallback((t: DocTemplate, body?: string) => {
    initialContent.current = textToChips(body ?? templateHtml(t)) || "<p></p>";
    setCurrent({ ...t, page: normalizePage(t.page) });
    setDirty(false);
    setIssues([]);
    setPreview(null);
    setSuggest(null);
    setHistory(null);
    setHistoryView(-1);
    setWarnings([]);
    setLoadKey((k) => k + 1);
    const draft = readDraft(t.id);
    setDraftOffer(draft && (draft.body !== toStorageHtml(templateHtml(t)) || draft.title !== t.title) ? draft : null);
  }, []);

  const load = useCallback(
    async (selectId?: string) => {
      const catalog = (await ListDocumentTemplates()) as unknown as { templates: DocTemplate[]; placeholders: Placeholder[]; fonts?: string[] };
      setTemplates(catalog.templates ?? []);
      setPlaceholders(catalog.placeholders ?? []);
      if (catalog.fonts?.length) setFonts(catalog.fonts);
      const next = (catalog.templates ?? []).find((t) => t.id === selectId) ?? catalog.templates?.[0];
      if (next) loadIntoEditor(next);
    },
    [loadIntoEditor],
  );

  useEffect(() => {
    void load().catch((reason) => setNotice({ kind: "error", text: errorText(reason) }));
    GetCompanySettings()
      .then((c) => setCompany(c as unknown as Company))
      .catch(() => undefined);
    GetLetterhead()
      .then((l) => setLetterhead(l as unknown as Letterhead))
      .catch(() => undefined);
    ListEmployees("", "", 200)
      .then((result) => {
        const items = ((result as unknown as { items?: EmployeeOption[] })?.items ?? []) as EmployeeOption[];
        setEmployees(items);
        if (items[0]) setEmployeeId(items[0].id);
      })
      .catch(() => undefined);
  }, [load]);

  // ---------- body / template snapshot ----------

  const snapshot = useCallback((): DocTemplate | null => {
    if (!current) return null;
    const body = editorRef.current ? toStorageHtml(editorRef.current.getHTML()) : current.body;
    return { ...current, body, format: "html", page: normalizePage(current.page) };
  }, [current]);

  const patchCurrent = (patch: Partial<DocTemplate>) => {
    setCurrent((c) => (c ? { ...c, ...patch } : c));
    setDirty(true);
    setChangeTick((t) => t + 1);
  };
  const setPage = (patch: Partial<PageSetup>) => patchCurrent({ page: { ...page, ...patch } });

  // Autosave the draft in localStorage (debounced).
  useEffect(() => {
    if (!dirty || !current || readOnly) return;
    const timer = window.setTimeout(() => {
      const t = snapshot();
      if (!t) return;
      try {
        const draft: Draft = { savedAt: new Date().toISOString(), title: t.title, body: t.body, page: t.page };
        localStorage.setItem(draftKey(t.id), JSON.stringify(draft));
      } catch {
        /* storage full */
      }
    }, 1000);
    return () => window.clearTimeout(timer);
  }, [changeTick, dirty, current, snapshot, readOnly]);

  // Server-side validation (debounced).
  useEffect(() => {
    if (!current) return;
    const timer = window.setTimeout(() => {
      const t = snapshot();
      if (!t) return;
      CheckDocumentTemplate(t as never)
        .then((list) => setIssues(((list ?? []) as TemplateIssue[]).filter(Boolean)))
        .catch(() => undefined);
    }, 700);
    return () => window.clearTimeout(timer);
  }, [changeTick, current, snapshot, loadKey]);

  useEffect(() => {
    if (!dirty) return;
    const guard = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [dirty]);

  const unknown = useMemo(() => {
    const body = editorRef.current ? toStorageHtml(editorRef.current.getHTML()) : current?.body ?? "";
    return placeholders.length ? unknownPlaceholders(body, placeholders) : [];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [changeTick, placeholders, loadKey, editor]);

  const allIssues = useMemo(() => {
    const seen = new Set(issues.map((i) => i.placeholder).filter(Boolean));
    return [...issues, ...unknown.filter((k) => !seen.has(k)).map((k) => ({ placeholder: k, message: tr("tpl.champInconnu", { field: `{{${k}}}` }) }))];
  }, [issues, unknown]);

  // ---------- actions ----------

  const confirmDiscard = async () =>
    !dirty ||
    (await confirmDialog({
      title: tr("tpl.modificationsNonEnregistrees"),
      message: tr("tpl.desModificationsNeSontPas"),
      confirmLabel: tr("tpl.abandonner"),
      danger: true,
    }));

  async function choose(id: string) {
    if (id === current?.id || !(await confirmDiscard())) return;
    const t = templates.find((x) => x.id === id);
    if (t) loadIntoEditor(t);
  }

  function uniqueId(title: string) {
    let id = templateIdFromTitle(title);
    while (templates.some((t) => t.id === id)) id = `${id.slice(0, 36)}_${Math.floor(Math.random() * 900 + 100)}`;
    return id;
  }

  async function createTemplate() {
    if (!(await confirmDiscard())) return;
    const title = await promptDialog({ title: tr("tpl.nouveauModele"), message: tr("tpl.titreDuNouveauModele") });
    if (!title?.trim()) return;
    const fresh = freshTemplate(uniqueId(title), title.trim().slice(0, 80));
    setTemplates((list) => [...list, fresh]);
    setUnsaved((ids) => [...ids, fresh.id]);
    loadIntoEditor(fresh);
  }

  async function duplicateTemplate() {
    const t = snapshot();
    if (!t) return;
    const title = await promptDialog({ title: tr("tpl.dupliquerLeModele"), message: tr("tpl.titreDeLaCopie"), defaultValue: `Copie de ${t.title}` });
    if (!title?.trim()) return;
    const copy: DocTemplate = { ...t, id: uniqueId(title), title: title.trim().slice(0, 80), builtin: false, modified: false };
    setTemplates((list) => [...list, copy]);
    setUnsaved((ids) => [...ids, copy.id]);
    loadIntoEditor(copy);
  }

  async function renameTemplate() {
    if (!current) return;
    const title = await promptDialog({ title: tr("tpl.renommerLeModele"), message: tr("tpl.nouveauTitre"), defaultValue: current.title });
    if (title?.trim() && title.trim() !== current.title) patchCurrent({ title: title.trim().slice(0, 80) });
  }

  async function save() {
    const t = snapshot();
    if (!t || readOnly) return;
    setBusy(true);
    try {
      const saved = (await SaveDocumentTemplate(t as never)) as unknown as DocTemplate;
      const result = saved && saved.id ? saved : t;
      setUnsaved((ids) => ids.filter((id) => id !== result.id));
      setTemplates((list) => (list.some((x) => x.id === result.id) ? list.map((x) => (x.id === result.id ? result : x)) : [...list, result]));
      setCurrent((c) => (c ? { ...c, builtin: result.builtin, modified: result.modified, title: result.title, needsExitDate: result.needsExitDate } : c));
      setDirty(false);
      setDraftOffer(null);
      localStorage.removeItem(draftKey(result.id));
      setHistory(null);
      setNotice({ kind: "success", text: tr("tpl.modeleEnregistre") });
    } catch (reason) {
      setNotice({ kind: "error", text: errorText(reason) });
    } finally {
      setBusy(false);
    }
  }

  async function resetOrDelete() {
    if (!current) return;
    const builtin = current.builtin;
    const question = builtin
      ? tr("tpl.retablirLeModeleConfirm", { title: current.title })
      : tr("tpl.supprimerDefinitivementLeModele", { title: current.title });
    if (!(await confirmDialog({ title: builtin ? tr("tpl.retablirLeModele") : tr("tpl.supprimerLeModele"), message: question, confirmLabel: builtin ? tr("tpl.retablir") : tr("common.delete"), danger: true }))) return;
    setBusy(true);
    try {
      localStorage.removeItem(draftKey(current.id));
      if (unsaved.includes(current.id)) {
        setUnsaved((ids) => ids.filter((id) => id !== current.id));
        const rest = templates.filter((t) => t.id !== current.id);
        setTemplates(rest);
        if (rest[0]) loadIntoEditor(rest[0]);
      } else {
        await DeleteDocumentTemplate(current.id);
        await load(builtin ? current.id : undefined);
      }
      setDirty(false);
      setNotice({ kind: "success", text: builtin ? tr("tpl.modeleParDefautRetabli") : tr("tpl.modeleSupprime") });
    } catch (reason) {
      setNotice({ kind: "error", text: errorText(reason) });
    } finally {
      setBusy(false);
    }
  }

  function replaceContent(body: string, patch: Partial<DocTemplate>) {
    if (!current) return;
    initialContent.current = textToChips(body) || "<p></p>";
    setCurrent({ ...current, ...patch });
    setLoadKey((k) => k + 1);
    setDirty(true);
    setChangeTick((t) => t + 1);
  }

  function restoreDraft() {
    if (!draftOffer) return;
    replaceContent(draftOffer.body, { title: draftOffer.title, page: normalizePage(draftOffer.page) });
    setDraftOffer(null);
  }

  function discardDraft() {
    if (current) localStorage.removeItem(draftKey(current.id));
    setDraftOffer(null);
  }

  async function openHistory() {
    setSide("historique");
    if (!current || unsaved.includes(current.id)) return setHistory([]);
    try {
      setHistory(((await ListDocumentTemplateHistory(current.id)) ?? []) as unknown as TemplateVersion[]);
    } catch (reason) {
      setHistory([]);
      setNotice({ kind: "error", text: errorText(reason) });
    }
  }

  async function restoreVersion(v: TemplateVersion) {
    if (!(await confirmDiscard())) return;
    replaceContent(templateHtml(v), { title: v.title || current?.title || "", page: normalizePage(v.page) });
    setHistoryView(-1);
    setNotice({ kind: "info", text: tr("tpl.versionRestauree") });
  }

  const previewInput = useCallback(
    (t: DocTemplate) => {
      const used = usedPlaceholders(t.body);
      const needsExit = t.needsExitDate || used.some((k) => k === "date_sortie" || k.startsWith("stc.") || k === "tableau_stc");
      const input: Record<string, unknown> = { kind: t.id, employeeId, issueDate: today(), exitDate: "", signatoryName: "", signatoryTitle: "" };
      if (needsExit) {
        input.exitDate = today();
        input.stc = {
          reason: "licenciement",
          monthlyGrossCentimes: 0,
          daysWorkedLastMonth: 26,
          remainingLeaveDays: 0,
          noticeDaysPaid: 0,
          otherCentimes: 0,
          advancesCentimes: 0,
          hireDate: "",
          exitDate: "",
        };
      }
      return input;
    },
    [employeeId],
  );

  const runPreview = useCallback(async () => {
    const t = snapshot();
    if (!t) return;
    if (!employeeId) return setPreviewError(tr("tpl.choisissezUnSalariePourLapercu"));
    setPreviewBusy(true);
    try {
      const pdf = (await PreviewHRDocumentPDF(previewInput(t) as never, t as never)) as unknown as { pdfBase64: string; pages: number };
      setPreview({ pdf: pdf.pdfBase64, pages: pdf.pages });
      setPreviewError("");
    } catch (reason) {
      setPreviewError(errorText(reason));
    } finally {
      setPreviewBusy(false);
    }
  }, [snapshot, employeeId, previewInput]);

  useEffect(() => {
    if (!previewOpen) return;
    const timer = window.setTimeout(() => void runPreview(), 900);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [previewOpen, employeeId, changeTick, loadKey]);

  async function exportPdf() {
    const t = snapshot();
    if (!t) return;
    if (!employeeId) return setNotice({ kind: "error", text: tr("tpl.aucunSalarieDisponiblePdf") });
    try {
      const saved = (await SaveTemplatePreviewPDF(previewInput(t) as never, t as never)) as unknown as { path: string };
      if (saved?.path) setNotice({ kind: "success", text: tr("tpl.pdfEnregistre", { path: saved.path }) });
    } catch (reason) {
      setNotice({ kind: "error", text: errorText(reason) });
    }
  }

  async function onDocx(file: File) {
    const e = editorRef.current;
    if (!e) return;
    if (!/\.docx$/i.test(file.name)) return setNotice({ kind: "error", text: "Choisissez un fichier Word .docx." });
    if (!e.isEmpty && !(await confirmDialog({ message: tr("tpl.remplacerLeContenuParWord"), confirmLabel: tr("tpl.remplacer"), danger: true }))) return;
    setBusy(true);
    try {
      const result = await importDocx(file);
      e.chain().focus().setContent(result.html || "<p></p>").run();
      setDirty(true);
      setChangeTick((t) => t + 1);
      setWarnings(result.warnings);
      setNotice({ kind: "success", text: tr("tpl.documentWordImporte") });
    } catch (reason) {
      setNotice({ kind: "error", text: `Import impossible : ${errorText(reason)}` });
    } finally {
      setBusy(false);
    }
  }

  function onImage(file: File, kind: "png" | "jpeg") {
    // The data URL's MIME comes from the bytes: Windows may report an empty
    // File.type, and the server keeps only data:image/png|jpeg images.
    void readImageDataURL(file, kind).then((src) => {
      const contentWidth = ((page.landscape ? 297 : 210) - marginMM(page.marginLeft) - marginMM(page.marginRight)) * MM;
      const probe = new window.Image();
      probe.onload = () => {
        const width = Math.round(Math.min(contentWidth, probe.naturalWidth || contentWidth, 700));
        editorRef.current?.chain().focus().insertContent({ type: "image", attrs: { src, width } }).run();
      };
      probe.onerror = () => setNotice({ kind: "error", text: "Image illisible." });
      probe.src = src;
    }, (e: unknown) => setNotice({ kind: "error", text: e instanceof Error ? e.message : String(e) }));
  }

  function jumpToIssue(issue: TemplateIssue) {
    if (issue.placeholder && editorRef.current) selectField(editorRef.current.view, issue.placeholder);
  }

  // ---------- page geometry ----------

  const pageW = (page.landscape ? 297 : 210) * MM;
  const pageH = (page.landscape ? 210 : 297) * MM;
  pageHRef.current = pageH;
  const mt = marginMM(page.marginTop) * MM;
  const mb = marginMM(page.marginBottom) * MM;
  const ml = marginMM(page.marginLeft) * MM;
  const mr = marginMM(page.marginRight) * MM;
  const showHeader = !page.hideHeader;
  const showFooter = !page.hideFooter && !letterhead?.hideFooter;
  const lhTop = Math.max(8, marginMM(page.marginTop) - 8) * MM;
  // A designed header/footer (same rules as the PDF writer): the header is on
  // every page and the body starts below it; the body stops above the footer.
  const frames = letterhead?.layout?.enabled ? normalizeFrames(letterhead.layout) : null;
  const firstDifferent = Boolean(frames?.firstPageDifferent);
  const bandTop = (band: "header" | "firstHeader") => (frames && showHeader ? Math.max(mt, (frames[band].heightMm + 2) * MM) : mt);
  const bandBottom = (band: "footer" | "firstFooter") => (frames && showFooter ? Math.max(mb, (frames[band].heightMm + 2) * MM) : mb);
  const topOther = bandTop("header");
  const bottomOther = bandBottom("footer");
  const topFirst = firstDifferent ? bandTop("firstHeader") : topOther;
  const bottomFirst = firstDifferent ? bandBottom("firstFooter") : bottomOther;
  const contentTop0 = frames ? topFirst : showHeader ? Math.max(lhTop + lhHeight + 8 * MM, mt) : mt;
  const geometry: PageGeometry = frames
    ? { contentHeight: pageH - topOther - bottomOther, firstContentHeight: pageH - topFirst - bottomFirst, gap: bottomOther + PAGE_GAP + topOther }
    : { contentHeight: pageH - mt - mb, firstContentHeight: pageH - contentTop0 - mb, gap: mb + PAGE_GAP + mt };
  geometryRef.current = geometry;
  const totalH = pages * pageH + (pages - 1) * PAGE_GAP;

  useLayoutEffect(() => {
    setLhHeight(lhRef.current?.offsetHeight ?? 0);
  }, [company, letterhead, showHeader, page.marginLeft, page.marginRight, page.landscape, current?.id]);

  useEffect(() => {
    (viewDom(editor) as (HTMLElement & { repaginate?: () => void }) | null)?.repaginate?.();
  }, [editor, geometry.contentHeight, geometry.firstContentHeight, geometry.gap, page.fontFamily, page.fontSize, page.lineHeight, pageW]);

  const computeFit = useCallback(() => {
    const w = canvasRef.current?.clientWidth ?? 0;
    if (w > 0) setZoomValue(fitZoom(w, pageW));
  }, [pageW]);
  const fitWidth = () => {
    storeZoom("fit");
    setZoomMode("fit");
    computeFit();
  };
  useLayoutEffect(() => {
    if (zoomMode !== "fit" || !canvasEl) return;
    computeFit();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => computeFit());
    observer.observe(canvasEl);
    return () => observer.disconnect();
  }, [zoomMode, canvasEl, computeFit]);

  // ---------- panels ----------

  const grouped = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = placeholders.filter((p) => !q || p.label.toLowerCase().includes(q) || p.key.includes(q));
    const groups = new Map<string, Placeholder[]>();
    for (const p of list) groups.set(p.category || "Autres", [...(groups.get(p.category || "Autres") ?? []), p]);
    const rank = (c: string) => (CATEGORY_ORDER.indexOf(c) < 0 ? 99 : CATEGORY_ORDER.indexOf(c));
    return [...groups].sort((a, b) => rank(a[0]) - rank(b[0]));
  }, [placeholders, search]);

  const suggestItems = useMemo(() => {
    if (!suggest) return [];
    const q = suggest.query.trim().toLowerCase();
    return placeholders.filter((p) => !q || p.label.toLowerCase().includes(q) || p.key.includes(q)).slice(0, 8);
  }, [suggest, placeholders]);
  suggestItemsRef.current = suggestItems;

  const lh = letterhead;
  const frameValues = useMemo(
    () =>
      fieldValues(
        company ?? { name: "", address: "", city: "", ice: "", if: "", rc: "", patente: "", affiliateCnss: "" },
        lh ?? { legalForm: "", capital: "", tagline: "", phone: "", email: "", website: "" },
        footerLine(company, letterhead),
      ),
    [company, lh, letterhead],
  );
  const logoSrc = lh?.logoPng ? `data:image/png;base64,${lh.logoPng}` : "";
  const centered = lh?.logoPosition === "center";
  const contacts = [lh?.phone ? `Tél. ${lh.phone}` : "", lh?.email ?? "", lh?.website ?? ""].filter(Boolean).join(" · ");
  const address = [company?.address?.trim(), company?.city?.trim()].filter(Boolean).join(" — ");
  const isUnsaved = current ? unsaved.includes(current.id) : false;
  const historyItem = history && historyView >= 0 ? history[historyView] : null;

  return (
    <section
      className="wd-root"
      aria-label={tr("tpl.editeurDeModelesDeDocuments")}
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && (e.key ?? "").toLowerCase() === "s") {
          e.preventDefault();
          if (isAdmin && (dirty || isUnsaved)) void save();
        }
      }}
    >
      <aside className="wd-list" aria-label={tr("tpl.modeles")}>
        <div className="wd-list-head">
          <span>{tr("tpl.modeles")}</span>
          <button type="button" className="wd-mini" onClick={createTemplate} disabled={readOnly}>
            {tr("tpl.plusNouveau")}
          </button>
        </div>
        {(["builtin", "custom"] as const).map((kind) => {
          const list = templates.filter((t) => (kind === "builtin" ? t.builtin : !t.builtin));
          if (!list.length) return null;
          return (
            <div key={kind} className="wd-list-group">
              <div className="wd-list-cat">{kind === "builtin" ? tr("tpl.modelesStandard") : tr("tpl.mesModeles")}</div>
              {kind === "builtin" && (
                <button type="button" className={`wd-list-item${payslipModel ? " active" : ""}`} aria-pressed={payslipModel} onClick={() => setPayslipModel(true)}>
                  <span className="wd-list-title">{tr("tpl.bulletinIntegre")}</span>
                </button>
              )}
              {list.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  className={`wd-list-item${t.id === current?.id && !payslipModel ? " active" : ""}`}
                  onClick={() => {
                    const back = payslipModel && t.id === current?.id;
                    setPayslipModel(false);
                    if (!back) void choose(t.id);
                  }}
                >
                  <span className="wd-list-title">{t.id === current?.id ? current.title : t.title}</span>
                  {t.builtin && t.modified && <span className="wd-badge">{tr("tpl.modifie")}</span>}
                  {unsaved.includes(t.id) && <span className="wd-badge new">{tr("tpl.nouveau")}</span>}
                  {t.id === current?.id && dirty && <span className="wd-dot" title={tr("tpl.modificationsNonEnregistrees")} />}
                </button>
              ))}
            </div>
          );
        })}
        {current && !payslipModel && (
          <div className="wd-list-actions">
            <button type="button" className="wd-mini" onClick={duplicateTemplate} disabled={readOnly}>
              {tr("tpl.dupliquer")}
            </button>
            <button type="button" className="wd-mini" onClick={renameTemplate} disabled={readOnly}>
              {tr("tpl.renommer")}
            </button>
            {current.builtin && current.modified && (
              <button type="button" className="wd-mini" onClick={() => void resetOrDelete()} disabled={readOnly || busy}>
                {tr("tpl.retablirLeModeleParDefaut")}
              </button>
            )}
            {!current.builtin && (
              <button type="button" className="wd-mini danger" onClick={() => void resetOrDelete()} disabled={readOnly || busy}>
                {tr("common.delete")}
              </button>
            )}
          </div>
        )}
      </aside>

      {payslipModel && <BuiltinPayslipModel employees={employees} />}
      <div className="wd-main" style={payslipModel ? { display: "none" } : undefined}>
        <div className="wd-titlebar">
          <input
            className="wd-title-input"
            aria-label={tr("tpl.titreDuModele")}
            value={current?.title ?? ""}
            maxLength={80}
            readOnly={readOnly}
            onChange={(e) => patchCurrent({ title: e.target.value })}
          />
          <label className="wd-check">
            <input
              type="checkbox"
              checked={Boolean(current?.needsExitDate)}
              disabled={readOnly || Boolean(current?.builtin)}
              onChange={(e) => patchCurrent({ needsExitDate: e.target.checked })}
            />
            {tr("tpl.demandeUneDateDeSortie")}
          </label>
          <span className="wd-spacer" />
          {readOnly && <span className="wd-badge">{tr("tpl.lectureSeule")}</span>}
          <button type="button" className="wd-action" onClick={() => docxInput.current?.click()} disabled={readOnly || busy}>
            {tr("tpl.importerDocx")}
          </button>
          <input
            ref={docxInput}
            type="file"
            hidden
            accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
            onChange={(e) => {
              const f = e.target.files?.[0];
              e.target.value = "";
              if (f) void onDocx(f);
            }}
          />
          <button type="button" className={`wd-action${previewOpen ? " active" : ""}`} aria-pressed={previewOpen} onClick={() => setPreviewOpen((o) => !o)}>
            {tr("tpl.apercuAvecUnSalarie")}
          </button>
          <button type="button" className="wd-action" onClick={() => void exportPdf()} disabled={busy}>
            {tr("tpl.exporterEnPdf")}
          </button>
          <button type="button" className="wd-action primary" onClick={() => void save()} disabled={readOnly || busy || (!dirty && !isUnsaved)}>
            {tr("common.save")}
          </button>
        </div>

        {notice && (
          <div className={`wd-notice ${notice.kind}`} role={notice.kind === "error" ? "alert" : "status"}>
            <span>{notice.text}</span>
            <button type="button" aria-label={tr("common.close")} onClick={() => setNotice(null)}>
              ×
            </button>
          </div>
        )}
        {draftOffer && (
          <div className="wd-notice info" role="status">
            <span>{tr("tpl.unBrouillonNonEnregistre", { date: new Date(draftOffer.savedAt).toLocaleString(intlLocale()) })}</span>
            <button type="button" className="wd-mini" onClick={restoreDraft} disabled={readOnly}>
              {tr("tpl.restaurerLeBrouillon")}
            </button>
            <button type="button" className="wd-mini" onClick={discardDraft}>
              {tr("tpl.ignorer")}
            </button>
          </div>
        )}
        {warnings.length > 0 && (
          <div className="wd-notice warning" role="status">
            <span>{tr("tpl.elementsWordNonRepris", { list: warnings.join(" ; ") })}</span>
            <button type="button" aria-label={tr("common.close")} onClick={() => setWarnings([])}>
              ×
            </button>
          </div>
        )}

        {editor && (
          <Ribbon
            editor={editor}
            readOnly={readOnly}
            fonts={fonts}
            page={page}
            setPage={setPage}
            zoom={zoom}
            setZoom={setZoom}
            fitWidth={fitWidth}
            showRuler={showRuler}
            setShowRuler={setShowRuler}
            showExamples={showExamples}
            setShowExamples={setShowExamples}
            openFields={() => setSide("champs")}
            onImage={onImage}
            onError={(text) => setNotice({ kind: "error", text })}
            assets={assetSource(letterhead)}
          />
        )}

        <div className="wd-work">
          <div
            className="wd-canvas"
            ref={(el) => {
              canvasRef.current = el;
              setCanvasEl(el);
            }}
          >
            {showRuler && (
              <div className="wd-ruler" style={{ width: pageW * zoom }} aria-hidden="true">
                <div className="wd-ruler-margin" style={{ left: 0, width: ml * zoom }} />
                <div className="wd-ruler-margin" style={{ right: 0, width: mr * zoom }} />
                {Array.from({ length: Math.floor(pageW / (5 * MM)) }, (_, i) => (
                  <span key={i} className={`wd-tick${i % 2 === 0 ? " major" : ""}`} style={{ left: i * 5 * MM * zoom }}>
                    {i > 0 && i % 2 === 0 ? i / 2 : ""}
                  </span>
                ))}
                <span className="wd-ruler-marker" style={{ left: ml * zoom }} title={tr("tpl.margeGauche")} />
                <span className="wd-ruler-marker" style={{ left: (pageW - mr) * zoom }} title={tr("tpl.margeDroite")} />
              </div>
            )}
            <div className="wd-zoom-box" style={{ width: pageW * zoom, height: totalH * zoom }}>
              <div
                ref={stackRef}
                className="wd-stack"
                style={{ width: pageW, height: totalH, transform: `scale(${zoom})` }}
                onMouseDown={(e) => {
                  if ((e.target as HTMLElement).closest(".wd-content")) return;
                  e.preventDefault();
                  editor?.commands.focus("end");
                }}
              >
                {Array.from({ length: pages }, (_, k) => (
                  <div key={k} className="wd-page" style={{ top: k * (pageH + PAGE_GAP), width: pageW, height: pageH }} aria-label={`Page ${k + 1}`}>
                    {frames && showHeader && (
                      <FrameBandView frame={frames[k === 0 && firstDifferent ? "firstHeader" : "header"]} top={0} values={{ ...frameValues, page: String(k + 1), pages: String(pages) }}
                        pageW={pageW / MM} left={ml / MM} right={mr / MM} />
                    )}
                    {frames && showFooter && (
                      <FrameBandView frame={frames[k === 0 && firstDifferent ? "firstFooter" : "footer"]} top={pageH / MM - frames[k === 0 && firstDifferent ? "firstFooter" : "footer"].heightMm}
                        values={{ ...frameValues, page: String(k + 1), pages: String(pages) }} pageW={pageW / MM} left={ml / MM} right={mr / MM} />
                    )}
                    {!frames && k === 0 && showHeader && (
                      <div ref={lhRef} className={`wd-letterhead${centered ? " centered" : ""}`} style={{ top: lhTop, left: ml, width: pageW - ml - mr }}>
                        {logoSrc && <img src={logoSrc} alt="" className="wd-lh-logo" onLoad={() => setLhHeight(lhRef.current?.offsetHeight ?? 0)} />}
                        <div className="wd-lh-text">
                          <div className="wd-lh-name">{company?.name || "Raison sociale"}</div>
                          {lh?.tagline && <div className="wd-lh-tagline">{lh.tagline}</div>}
                          {address && <div className="wd-lh-line">{address}</div>}
                          {contacts && <div className="wd-lh-line">{contacts}</div>}
                        </div>
                      </div>
                    )}
                    {!frames && (showFooter || pages > 1) && (
                      <div className={`wd-footer${showFooter ? " ruled" : ""}`} style={{ top: pageH - mb + 5 * MM, left: ml, width: pageW - ml - mr }}>
                        {showFooter && (
                          <div className="wd-footer-line" style={{ padding: pages > 1 ? `0 ${22 * MM}px` : 0 }}>
                            {footerLine(company, letterhead)}
                          </div>
                        )}
                        {pages > 1 && (
                          <div className="wd-footer-page">
                            Page {k + 1} / {pages}
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                ))}
                <div
                  className="wd-content"
                  style={{
                    top: contentTop0,
                    left: ml,
                    width: pageW - ml - mr,
                    fontFamily: cssFont(page.fontFamily),
                    fontSize: `${page.fontSize}pt`,
                    lineHeight: page.lineHeight,
                    ["--wd-cell-size" as string]: `${page.fontSize - 1}pt`,
                  }}
                >
                  <EditorContent editor={editor} />
                </div>
              </div>
            </div>
          </div>

          {previewOpen && (
            <div className="wd-preview" aria-label={tr("tpl.apercuAvecUnSalarie")}>
              <div className="wd-preview-bar">
                <Select aria-label={tr("tpl.salariePourLapercu")} className="wd-select" value={employeeId} onChange={(e) => setEmployeeId(e.target.value)}>
                  {!employees.length && <option value="">{tr("tpl.aucunSalarie")}</option>}
                  {employees.map((e) => (
                    <option key={e.id} value={e.id}>
                      {e.lastName} {e.firstName}
                    </option>
                  ))}
                </Select>
                <BusyButton busy={previewBusy} busyText={tr("tpl.generation")} type="button" className="wd-mini" onClick={() => void runPreview()} disabled={previewBusy || !employeeId}>
                  {tr("tpl.actualiser")}
                </BusyButton>
                {preview && <span className="wd-muted">{tr("tpl.pagesCount", { count: preview.pages })}</span>}
              </div>
              {previewError && (
                <p className="wd-error" role="alert">
                  {previewError}
                </p>
              )}
              {preview && <PdfPreview pdfBase64={preview.pdf} zoom={zoom} />}
            </div>
          )}

          <aside className="wd-side" aria-label={tr("tpl.panneauLateral")}>
            <div className="wd-side-tabs" role="tablist">
              <button type="button" role="tab" aria-selected={side === "champs"} className={side === "champs" ? "active" : ""} onClick={() => setSide("champs")}>
                {tr("tpl.champs")}
              </button>
              <button type="button" role="tab" aria-selected={side === "verif"} className={side === "verif" ? "active" : ""} onClick={() => setSide("verif")}>
                {tr("tpl.verification")}{allIssues.length > 0 && <span className="wd-count">{allIssues.length}</span>}
              </button>
              <button type="button" role="tab" aria-selected={side === "historique"} className={side === "historique" ? "active" : ""} onClick={() => void openHistory()}>
                {tr("tpl.historique")}
              </button>
            </div>
            {side === "champs" && (
              <div className="wd-side-body">
                <input className="wd-search" type="search" placeholder={tr("tpl.rechercherUnChampEllipsis")} aria-label={tr("tpl.rechercherUnChamp")} value={search} onChange={(e) => setSearch(e.target.value)} />
                <p className="wd-hint">{tr("tpl.cliquezPourInsererAuCurseur", { open: "{{" })}</p>
                {grouped.map(([category, list]) => (
                  <div key={category} className="wd-field-group">
                    <div className="wd-field-cat">{category}</div>
                    {list.map((p) => (
                      <button
                        key={p.key}
                        type="button"
                        className="wd-field"
                        disabled={readOnly}
                        title={`{{${p.key}}} — ex. ${p.example}`}
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => editorRef.current?.commands.insertField(p.key, Boolean(p.block))}
                      >
                        <span>{p.label}</span>
                        <small>{p.block ? tr("tpl.bloc") : p.example}</small>
                      </button>
                    ))}
                  </div>
                ))}
              </div>
            )}
            {side === "verif" && (
              <div className="wd-side-body">
                {allIssues.length === 0 ? (
                  <p className="wd-ok">{tr("tpl.aucunProblemeDetecte")}</p>
                ) : (
                  <ul className="wd-issues">
                    {allIssues.map((issue, i) => (
                      <li key={i}>
                        <button type="button" onClick={() => jumpToIssue(issue)}>
                          {issue.message}
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            {side === "historique" && (
              <div className="wd-side-body">
                {history === null ? (
                  <p className="wd-muted">{tr("common.loading")}</p>
                ) : history.length === 0 ? (
                  <p className="wd-muted">{tr("tpl.aucuneVersionEnregistree")}</p>
                ) : (
                  <ul className="wd-history">
                    {history.map((v, i) => (
                      <li key={i} className={historyView === i ? "active" : ""}>
                        <button type="button" onClick={() => setHistoryView(historyView === i ? -1 : i)}>
                          <span>{new Date(v.savedAt).toLocaleString(intlLocale())}</span>
                          <small>
                            {v.author || "—"} · {v.title}
                          </small>
                        </button>
                        {historyItem === v && (
                          <div className="wd-history-preview">
                            <div className="wd-history-text">{new DOMParser().parseFromString(templateHtml(v), "text/html").body.textContent?.slice(0, 600)}</div>
                            <button type="button" className="wd-mini" onClick={() => restoreVersion(v)} disabled={readOnly}>
                              {tr("tpl.restaurerCetteVersion")}
                            </button>
                          </div>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </aside>
        </div>

        <footer className="wd-status">
          <span>
            {tr("tpl.pageSur", { page: Math.min(pageNo, pages), pages })}
          </span>
          <span>
            {tr("tpl.mots", { count: words })}
          </span>
          {allIssues.length > 0 && (
            <button type="button" className="wd-status-warn" onClick={() => setSide("verif")}>
              {tr("tpl.problemes", { count: allIssues.length })}
            </button>
          )}
          <span className="wd-spacer" />
          <button type="button" className="wd-zoom-btn" aria-label={tr("tpl.zoomArriere")} onClick={() => setZoom((z) => Math.max(0.5, Math.round((z - 0.1) * 10) / 10))}>
            −
          </button>
          <input type="range" aria-label={tr("tpl.zoomBarreDetat")} min={50} max={200} step={10} value={Math.round(zoom * 100)} onChange={(e) => setZoom(Number(e.target.value) / 100)} />
          <button type="button" className="wd-zoom-btn" aria-label={tr("tpl.zoomAvant")} onClick={() => setZoom((z) => Math.min(2, Math.round((z + 0.1) * 10) / 10))}>
            +
          </button>
          <span className="wd-zoom-val">{Math.round(zoom * 100)} %</span>
        </footer>
      </div>

      {suggest && suggestItems.length > 0 && (
        <ul className="wd-suggest" role="listbox" aria-label={tr("tpl.suggestionsDeChamps")} style={{ left: suggest.x, top: suggest.y }}>
          {suggestItems.map((p, i) => (
            <li key={p.key} role="option" aria-selected={i === suggest.index}>
              <button type="button" className={i === suggest.index ? "active" : ""} onMouseDown={(e) => e.preventDefault()} onClick={() => pickSuggestion(p)}>
                <span>{p.label}</span>
                <small>{p.category}</small>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
