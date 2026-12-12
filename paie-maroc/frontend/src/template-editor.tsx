import { Suspense, lazy } from "react";

// Pure helpers stay importable without loading the editor chunk (TipTap, pdfjs, docx-preview).
export {
  insertAt,
  templateIdFromTitle,
  unknownPlaceholders,
  toStorageHtml,
  legacyToHtml,
  type DocTemplate,
  type Placeholder,
  type PageSetup,
} from "./template-editor/helpers";

const TemplateWorkspace = lazy(() => import("./template-editor/editor"));

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

export default function TemplateEditor({ isAdmin }: { isAdmin: boolean }) {
  if (!isNative()) {
    return (
      <section className="panel settings-section">
        <h3>Modèles de documents</h3>
        <p>L'éditeur de modèles est disponible dans l'application de bureau.</p>
      </section>
    );
  }
  return (
    <Suspense fallback={<div className="wd-loading" role="status">Chargement de l'éditeur…</div>}>
      <TemplateWorkspace isAdmin={isAdmin} />
    </Suspense>
  );
}
