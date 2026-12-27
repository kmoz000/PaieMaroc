import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { GetMatriculeNumbering, ListSites, SaveMatriculeScheme } from "../wailsjs/go/main/App";
import { BusyButton, Input, Select, Toggle } from "./form-controls";
import {
  defaultMatriculeScheme,
  matriculeSeparators,
  normalizeMatriculeScheme,
  renderMatricule,
  validateMatriculeScheme,
  type MatriculeScheme,
} from "./matricule-scheme";
import { t } from "./i18n";
import { useUnsavedGuard } from "./unsaved-changes";
import MatriculeRenumberDialog from "./matricule-renumber-dialog";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const message = (error: unknown) => String(error).replace(/^Error:\s*/, "");

type SiteRef = { id: string; name: string };

/** Synchronisation state of the numbering (GetMatriculeNumbering). */
export type NumberingSync = { syncActive: boolean; sharedLocked: boolean; proposedCode: string; codeConflict: boolean };
const noSync: NumberingSync = { syncActive: false, sharedLocked: false, proposedCode: "", codeConflict: false };

/**
 * Paramètres › Numérotation des matricules (admin only). In a sync group the
 * scheme is set by the main site; each installation only sets its code.
 */
export function MatriculeSettingsPanel({ isAdmin, notify }: { isAdmin: boolean; notify: (message: string) => void }) {
  const [scheme, setScheme] = useState<MatriculeScheme>(defaultMatriculeScheme);
  // Last saved scheme: « Enregistrer » compares with it, never with the defaults.
  const [saved, setSaved] = useState<MatriculeScheme>(defaultMatriculeScheme);
  const [sites, setSites] = useState<SiteRef[]>([]);
  const [loaded, setLoaded] = useState(!isNative());
  const [saving, setSaving] = useState(false);
  const [sync, setSync] = useState<NumberingSync>(noSync);
  const [renumbering, setRenumbering] = useState(false);

  useEffect(() => {
    if (!isNative()) return;
    GetMatriculeNumbering()
      .then((value) => {
        const loadedScheme = normalizeMatriculeScheme(value.scheme);
        setScheme(loadedScheme);
        setSaved(loadedScheme);
        setSync({ syncActive: value.syncActive, sharedLocked: value.sharedLocked, proposedCode: value.proposedCode, codeConflict: value.codeConflict });
        setLoaded(true);
      })
      .catch((error) => notify(t("mat.numerotationDesMatricules2", { error: message(error) })));
    ListSites()
      .then((list) => setSites((list ?? []).map((site) => ({ id: site.id, name: site.name }))))
      .catch(() => undefined);
  }, [notify]);

  const siteIds = sites.map((site) => site.id);
  const errors = validateMatriculeScheme(scheme, siteIds);
  if (sync.syncActive && scheme.mode === "auto" && !scheme.installationCode.trim() && !errors.installationCode)
    errors.installationCode = t("mat.codeRequired");
  const errorCount = Object.keys(errors).length;
  const hasErrors = errorCount > 0;
  const ro = !isAdmin || !loaded;
  const payloadOf = (value: MatriculeScheme) => ({
    ...value,
    prefix: value.prefix.trim().toUpperCase(),
    installationCode: value.installationCode.trim().toUpperCase(),
  });
  const dirty = JSON.stringify(payloadOf(scheme)) !== JSON.stringify(payloadOf(saved));
  useUnsavedGuard("matricule-settings", t("mat.numerotationDesMatricules"), !ro && dirty);
  // Shared part of the scheme: set by the main site while sync is on.
  const sharedRo = ro || sync.sharedLocked;
  const auto = scheme.mode === "auto";
  const set = <K extends keyof MatriculeScheme>(key: K) => (value: MatriculeScheme[K]) =>
    setScheme((current) => ({ ...current, [key]: value }));
  const year = new Date().getFullYear();
  const exampleSites = scheme.siteSegment && sites.length ? sites.slice(0, 3) : [{ id: siteIds[0] ?? "SITE-01", name: "" }];

  async function save(event: FormEvent) {
    event.preventDefault();
    if (ro) return;
    if (hasErrors) {
      notify(t("cs.saveStateErrors", { count: errorCount }));
      return;
    }
    setSaving(true);
    try {
      const payload = payloadOf(scheme);
      const stored = isNative() ? normalizeMatriculeScheme(await SaveMatriculeScheme(payload as never)) : payload;
      setScheme(stored);
      setSaved(stored);
      notify(t("mat.numerotationDesMatriculesEnregistree"));
    } catch (error) {
      notify(message(error));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="panel settings-section matricule-settings" onSubmit={save} noValidate aria-label={t("mat.numerotationDesMatricules")}>
      <header>
        <h2>{t("mat.numerotationDesMatricules")}</h2>
        <p>
          {t("mat.uniqueNote")}
        </p>
      </header>
      <div className="settings-body">
        {sync.sharedLocked && (
          <div className="banner" role="note" data-testid="matricule-locked">
            <div>
              <strong>{t("mat.lockedByMain")}</strong>
            </div>
          </div>
        )}
        {auto && (
          <fieldset disabled={ro} className="settings-grid">
            <Input
              label={t("mat.codeDeCetteInstallation")}
              hint={sync.syncActive ? t("mat.codeRequired") : t("mat.optionnel6CarPropreA")}
              value={scheme.installationCode}
              set={(v) => set("installationCode")(v.toUpperCase())}
              maxLength={6}
              error={errors.installationCode ?? (sync.codeConflict ? t("mat.codeConflict") : undefined)}
            />
            {sync.syncActive && sync.proposedCode && sync.proposedCode !== scheme.installationCode && (
              <button type="button" className="button secondary" onClick={() => set("installationCode")(sync.proposedCode)}>
                {t("mat.useProposed", { code: sync.proposedCode })}
              </button>
            )}
          </fieldset>
        )}
        <fieldset disabled={sharedRo} className="settings-grid">
          <Select label={t("mat.mode")} value={scheme.mode} set={set("mode")}>
            <option value="auto">{t("mat.automatique")}</option>
            <option value="manual">{t("mat.manuelSaisiAChaqueCreation")}</option>
          </Select>
          {auto && (
            <>
              <Input label={t("mat.prefixe")} hint={t("mat.exEmpVidePossible")} value={scheme.prefix} set={(v) => set("prefix")(v.toUpperCase())} maxLength={12} error={errors.prefix} />
              <Select label={t("mat.separateur")} value={scheme.separator} set={set("separator")}>
                {matriculeSeparators.map(([value, label]) => (
                  <option key={label} value={value}>
                    {label}
                  </option>
                ))}
              </Select>
              <Input
                label={t("mat.nombreDeChiffres")}
                hint={t("mat.completeParDesZeros")}
                type="number"
                value={String(scheme.width)}
                set={(v) => set("width")(Number(v))}
                inputMode="numeric"
                error={errors.width}
              />
              <Input
                label={t("mat.premierNumero")}
                hint={t("mat.numeroDeDepartDeChaque")}
                type="number"
                value={String(scheme.start)}
                set={(v) => set("start")(Number(v))}
                inputMode="numeric"
                error={errors.start}
              />
              <Toggle label={t("mat.inclureLeCodeDuSite")} hint={t("mat.uneSerieDeNumerosPar")} checked={scheme.siteSegment} set={set("siteSegment")} />
              <Toggle label={t("mat.inclureLanneeDembauche")} hint={t("mat.laSerieRepartChaqueAnnee")} checked={scheme.yearSegment} set={set("yearSegment")} />
              <Toggle label={t("mat.matriculeModifiableALaCreation")} hint={t("mat.sinonToujoursAttribueAutomatiquement")} checked={scheme.allowEdit} set={set("allowEdit")} />
            </>
          )}
        </fieldset>
        {auto && scheme.siteSegment && sites.length > 0 && (
          <fieldset disabled={sharedRo} className="settings-grid matricule-site-codes">
            <legend>{t("mat.codeParSite")}</legend>
            {sites.map((site) => (
              <Input
                key={site.id}
                label={`${site.name || site.id} (${site.id})`}
                value={scheme.siteCodes[site.id] ?? ""}
                placeholder={site.id}
                maxLength={12}
                error={errors[`site:${site.id}`]}
                set={(v) => setScheme((current) => ({ ...current, siteCodes: { ...current.siteCodes, [site.id]: v.toUpperCase() } }))}
              />
            ))}
          </fieldset>
        )}
        <div className={`banner ${errors.preview ? "" : "brand"}`} role="status" aria-live="polite" data-testid="matricule-example">
          <div>
            {auto ? (
              <>
                <strong>
                  Exemple :{" "}
                  {exampleSites
                    .map((site) => renderMatricule(scheme, site.id, year, scheme.start))
                    .join(" · ")}
                  {" "}puis {renderMatricule(scheme, exampleSites[0].id, year, scheme.start + 1)}
                </strong>
                <small>
                  {errors.preview ??
                    t("mat.numerosDejaUtilises")}
                </small>
              </>
            ) : (
              <>
                <strong>{t("app.saisieManuelle")}</strong>
                <small>{t("mat.matriculeSaisiACreation")}</small>
              </>
            )}
          </div>
        </div>
        {isAdmin && saved.mode === "auto" && (
          <div className="matricule-renumber">
            <small>{t("mat.renumberHint")}</small>
            <button type="button" className="button secondary" disabled={ro || dirty} onClick={() => setRenumbering(true)}>
              {t("mat.renumberAction")}
            </button>
          </div>
        )}
        {renumbering && (
          <MatriculeRenumberDialog
            onClose={() => setRenumbering(false)}
            onDone={(count) => {
              setRenumbering(false);
              notify(t("mat.renumberDone", { count }));
            }}
          />
        )}
        <div className="dialog-actions">
          {!ro && (
            <small className={`settings-save-state${dirty ? " is-dirty" : ""}`} role="status">
              {saving ? t("common.saving") : !dirty ? t("cs.saveStateSaved") : hasErrors ? t("cs.saveStateErrors", { count: errorCount }) : t("cs.saveStateDirty")}
            </small>
          )}
          <BusyButton busy={saving} busyText={t("common.saving")} className="button primary" type="submit" disabled={ro || saving || !dirty}>
            {t("mat.enregistrerLaNumerotation")}
          </BusyButton>
        </div>
      </div>
    </form>
  );
}
