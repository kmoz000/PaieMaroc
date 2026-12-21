// Export and printing of generated PDFs (HR documents, payslips).
// The PDF is produced by the Go backend (vector text, A4). This module shows
// it (pdf.js canvases at true A4 scale), saves it through a native dialog and
// prints it on a chosen printer — window.print() does nothing in WKWebView.
import { useEffect, useRef, useState } from "react";
import "./document-output.css";
import { t } from "./i18n";
import { rawErrorText, translateError } from "./i18n/errors";
import { Select } from "./ds-select";

export type PDFFile = { name: string; title: string; pdfBase64: string; pages: number };
export type PrintOptions = { printer: string; copies: number; pageImages: string[] };
export type Printer = { name: string; systemDefault: boolean; storedDefault: boolean };
export type PrinterState = { printers: Printer[]; defaultPrinter: string; configured: boolean };

/** Server error for display, in the interface language (French unchanged). */
export const friendlyError = (error: unknown) => {
  // A rejection without a reason (undefined, null, "") still says something.
  const clean = error === undefined || error === null ? "" : rawErrorText(error).trim();
  if (!clean) return t("err.unknown");
  if (/operation not permitted|permission denied|EPERM|EACCES/i.test(clean))
    return t("err.permissionHint", { message: translateError(clean) });
  return translateError(clean);
};

export const isCancelled = (error: unknown) => /annulé/i.test(String(error));

export function base64ToBytes(value: string): Uint8Array {
  const binary = atob(value);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

export async function nativePlatform(): Promise<string> {
  try {
    const runtime = await import("../wailsjs/runtime/runtime");
    return (await runtime.Environment()).platform;
  } catch {
    return "";
  }
}

/**
 * Builds print options. Windows prints page images (the spooler has no PDF
 * renderer), so the PDF is rasterised there; macOS/Linux send the PDF to CUPS.
 */
export async function printOptionsFor(
  printer: string,
  copies: number,
  render: () => Promise<PDFFile>,
): Promise<PrintOptions> {
  if ((await nativePlatform()) !== "windows") return { printer, copies, pageImages: [] };
  const file = await render();
  const { rasterizeForPrint } = await import("./signature-document");
  return { printer, copies, pageImages: await rasterizeForPrint(base64ToBytes(file.pdfBase64)) };
}

/** Renders every page of a PDF as canvases (A4 at the container width). */
export function PDFPages({ file, label }: { file: PDFFile | null; label: string }) {
  const host = useRef<HTMLDivElement>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const container = host.current;
    if (!container || !file) return;
    let cancelled = false;
    setError("");
    (async () => {
      const { getDocument } = await import("./pdf-render");
      const task = getDocument({ data: base64ToBytes(file.pdfBase64) });
      const pdf = await task.promise;
      try {
        const canvases: HTMLCanvasElement[] = [];
        const ratio = Math.min(window.devicePixelRatio || 1, 2);
        for (let n = 1; n <= pdf.numPages && !cancelled; n++) {
          const page = await pdf.getPage(n);
          const base = page.getViewport({ scale: 1 });
          // Render at ~2× the A4 CSS width so text stays sharp when zoomed.
          const viewport = page.getViewport({ scale: (Math.max(container.clientWidth, 794) * ratio) / base.width });
          const canvas = document.createElement("canvas");
          canvas.width = Math.round(viewport.width);
          canvas.height = Math.round(viewport.height);
          canvas.className = "docout-page";
          canvas.setAttribute("aria-label", t("docout.pageSur", { label, n, numPages: pdf.numPages }));
          const context = canvas.getContext("2d");
          if (!context) throw new Error("Canvas indisponible");
          context.fillStyle = "#ffffff";
          context.fillRect(0, 0, canvas.width, canvas.height);
          await page.render({ canvas, canvasContext: context, viewport }).promise;
          page.cleanup();
          canvases.push(canvas);
        }
        if (!cancelled) container.replaceChildren(...canvases);
      } finally {
        await task.destroy();
      }
    })().catch((reason) => !cancelled && setError(friendlyError(reason)));
    return () => {
      cancelled = true;
    };
  }, [file, label]);
  return (
    <div className="docout-pages">
      {error && <p className="field-error" role="alert">Aperçu indisponible : {error}</p>}
      <div ref={host} className="docout-pages-host" />
    </div>
  );
}

/** Printer + copies chooser. */
export function PrintDialog({
  title,
  load,
  close,
  confirm,
}: {
  title: string;
  load: () => Promise<PrinterState>;
  close: () => void;
  confirm: (printer: string, copies: number) => void;
}) {
  const [state, setState] = useState<PrinterState | null>(null);
  const [error, setError] = useState("");
  const [printer, setPrinter] = useState("");
  const [copies, setCopies] = useState(1);
  useEffect(() => {
    load()
      .then((s) => {
        setState(s);
        setPrinter(s.defaultPrinter || s.printers.find((p) => p.systemDefault)?.name || s.printers[0]?.name || "");
      })
      .catch((reason) => setError(friendlyError(reason)));
  }, [load]);
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={title} onMouseDown={close}>
      <div className="dialog docout-print" onMouseDown={(event) => event.stopPropagation()}>
        <h3>{title}</h3>
        {error && <p className="field-error" role="alert">{error}</p>}
        {!state && !error && <p className="docout-muted">{t("docout.rechercheDesImprimantes")}</p>}
        {state && state.printers.length === 0 && (
          <p className="docout-muted">{t("docout.aucuneImprimanteDetecteeSurCe")}</p>
        )}
        {state && state.printers.length > 0 && (
          <label className="docout-field">
            <span>{t("docout.imprimante")}</span>
            <Select value={printer} onChange={(event) => setPrinter(event.target.value)}>
              {state.printers.map((p) => (
                <option key={p.name} value={p.name}>
                  {p.name}
                  {p.systemDefault ? t("docout.defautSysteme") : ""}
                </option>
              ))}
            </Select>
          </label>
        )}
        <label className="docout-field">
          <span>{t("docout.exemplaires")}</span>
          <input
            type="number"
            min={1}
            max={99}
            value={copies}
            onChange={(event) => setCopies(Math.max(1, Math.min(99, Number(event.target.value) || 1)))}
          />
        </label>
        <div className="dialog-foot">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.cancel")}
          </button>
          <button type="button" className="button primary" disabled={!printer} onClick={() => confirm(printer, copies)}>
            {t("docout.imprimer")}
          </button>
        </div>
      </div>
    </div>
  );
}
