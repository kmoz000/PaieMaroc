import { useEffect, useMemo, useRef, useState } from "react";
import {
  DeleteDocumentTemplate,
  ListDocumentTemplates,
  ListEmployees,
  PreviewHRDocument,
  SaveDocumentTemplate,
} from "../wailsjs/go/main/App";

export type DocTemplate = {
  id: string;
  title: string;
  body: string;
  needsExitDate: boolean;
  builtin: boolean;
  modified: boolean;
};
export type Placeholder = { key: string; label: string; example: string };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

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

/** Placeholder keys used in a body that the server does not know. */
export function unknownPlaceholders(body: string, placeholders: Placeholder[]) {
  const known = new Set(placeholders.map((p) => p.key));
  const found = [...body.matchAll(/\{\{\s*([a-z_.]+)\s*\}\}/g)].map((m) => m[1]);
  return [...new Set(found.filter((key) => !known.has(key)))];
}

/** Inserts text at the textarea caret and returns the new value and caret position. */
export function insertAt(value: string, start: number, end: number, text: string) {
  return { value: value.slice(0, start) + text + value.slice(end), caret: start + text.length };
}

type EmployeeOption = { id: string; firstName: string; lastName: string };

export default function TemplateEditor({ isAdmin }: { isAdmin: boolean }) {
  const [templates, setTemplates] = useState<DocTemplate[]>([]);
  const [placeholders, setPlaceholders] = useState<Placeholder[]>([]);
  const [selected, setSelected] = useState<string>("");
  const [draft, setDraft] = useState<DocTemplate | null>(null);
  const [employees, setEmployees] = useState<EmployeeOption[]>([]);
  const [employeeId, setEmployeeId] = useState("");
  const [preview, setPreview] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [unsavedIds, setUnsavedIds] = useState<string[]>([]);
  const area = useRef<HTMLTextAreaElement>(null);

  async function load(selectId?: string) {
    if (!isNative()) return;
    const catalog = (await ListDocumentTemplates()) as { templates: DocTemplate[]; placeholders: Placeholder[] };
    setTemplates(catalog.templates);
    setPlaceholders(catalog.placeholders);
    const next = catalog.templates.find((t) => t.id === (selectId ?? selected)) ?? catalog.templates[0];
    if (next) {
      setSelected(next.id);
      setDraft({ ...next });
    }
  }

  useEffect(() => {
    void load().catch((reason) => setMessage(errorText(reason)));
    if (isNative())
      ListEmployees("", "", 200)
        .then((page) => {
          const items = (page.items ?? []) as EmployeeOption[];
          setEmployees(items);
          if (items[0]) setEmployeeId(items[0].id);
        })
        .catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const unknown = useMemo(() => (draft ? unknownPlaceholders(draft.body, placeholders) : []), [draft, placeholders]);
  const original = templates.find((t) => t.id === selected);
  const dirty = Boolean(draft && original && (draft.title !== original.title || draft.body !== original.body || draft.needsExitDate !== original.needsExitDate));

  function choose(id: string) {
    if (dirty && !window.confirm("Abandonner les modifications non enregistrées ?")) return;
    const next = templates.find((t) => t.id === id);
    setSelected(id);
    setDraft(next ? { ...next } : null);
    setPreview("");
    setMessage("");
  }

  function insertPlaceholder(key: string) {
    if (!draft || !area.current) return;
    const { selectionStart, selectionEnd } = area.current;
    const next = insertAt(draft.body, selectionStart, selectionEnd, `{{${key}}}`);
    setDraft({ ...draft, body: next.value });
    requestAnimationFrame(() => {
      area.current?.focus();
      area.current?.setSelectionRange(next.caret, next.caret);
    });
  }

  async function runPreview() {
    if (!draft || !employeeId) return;
    setBusy(true);
    try {
      const today = new Date().toISOString().slice(0, 10);
      const doc = (await PreviewHRDocument(
        {
          kind: draft.id,
          employeeId,
          issueDate: today,
          exitDate: today,
          signatoryName: "",
          signatoryTitle: "",
          stc: { reason: "licenciement", monthlyGrossCentimes: 0, daysWorkedLastMonth: 26, remainingLeaveDays: 0, noticeDaysPaid: 0, otherCentimes: 0, advancesCentimes: 0, hireDate: "", exitDate: "" },
        } as never,
        draft as never,
      )) as { html: string };
      setPreview(doc.html);
      setMessage("");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  async function save() {
    if (!draft) return;
    setBusy(true);
    try {
      const saved = (await SaveDocumentTemplate(draft as never)) as DocTemplate;
      setUnsavedIds((ids) => ids.filter((id) => id !== saved.id));
      await load(saved.id);
      setMessage("Modèle enregistré.");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  async function removeOrReset() {
    if (!draft) return;
    const question = draft.builtin ? "Rétablir le texte d'origine de ce modèle ?" : `Supprimer le modèle « ${draft.title} » ?`;
    if (!window.confirm(question)) return;
    setBusy(true);
    try {
      if (unsavedIds.includes(draft.id)) setUnsavedIds((ids) => ids.filter((id) => id !== draft.id));
      else await DeleteDocumentTemplate(draft.id);
      await load(draft.builtin ? draft.id : undefined);
      setMessage(draft.builtin ? "Modèle d'origine rétabli." : "Modèle supprimé.");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  function createTemplate() {
    const title = window.prompt("Titre du nouveau modèle (ex. Ordre de mission)");
    if (!title?.trim()) return;
    let id = templateIdFromTitle(title);
    while (templates.some((t) => t.id === id)) id = `${id.slice(0, 36)}_${Math.floor(Math.random() * 900 + 100)}`;
    const fresh: DocTemplate = {
      id,
      title: title.trim(),
      body: "Nous soussignés, **{{societe.nom}}**, …\n\nFait pour servir et valoir ce que de droit.",
      needsExitDate: false,
      builtin: false,
      modified: false,
    };
    setTemplates((current) => [...current, fresh]);
    setUnsavedIds((ids) => [...ids, id]);
    setSelected(id);
    setDraft(fresh);
    setPreview("");
  }

  if (!isNative()) return <section className="panel settings-section"><h3>Modèles de documents</h3><p>Disponible dans l'application de bureau.</p></section>;

  return (
    <section className="panel settings-section template-editor" aria-labelledby="tpl-title">
      <header className="settings-section-head">
        <div>
          <h3 id="tpl-title">Modèles de documents RH</h3>
          <p>Personnalisez les attestations, certificats et vos propres documents. Les champs {"{{…}}"} sont remplacés par les données du salarié.</p>
        </div>
        <button type="button" className="button secondary" onClick={createTemplate} disabled={!isAdmin}>Nouveau modèle</button>
      </header>
      <div className="tpl-layout">
        <nav className="tpl-list" aria-label="Modèles">
          {templates.map((t) => (
            <button key={t.id} type="button" className={t.id === selected ? "active" : ""} onClick={() => choose(t.id)}>
              <span>{t.title}</span>
              <small>{t.builtin ? (t.modified ? "Standard · modifié" : "Standard") : "Personnalisé"}</small>
            </button>
          ))}
        </nav>
        {draft && (
          <div className="tpl-edit">
            <label className="field pm-control">
              <span className="control-label">Titre</span>
              <span className="control-shell">
                <input value={draft.title} maxLength={80} readOnly={!isAdmin} onChange={(e) => setDraft({ ...draft, title: e.target.value })} />
              </span>
            </label>
            <div className="tpl-placeholders" aria-label="Insérer un champ">
              {placeholders.map((p) => (
                <button key={p.key} type="button" title={`${p.label} — ex. ${p.example}`} disabled={!isAdmin} onClick={() => insertPlaceholder(p.key)}>
                  {p.label}
                </button>
              ))}
            </div>
            <label className="field pm-control">
              <span className="control-label">
                Contenu
                <small>Ligne vide = nouveau paragraphe · **texte** = gras</small>
              </span>
              <textarea ref={area} className="tpl-body" value={draft.body} readOnly={!isAdmin} rows={14} onChange={(e) => setDraft({ ...draft, body: e.target.value })} />
            </label>
            {unknown.length > 0 && <p className="settings-alert">Champs inconnus : {unknown.map((k) => `{{${k}}}`).join(", ")}</p>}
            <label className="tpl-check">
              <input type="checkbox" checked={draft.needsExitDate} disabled={!isAdmin || draft.builtin} onChange={(e) => setDraft({ ...draft, needsExitDate: e.target.checked })} />
              Demande une date de sortie
            </label>
            <div className="settings-actions">
              <select aria-label="Salarié pour l'aperçu" value={employeeId} onChange={(e) => setEmployeeId(e.target.value)}>
                {employees.map((e) => (
                  <option key={e.id} value={e.id}>{e.lastName} {e.firstName} ({e.id})</option>
                ))}
              </select>
              <button type="button" className="button secondary" onClick={() => void runPreview()} disabled={busy || !employeeId || unknown.length > 0}>Aperçu</button>
              {(draft.modified || !draft.builtin) && (
                <button type="button" className="button secondary" onClick={() => void removeOrReset()} disabled={!isAdmin || busy}>
                  {draft.builtin ? "Rétablir l'original" : "Supprimer"}
                </button>
              )}
              <button type="button" className="button primary" onClick={() => void save()} disabled={!isAdmin || busy || unknown.length > 0 || (!dirty && !unsavedIds.includes(draft.id))}>
                Enregistrer
              </button>
            </div>
            {message && <p className="settings-message" role="status">{message}</p>}
          </div>
        )}
        {preview && (
          <div className="tpl-preview">
            <iframe title="Aperçu du modèle" srcDoc={preview} sandbox="allow-same-origin allow-modals" />
          </div>
        )}
      </div>
    </section>
  );
}
