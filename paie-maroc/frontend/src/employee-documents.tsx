// Fiche collaborateur › Documents: files kept with an employee (contract,
// CIN scan, certificates…). PDF, JPEG, PNG or HEIC, 5 MB at most, checked by
// their first bytes (Windows often reports an empty or wrong File.type; the
// server checks again). Stored with the employee and synchronised to the
// other postes of the group.
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import type { Employee } from "./employee-validation";
import { formatNumber, intlLocale, isolateLTR, t, useLocale } from "./i18n";
import { rawErrorText, translateKnown } from "./i18n/errors";
import { confirmDialog } from "./ui-dialogs";
import { isDesktopApp, pickFiles, takeDroppedFiles } from "./file-pick";
import { OnFileDrop, OnFileDropOff } from "../wailsjs/runtime/runtime";
import "./employee-documents.css";

const PdfPreview = lazy(() => import("./template-editor/pdf-preview"));

/** Largest document accepted (twin of store.MaxEmployeeDocumentBytes). */
export const MAX_DOCUMENT_BYTES = 5 * 1024 * 1024;

/** `accept` of the picker: extensions first (Windows filters on them). */
export const DOCUMENT_ACCEPT = ".pdf,.jpg,.jpeg,.jpe,.jfif,.png,.heic,.heif,application/pdf,image/jpeg,image/png,image/heic,image/heif";

export type EmployeeDocument = {
  id: string;
  employeeId: string;
  fileName: string;
  mime: string;
  size: number;
  sha256: string;
  label?: string;
  uploadedAt: string;
  uploadedBy?: string;
  updatedAt?: string;
  deleted?: boolean;
  content?: string;
};

export type DocumentMime = "application/pdf" | "image/png" | "image/jpeg" | "image/heic" | "";

const HEIC_BRANDS = new Set(["heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1"]);

/** The document's type from its first bytes (twin of store.SniffEmployeeDocument). */
export function documentKind(head: Uint8Array): DocumentMime {
  const ascii = (from: number, to: number) => String.fromCharCode(...head.slice(from, to));
  if (head.length >= 5 && ascii(0, 5) === "%PDF-") return "application/pdf";
  if (head.length >= 8 && [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a].every((byte, i) => head[i] === byte)) return "image/png";
  if (head.length >= 3 && head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) return "image/jpeg";
  if (head.length >= 12 && ascii(4, 8) === "ftyp" && HEIC_BRANDS.has(ascii(8, 12))) return "image/heic";
  return "";
}

function readAs<T extends "arrayBuffer" | "dataURL">(blob: Blob, as: T): Promise<T extends "arrayBuffer" ? ArrayBuffer : string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as T extends "arrayBuffer" ? ArrayBuffer : string);
    reader.onerror = () => reject(new Error(t("ef.docs.readError")));
    if (as === "arrayBuffer") reader.readAsArrayBuffer(blob);
    else reader.readAsDataURL(blob);
  });
}

type DocumentBindings = {
  ListEmployeeDocuments: (employeeId: string) => Promise<EmployeeDocument[]>;
  UploadEmployeeDocument: (employeeId: string, fileName: string, label: string, contentBase64: string) => Promise<EmployeeDocument>;
  GetEmployeeDocument: (id: string) => Promise<EmployeeDocument>;
  RenameEmployeeDocument: (id: string, fileName: string, label: string) => Promise<EmployeeDocument>;
  DeleteEmployeeDocument: (id: string) => Promise<void>;
  SaveEmployeeDocumentFile: (id: string) => Promise<{ path: string }>;
};

const isDesktop = () => Boolean((window as unknown as { go?: unknown }).go);

// Demo mode (browser, no backend): documents live in memory for the session.
const demoDocs = new Map<string, EmployeeDocument>();
let demoSeq = 0;
const demoBindings: DocumentBindings = {
  ListEmployeeDocuments: async (employeeId) =>
    [...demoDocs.values()].filter((doc) => doc.employeeId === employeeId).map(({ content: _content, ...doc }) => doc),
  UploadEmployeeDocument: async (employeeId, fileName, label, contentBase64) => {
    const raw = atob(contentBase64.slice(contentBase64.indexOf(",") + 1));
    const head = Uint8Array.from(raw.slice(0, 16), (c) => c.charCodeAt(0));
    const doc: EmployeeDocument = {
      id: `demo-${++demoSeq}`, employeeId, fileName, label, mime: documentKind(head), size: raw.length, sha256: "",
      uploadedAt: new Date().toISOString().slice(0, 19).replace("T", " "), uploadedBy: "Démo",
      content: contentBase64.slice(contentBase64.indexOf(",") + 1),
    };
    demoDocs.set(doc.id, doc);
    return { ...doc, content: undefined };
  },
  GetEmployeeDocument: async (id) => {
    const doc = demoDocs.get(id);
    if (!doc) throw new Error(t("ef.docs.notFound"));
    return doc;
  },
  RenameEmployeeDocument: async (id, fileName, label) => {
    const doc = demoDocs.get(id);
    if (!doc) throw new Error(t("ef.docs.notFound"));
    demoDocs.set(id, { ...doc, fileName, label });
    return { ...doc, fileName, label, content: undefined };
  },
  DeleteEmployeeDocument: async (id) => {
    demoDocs.delete(id);
  },
  SaveEmployeeDocumentFile: async () => {
    throw new Error(t("ef.docs.desktopOnly"));
  },
};

async function bindings(): Promise<DocumentBindings> {
  if (!isDesktop()) return demoBindings;
  return (await import("../wailsjs/go/main/App")) as unknown as DocumentBindings;
}

/** "1,2 Mo" / "340 Ko" in the interface language. */
export function formatSize(bytes: number): string {
  if (bytes >= 1024 * 1024) return t("ef.docs.sizeMB", { n: formatNumber(bytes / (1024 * 1024), { maximumFractionDigits: 1 }) });
  return t("ef.docs.sizeKB", { n: formatNumber(Math.max(1, Math.round(bytes / 1024))) });
}

function formatDate(text: string): string {
  const day = /^\d{4}-\d{2}-\d{2}/.exec(text)?.[0];
  if (!day) return text;
  const date = new Date(`${day}T12:00:00Z`);
  return Number.isNaN(date.getTime()) ? text : date.toLocaleDateString(intlLocale(), { day: "2-digit", month: "2-digit", year: "numeric", timeZone: "UTC" });
}

/** A server error in the interface language (exact known messages, ef.docs.err*). */
const translateError = (reason: unknown) => translateKnown(rawErrorText(reason)) || t("common.operationFailed");

const cancelled = (reason: unknown) => /annul/i.test(String(reason instanceof Error ? reason.message : reason));

export function EmployeeDocuments({ employee }: { employee: Employee }) {
  useLocale(); // re-render on a language change
  const [docs, setDocs] = useState<EmployeeDocument[] | null>(null);
  const [status, setStatus] = useState<{ text: string; error: boolean }>({ text: "", error: false });
  const [busy, setBusy] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [preview, setPreview] = useState<EmployeeDocument | null>(null);
  const [renaming, setRenaming] = useState<EmployeeDocument | null>(null);
  const employeeId = employee.id;

  const say = (text: string, error = false) => setStatus({ text, error });

  const reload = useCallback(async () => {
    try {
      setDocs(await (await bindings()).ListEmployeeDocuments(employeeId));
    } catch (reason) {
      setDocs([]);
      setStatus({ text: translateError(reason), error: true });
    }
  }, [employeeId]);

  useEffect(() => {
    setDocs(null);
    setStatus({ text: "", error: false });
    void reload();
  }, [reload]);

  const upload = async (files: File[]) => {
    if (busy || files.length === 0) return;
    setBusy(true);
    let added = 0;
    const refused: string[] = []; // kept visible: a later success does not hide them
    const refuse = (text: string) => {
      refused.push(text);
      say(refused.join(" "), true);
    };
    try {
      for (const file of files) {
        const name = file.name || "document";
        if (file.size > MAX_DOCUMENT_BYTES) {
          refuse(t("ef.docs.tooLarge", { name }));
          continue;
        }
        if (file.size === 0) {
          refuse(t("ef.docs.emptyFile", { name }));
          continue;
        }
        const head = new Uint8Array(await readAs(file.slice(0, 16), "arrayBuffer"));
        if (!documentKind(head)) {
          refuse(t("ef.docs.badType", { name }));
          continue;
        }
        if (refused.length === 0) say(t("ef.docs.uploading", { name }));
        try {
          const content = await readAs(file, "dataURL");
          await (await bindings()).UploadEmployeeDocument(employeeId, name, "", content);
          added++;
          if (refused.length === 0) say(t("ef.docs.added", { name }));
        } catch (reason) {
          refuse(translateError(reason));
        }
      }
    } finally {
      setBusy(false);
      if (added > 0) await reload();
    }
  };

  // Desktop: files dropped on the zone reach Go (Wails OnFileDrop, main.go
  // DragAndDrop); the window asks for them, Go reads and checks them.
  const uploadRef = useRef(upload);
  uploadRef.current = upload;
  useEffect(() => {
    if (!isDesktopApp()) return;
    OnFileDrop((_x, _y, paths) => {
      setDragging(false);
      takeDroppedFiles("document", paths ?? []).then(
        (files) => void uploadRef.current(files),
        (reason) => say(translateError(reason), true),
      );
    }, true);
    return () => OnFileDropOff();
  }, []);

  const choose = () => {
    pickFiles("document", { multiple: true }).then(
      (files) => void upload(files),
      (reason) => say(translateError(reason), true),
    );
  };

  const download = async (doc: EmployeeDocument) => {
    try {
      const saved = await (await bindings()).SaveEmployeeDocumentFile(doc.id);
      say(t("ef.docs.saved", { path: saved.path }));
    } catch (reason) {
      if (!cancelled(reason)) say(translateError(reason), true);
    }
  };

  const remove = async (doc: EmployeeDocument) => {
    const ok = await confirmDialog({
      title: t("ef.docs.deleteTitle"),
      message: t("ef.docs.deleteConfirm", { name: doc.fileName }),
      confirmLabel: t("ef.docs.delete"),
      danger: true,
    });
    if (!ok) return;
    try {
      await (await bindings()).DeleteEmployeeDocument(doc.id);
      say(t("ef.docs.deleted", { name: doc.fileName }));
      await reload();
    } catch (reason) {
      say(translateError(reason), true);
    }
  };

  return (
    <section className="edocs" aria-label={t("ef.docs.title")}>
      <div
        className="edocs-drop"
        data-dragging={dragging || undefined}
        data-testid="edocs-drop"
        onDragOver={(event) => {
          event.preventDefault();
          if (!dragging) setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(event) => {
          event.preventDefault();
          setDragging(false);
          // Desktop drops arrive through OnFileDrop above (paths read by Go).
          if (!isDesktopApp()) void upload(Array.from(event.dataTransfer?.files ?? []));
        }}
      >
        <p className="edocs-hint">{t("ef.docs.dropHint")}</p>
        <button type="button" className="button secondary edocs-button" disabled={busy} onClick={choose}>
          {t("ef.docs.add")}
        </button>
      </div>
      <p className={status.error ? "edocs-status edocs-status-error" : "edocs-status"} role={status.error ? "alert" : "status"} aria-live="polite">
        {status.text}
      </p>
      {!isDesktop() && <p className="edocs-note">{t("ef.docs.demo")}</p>}
      <div className="edocs-table-wrap">
        <table className="edocs-table">
          <thead>
            <tr>
              <th scope="col">{t("ef.docs.col.name")}</th>
              <th scope="col">{t("ef.docs.col.label")}</th>
              <th scope="col" className="edocs-num">{t("ef.docs.col.size")}</th>
              <th scope="col">{t("ef.docs.col.date")}</th>
              <th scope="col">{t("ef.docs.col.author")}</th>
              <th scope="col" className="edocs-actions-head">{t("ef.docs.col.actions")}</th>
            </tr>
          </thead>
          <tbody>
            {docs === null && (
              <tr>
                <td colSpan={6} className="edocs-empty">{t("ef.docs.loading")}</td>
              </tr>
            )}
            {docs?.length === 0 && (
              <tr>
                <td colSpan={6} className="edocs-empty">{t("ef.docs.empty")}</td>
              </tr>
            )}
            {docs?.map((doc) => (
              <tr key={doc.id}>
                <td className="edocs-name" title={doc.fileName}>
                  <bdi>{doc.fileName}</bdi>
                </td>
                <td className="edocs-label" title={doc.label ?? ""}>
                  <bdi>{doc.label ?? ""}</bdi>
                </td>
                <td className="edocs-num">{isolateLTR(formatSize(doc.size))}</td>
                <td>{formatDate(doc.uploadedAt)}</td>
                <td className="edocs-author" title={doc.uploadedBy ?? ""}>
                  <bdi>{doc.uploadedBy ?? ""}</bdi>
                </td>
                <td>
                  <div className="edocs-actions">
                  <button type="button" className="button ghost edocs-button" onClick={() => setPreview(doc)}>
                    {t("ef.docs.preview")}
                  </button>
                  <button type="button" className="button ghost edocs-button" onClick={() => void download(doc)}>
                    {t("ef.docs.download")}
                  </button>
                  <button type="button" className="button ghost edocs-button" onClick={() => setRenaming(doc)}>
                    {t("ef.docs.rename")}
                  </button>
                  <button type="button" className="button ghost edocs-button edocs-delete" onClick={() => void remove(doc)}>
                    {t("ef.docs.delete")}
                  </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {preview && <PreviewDialog doc={preview} close={() => setPreview(null)} download={() => void download(preview)} />}
      {renaming && (
        <RenameDialog
          doc={renaming}
          close={() => setRenaming(null)}
          saved={(doc) => {
            setRenaming(null);
            say(t("ef.docs.renamed", { name: doc.fileName }));
            void reload();
          }}
        />
      )}
    </section>
  );
}

function useEscape(close: () => void) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.key ?? "") === "Escape") close();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [close]);
}

function PreviewDialog({ doc, close, download }: { doc: EmployeeDocument; close: () => void; download: () => void }) {
  const [content, setContent] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [unrenderable, setUnrenderable] = useState(false);
  useEscape(close);

  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const full = await (await bindings()).GetEmployeeDocument(doc.id);
        if (live) setContent(full.content ?? "");
      } catch (reason) {
        if (live) setError(translateError(reason));
      }
    })();
    return () => {
      live = false;
    };
  }, [doc.id]);

  const image = doc.mime.startsWith("image/");
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("ef.docs.previewAria", { name: doc.fileName })} onMouseDown={close}>
      <div className="dialog edocs-dialog edocs-preview" onMouseDown={(event) => event.stopPropagation()}>
        <div className="dialog-head">
          <h2 className="edocs-dialog-title">
            <bdi>{doc.fileName}</bdi>
          </h2>
          <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <div className="edocs-preview-body">
          {error && <p className="edocs-status edocs-status-error" role="alert">{error}</p>}
          {!error && content === null && <p className="edocs-preview-wait">{t("ef.docs.loading")}</p>}
          {!error && content !== null && image && !unrenderable && (
            <img className="edocs-preview-image" src={`data:${doc.mime};base64,${content}`} alt={doc.fileName} onError={() => setUnrenderable(true)} />
          )}
          {!error && content !== null && image && unrenderable && <p className="edocs-preview-wait">{t("ef.docs.previewUnavailable")}</p>}
          {!error && content !== null && !image && (
            <Suspense fallback={<p className="edocs-preview-wait">{t("ef.docs.loading")}</p>}>
              <PdfPreview pdfBase64={content} zoom={1} />
            </Suspense>
          )}
        </div>
        <div className="dialog-foot">
          <button type="button" className="button secondary edocs-button" onClick={close}>
            {t("common.close")}
          </button>
          <button type="button" className="button edocs-button" onClick={download}>
            {t("ef.docs.download")}
          </button>
        </div>
      </div>
    </div>
  );
}

function RenameDialog({ doc, close, saved }: { doc: EmployeeDocument; close: () => void; saved: (doc: EmployeeDocument) => void }) {
  const [name, setName] = useState(doc.fileName);
  const [label, setLabel] = useState(doc.label ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  useEscape(close);

  const submit = async () => {
    if (!name.trim()) {
      setError(t("ef.docs.nameRequired"));
      return;
    }
    setBusy(true);
    try {
      saved(await (await bindings()).RenameEmployeeDocument(doc.id, name.trim(), label.trim()));
    } catch (reason) {
      setError(translateError(reason));
      setBusy(false);
    }
  };

  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("ef.docs.renameTitle")} onMouseDown={close}>
      <form
        className="dialog edocs-dialog edocs-rename"
        noValidate
        onMouseDown={(event) => event.stopPropagation()}
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <div className="dialog-head">
          <h2 className="edocs-dialog-title">{t("ef.docs.renameTitle")}</h2>
          <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <div className="edocs-fields">
          <label className="edocs-field">
            <span>{t("ef.docs.fieldName")}</span>
            <input value={name} maxLength={180} onChange={(event) => setName(event.target.value)} autoFocus dir="auto" />
          </label>
          <label className="edocs-field">
            <span>{t("ef.docs.fieldLabel")}</span>
            <input value={label} maxLength={80} onChange={(event) => setLabel(event.target.value)} dir="auto" />
          </label>
          <p className="edocs-status edocs-status-error" role={error ? "alert" : undefined}>
            {error}
          </p>
        </div>
        <div className="dialog-foot">
          <button type="button" className="button secondary edocs-button" onClick={close}>
            {t("common.cancel")}
          </button>
          <button type="submit" className="button edocs-button" disabled={busy}>
            {t("common.save")}
          </button>
        </div>
      </form>
    </div>
  );
}
