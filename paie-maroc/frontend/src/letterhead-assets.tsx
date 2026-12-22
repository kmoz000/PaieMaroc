// Cachet et signatures — part of the letterhead (Paramètres société › En-tête
// des documents). Stored and synced with the letterhead like the logo; the
// template editor inserts them with « Insertion › Cachet / Signature ».
import { Suspense, lazy, useState } from "react";
import type { ChangeEvent } from "react";
import type { Letterhead, Signatory } from "./letterhead-settings";
import { t } from "./i18n";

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
    reader.onerror = () => reject(new Error(t("tpl.lectureDuFichierImpossible")));
    reader.readAsDataURL(file);
  });
}

/** Client-side check before the backend normalises the upload. */
export function assetFileError(file: File): string {
  if (!/^image\/(png|jpeg)$/.test(file.type))
    return t("lha.formatAccepte");
  if (file.size > MAX_ASSET_UPLOAD_BYTES)
    return t("lha.imageTropVolumineuse");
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
          ? t("lha.cachetPret")
          : t("lha.signaturePrete"),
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
    <div className="doc-assets" aria-label={t("lha.cachetEtSignatures")}>
      <div className="doc-assets-head">
        <strong>{t("lha.cachetEtSignatures")}</strong>
        <p>{t("lha.utilisesPar")}</p>
      </div>
      <fieldset disabled={readOnly} className="doc-assets-body">
        <div className="doc-asset-row">
          <span className="letterhead-label">{t("tpl.cachetDeLaSociete")}</span>
          {value.stampPng ? (
            <img
              className="doc-asset-thumb"
              alt={t("tpl.cachetDeLaSociete")}
              src={png(value.stampPng)}
            />
          ) : (
            <span className="letterhead-logo-empty">{t("lha.aucunCachet")}</span>
          )}
          {upload(
            "cachet",
            "cachet",
            value.stampPng ? t("tpl.remplacer") : t("lha.choisirUnCachet"),
            t("lha.fichierDuCachet"),
          )}
          {value.stampPng && (
            <button
              type="button"
              className="button secondary"
              onClick={() => set({ ...value, stampPng: "" })}
            >
              {t("lha.retirer")}
            </button>
          )}
          <small className="field-hint">
            {t("lha.pngTransparent")}
          </small>
        </div>

        <div className="doc-signatories">
          <span className="letterhead-label">{t("lha.signatairesAutorises")}</span>
          {signatories.length === 0 && (
            <span className="letterhead-logo-empty">{t("lha.aucunSignataire")}</span>
          )}
          {signatories.map((s, index) => (
            <div
              key={s.id}
              className="doc-signatory"
              aria-label={t("lha.signataireN", { n: index + 1 })}
            >
              <div className="doc-signatory-image">
                {s.imagePng ? (
                  <img
                    className="doc-asset-thumb"
                    alt={t("lha.signatureDe", { name: s.name || t("lha.ceSignataire") })}
                    src={png(s.imagePng)}
                  />
                ) : (
                  <span className="letterhead-logo-empty">
                    {t("lha.pasDeSignature")}
                  </span>
                )}
              </div>
              <label className="doc-signatory-field">
                {t("lha.nom")}
                <input
                  value={s.name}
                  maxLength={120}
                  onChange={(e) => patch(s.id, { name: e.target.value })}
                  aria-invalid={!s.name.trim() || undefined}
                />
              </label>
              <label className="doc-signatory-field">
                {t("lha.qualite")}
                <input
                  value={s.title}
                  maxLength={120}
                  onChange={(e) => patch(s.id, { title: e.target.value })}
                />
              </label>
              <div className="doc-signatory-actions">
                {upload(
                  "signature",
                  s.id,
                  s.imagePng ? t("tpl.remplacer") : t("lha.importer"),
                  t("lha.imageDeLaSignatureDe", { name: s.name || t("lha.ceSignataire") }),
                )}
                <button
                  type="button"
                  className="button secondary"
                  onClick={() => setDrawing(s.id)}
                >
                  {t("lha.dessiner")}
                </button>
                {s.imagePng && (
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => patch(s.id, { imagePng: "" })}
                  >
                    {t("lha.retirerLimage")}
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
                    {t("lha.parDefaut")}
                  </button>
                ) : (
                  <span className="status on">{t("lha.parDefaut")}</span>
                )}
                <button
                  type="button"
                  className="button secondary danger"
                  aria-label={t("lha.supprimerLeSignataire", { name: s.name })}
                  onClick={() =>
                    setSignatories(signatories.filter((o) => o.id !== s.id))
                  }
                >
                  {t("common.delete")}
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
            {t("lha.ajouterUnSignataire")}
          </button>
          <small className="field-hint">
            {t("lha.lePremierEstLeSignataire", { max: MAX_SIGNATORIES })}
          </small>
        </div>
      </fieldset>
      {drawing && (
        <div
          className="backdrop"
          role="dialog"
          aria-modal="true"
          aria-label={t("lha.dessinerLaSignature")}
          onMouseDown={() => setDrawing(null)}
        >
          <div
            className="dialog compact doc-draw-dialog"
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="doc-draw-head">
              <strong>{t("lha.dessinerLaSignature")}</strong>
              <button
                type="button"
                className="button secondary"
                onClick={() => setDrawing(null)}
              >
                {t("common.close")}
              </button>
            </div>
            <Suspense fallback={<p>{t("common.loading")}</p>}>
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
