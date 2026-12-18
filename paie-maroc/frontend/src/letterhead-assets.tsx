// Cachet et signatures — part of the letterhead (Paramètres société › En-tête
// des documents). Stored and synced with the letterhead like the logo; the
// template editor inserts them with « Insertion › Cachet / Signature ».
import { Suspense, lazy, useState } from "react";
import type { ChangeEvent } from "react";
import type { Letterhead, Signatory } from "./letterhead-settings";

const DrawPad = lazy(() =>
  import("./signature-page").then((m) => ({ default: m.DrawPad })),
);

export const MAX_ASSET_UPLOAD_BYTES = 2 * 1024 * 1024;
export const MAX_SIGNATORIES = 6;

export type AssetKind = "cachet" | "signature";
export type NormalizeAsset = (
  kind: AssetKind,
  dataURL: string,
) => Promise<string>;

function readDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error("Lecture du fichier impossible"));
    reader.readAsDataURL(file);
  });
}

/** Client-side check before the backend normalises the upload. */
export function assetFileError(file: File): string {
  if (!/^image\/(png|jpeg)$/.test(file.type))
    return "Format accepté : PNG (fond transparent de préférence) ou JPEG.";
  if (file.size > MAX_ASSET_UPLOAD_BYTES)
    return "Image trop volumineuse (2 Mo maximum).";
  return "";
}

/**
 * A random, never-reused id: templates reference signatories by id, so a
 * deleted signatory's id must not be given to someone else (and site
 * letterheads must not share ids with the company's).
 */
export function newSignatoryId(
  existing: Signatory[],
  random: () => string = randomToken,
): string {
  const taken = new Set(existing.map((s) => s.id));
  for (;;) {
    const id = `sig-${random()}`;
    if (/^[a-z0-9_-]{1,32}$/.test(id) && !taken.has(id)) return id;
  }
}

function randomToken(): string {
  const bytes = new Uint8Array(8);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(36).padStart(2, "0"))
    .join("")
    .slice(0, 12);
}

const png = (b64: string) => `data:image/png;base64,${b64}`;

export function DocumentAssets({
  value,
  set,
  readOnly,
  normalizeAsset,
  notify,
}: {
  value: Letterhead;
  set: (next: Letterhead) => void;
  readOnly: boolean;
  normalizeAsset: NormalizeAsset;
  notify: (message: string) => void;
}) {
  const [busy, setBusy] = useState("");
  const [drawing, setDrawing] = useState<string | null>(null);
  const signatories = value.signatories ?? [];
  const setSignatories = (next: Signatory[]) =>
    set({ ...value, signatories: next });
  const patch = (id: string, change: Partial<Signatory>) =>
    setSignatories(
      signatories.map((s) => (s.id === id ? { ...s, ...change } : s)),
    );

  async function store(kind: AssetKind, target: string, dataURL: string) {
    setBusy(target);
    try {
      const b64 = await normalizeAsset(kind, dataURL);
      if (kind === "cachet") set({ ...value, stampPng: b64 });
      else patch(target, { imagePng: b64 });
      notify(
        kind === "cachet"
          ? "Cachet prêt : pensez à enregistrer."
          : "Signature prête : pensez à enregistrer.",
      );
    } catch (error) {
      notify(String(error).replace(/^Error:\s*/, ""));
    } finally {
      setBusy("");
    }
  }

  async function pick(
    kind: AssetKind,
    target: string,
    event: ChangeEvent<HTMLInputElement>,
  ) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    const error = assetFileError(file);
    if (error) return notify(error);
    try {
      await store(kind, target, await readDataURL(file));
    } catch (e) {
      notify(String(e).replace(/^Error:\s*/, ""));
    }
  }

  const upload = (
    kind: AssetKind,
    target: string,
    label: string,
    aria: string,
  ) => (
    <label
      className={`button secondary letterhead-upload${busy === target ? " is-busy" : ""}`}
      aria-busy={busy === target || undefined}
    >
      {label}
      <input
        type="file"
        accept="image/png,image/jpeg"
        hidden
        aria-label={aria}
        disabled={readOnly}
        onChange={(e) => void pick(kind, target, e)}
      />
    </label>
  );

  return (
    <div className="doc-assets" aria-label="Cachet et signatures">
      <div className="doc-assets-head">
        <strong>Cachet et signatures</strong>
        <p>
          Insérés dans les modèles (Insertion › Cachet / Signature) et dans «
          Bloc signature ». Un document n'affiche jamais une image manquante :
          le nom et la qualité du signataire sont imprimés à la place.
        </p>
      </div>
      <fieldset disabled={readOnly} className="doc-assets-body">
        <div className="doc-asset-row">
          <span className="letterhead-label">Cachet de la société</span>
          {value.stampPng ? (
            <img
              className="doc-asset-thumb"
              alt="Cachet de la société"
              src={png(value.stampPng)}
            />
          ) : (
            <span className="letterhead-logo-empty">Aucun cachet</span>
          )}
          {upload(
            "cachet",
            "cachet",
            value.stampPng ? "Remplacer" : "Choisir un cachet",
            "Fichier du cachet",
          )}
          {value.stampPng && (
            <button
              type="button"
              className="button secondary"
              onClick={() => set({ ...value, stampPng: "" })}
            >
              Retirer
            </button>
          )}
          <small className="field-hint">
            PNG transparent ou JPEG (le fond blanc d'un scan devient
            transparent), 2 Mo maximum.
          </small>
        </div>

        <div className="doc-signatories">
          <span className="letterhead-label">Signataires autorisés</span>
          {signatories.length === 0 && (
            <span className="letterhead-logo-empty">Aucun signataire.</span>
          )}
          {signatories.map((s, index) => (
            <div
              key={s.id}
              className="doc-signatory"
              aria-label={`Signataire ${index + 1}`}
            >
              <div className="doc-signatory-image">
                {s.imagePng ? (
                  <img
                    className="doc-asset-thumb"
                    alt={`Signature de ${s.name || "ce signataire"}`}
                    src={png(s.imagePng)}
                  />
                ) : (
                  <span className="letterhead-logo-empty">
                    Pas de signature
                  </span>
                )}
              </div>
              <label className="doc-signatory-field">
                Nom
                <input
                  value={s.name}
                  maxLength={120}
                  placeholder="Ex. Karim Alaoui"
                  onChange={(e) => patch(s.id, { name: e.target.value })}
                  aria-invalid={!s.name.trim() || undefined}
                />
              </label>
              <label className="doc-signatory-field">
                Qualité
                <input
                  value={s.title}
                  maxLength={120}
                  placeholder="Ex. Le Directeur des RH"
                  onChange={(e) => patch(s.id, { title: e.target.value })}
                />
              </label>
              <div className="doc-signatory-actions">
                {upload(
                  "signature",
                  s.id,
                  s.imagePng ? "Remplacer" : "Importer",
                  `Image de la signature de ${s.name || "ce signataire"}`,
                )}
                <button
                  type="button"
                  className="button secondary"
                  onClick={() => setDrawing(s.id)}
                >
                  Dessiner
                </button>
                {s.imagePng && (
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => patch(s.id, { imagePng: "" })}
                  >
                    Retirer l'image
                  </button>
                )}
                {index > 0 ? (
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() =>
                      setSignatories([
                        s,
                        ...signatories.filter((o) => o.id !== s.id),
                      ])
                    }
                  >
                    Par défaut
                  </button>
                ) : (
                  <span className="status on">Par défaut</span>
                )}
                <button
                  type="button"
                  className="button secondary danger"
                  aria-label={`Supprimer le signataire ${s.name}`}
                  onClick={() =>
                    setSignatories(signatories.filter((o) => o.id !== s.id))
                  }
                >
                  Supprimer
                </button>
              </div>
            </div>
          ))}
          <button
            type="button"
            className="button secondary"
            disabled={signatories.length >= MAX_SIGNATORIES}
            onClick={() =>
              setSignatories([
                ...signatories,
                {
                  id: newSignatoryId(signatories),
                  name: "",
                  title: "",
                  imagePng: "",
                },
              ])
            }
          >
            Ajouter un signataire
          </button>
          <small className="field-hint">
            Le premier signataire est celui « par défaut ». « Bloc signature »
            appose la signature du signataire indiqué sur le document (jamais
            celle d'une autre personne) et le cachet. {MAX_SIGNATORIES}{" "}
            signataires au maximum.
          </small>
        </div>
      </fieldset>
      {drawing && (
        <div
          className="backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="Dessiner la signature"
          onMouseDown={() => setDrawing(null)}
        >
          <div
            className="dialog compact doc-draw-dialog"
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="doc-draw-head">
              <strong>Dessiner la signature</strong>
              <button
                type="button"
                className="button secondary"
                onClick={() => setDrawing(null)}
              >
                Fermer
              </button>
            </div>
            <Suspense fallback={<p>Chargement…</p>}>
              <DrawPad
                onUse={(signature) => {
                  const id = drawing;
                  setDrawing(null);
                  void store("signature", id, signature.dataURL);
                }}
              />
            </Suspense>
          </div>
        </div>
      )}
    </div>
  );
}
