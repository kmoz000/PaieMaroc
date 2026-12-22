import { useEffect, useRef, useState } from "react";
import { t as tr } from "../i18n";

/** Renders a base64 PDF onto canvases at true A4 scale (× zoom). pdfjs is loaded on demand. */
export default function PdfPreview({ pdfBase64, zoom }: { pdfBase64: string; zoom: number }) {
  const host = useRef<HTMLDivElement>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    const target = host.current;
    if (!target || !pdfBase64) return;
    setError("");
    (async () => {
      const [{ GlobalWorkerOptions, getDocument }, worker] = await Promise.all([
        import("pdfjs-dist"),
        import("pdfjs-dist/build/pdf.worker.min.mjs?url"),
      ]);
      GlobalWorkerOptions.workerSrc = worker.default;
      const bytes = Uint8Array.from(atob(pdfBase64), (c) => c.charCodeAt(0));
      const task = getDocument({ data: bytes });
      const pdf = await task.promise;
      const canvases: HTMLCanvasElement[] = [];
      const ratio = window.devicePixelRatio || 1;
      for (let i = 1; i <= pdf.numPages; i++) {
        const page = await pdf.getPage(i);
        const viewport = page.getViewport({ scale: (96 / 72) * zoom });
        const canvas = document.createElement("canvas");
        canvas.width = Math.floor(viewport.width * ratio);
        canvas.height = Math.floor(viewport.height * ratio);
        canvas.style.width = `${Math.floor(viewport.width)}px`;
        canvas.style.height = `${Math.floor(viewport.height)}px`;
        canvas.className = "wd-preview-page";
        const ctx = canvas.getContext("2d");
        if (!ctx) continue;
        ctx.fillStyle = "#ffffff";
        ctx.fillRect(0, 0, canvas.width, canvas.height);
        await page.render({ canvas, canvasContext: ctx, viewport, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : undefined }).promise;
        page.cleanup();
        canvases.push(canvas);
        if (cancelled) break;
      }
      await task.destroy();
      if (!cancelled) target.replaceChildren(...canvases);
    })().catch((reason) => {
      if (!cancelled) setError(reason instanceof Error ? reason.message : String(reason));
    });
    return () => {
      cancelled = true;
    };
  }, [pdfBase64, zoom]);

  return (
    <div className="wd-preview-pages">
      {error && <p className="wd-error" role="alert">{tr("tpl.apercuImpossible", { error })}</p>}
      <div ref={host} className="wd-preview-canvases" />
    </div>
  );
}
