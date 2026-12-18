// « Configuration de l'entreprise »: admin checklist that ticks itself from
// real data (GetSetupChecklist facts: counts only) and keeps manual
// confirmations + the dismissed flag in app_settings (SaveSetupChecklist).
import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import { GetSetupChecklist, GetUpdateStatus, ListSites, SaveSetupChecklist, SaveSite } from "../../wailsjs/go/main/App";
import { useGuide } from "./guide-context";
import type { SettingsTab } from "./guide-context";
import { checkCNSSAffiliate, checkRIB, maInputMax } from "../ma-validation";
import type { GuidePage } from "./tours";
import { translateKnown } from "../i18n/errors";
import { t } from "../i18n";

export type SetupSiteFacts = {
  id: string;
  name: string;
  color: string;
  isLocal: boolean;
  hasCnssAffiliate: boolean;
  hasRib: boolean;
  hasSyncEndpoint: boolean;
  hasSyncToken: boolean;
  employees: number;
};

export type SetupFacts = {
  companyMissing: string[];
  hasLogo: boolean;
  sageMapped: boolean;
  sites: SetupSiteFacts[];
  nonAdminUsers: number;
  employees: number;
  periods: number;
  devices: number;
  relayConfigured: boolean;
  relayDailyBackup: boolean;
  relayLastBackupAt: string;
};

export type SetupChecklist = { confirmed: string[]; dismissed: boolean; facts: SetupFacts };
export type UpdateFacts = { silentUpdates?: boolean; lastCheck?: string };

export type SetupStepId =
  | "company"
  | "letterhead"
  | "sites"
  | "users"
  | "employees"
  | "payroll"
  | "devices"
  | "period"
  | "sage"
  | "backup"
  | "sync"
  | "updates";

export type SetupStep = {
  id: SetupStepId;
  title: string;
  detail: string;
  done: boolean;
  /** Ticked from data (not by « Marquer comme fait »). */
  auto: boolean;
  /** « Marquer comme fait » is offered. */
  manual: boolean;
  optional: boolean;
  page: GuidePage;
  tab?: SettingsTab;
};

export type SiteSetupItem = { id: string; label: string; done: boolean; optional: boolean };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

export const emptyFacts: SetupFacts = {
  companyMissing: ["Raison sociale", "ICE", "IF", "RC", "N° CNSS", "RIB"],
  hasLogo: false,
  sageMapped: false,
  sites: [],
  nonAdminUsers: 0,
  employees: 0,
  periods: 0,
  devices: 0,
  relayConfigured: false,
  relayDailyBackup: false,
  relayLastBackupAt: "",
};

/** « 3 mois », « 2 comptes gestionnaires » : every word takes the plural,
 *  except words already ending in s, x or z (mois, prix, nez). */
export function plural(count: number, words: string) {
  if (count <= 1) return `${count} ${words}`;
  return `${count} ${words.split(" ").map((w) => (/[sxz]$/i.test(w) ? w : `${w}s`)).join(" ")}`;
}

/** Items of « Terminer la configuration du site ». */
export function siteSetupItems(site: SetupSiteFacts): SiteSetupItem[] {
  const items: SiteSetupItem[] = [
    { id: "name", label: "Nom du site", done: site.name.trim() !== "", optional: false },
    { id: "color", label: "Couleur du site", done: site.color.trim() !== "", optional: false },
    { id: "cnss", label: "N° d’affiliation CNSS", done: site.hasCnssAffiliate, optional: false },
    { id: "rib", label: "RIB du site", done: site.hasRib, optional: false },
    { id: "employees", label: "Salariés rattachés", done: site.employees > 0, optional: false },
  ];
  if (!site.isLocal) {
    items.push({ id: "sync", label: "Point de synchronisation et jeton", done: site.hasSyncEndpoint && site.hasSyncToken, optional: true });
  }
  return items;
}

/** Site ready for the « Sites » step: colour, CNSS affiliate and RIB (employees are tracked by their own step). */
export function siteComplete(site: SetupSiteFacts) {
  return site.color.trim() !== "" && site.hasCnssAffiliate && site.hasRib;
}

/** The checklist steps, ticked from facts or manual confirmations. */
export function computeSetupSteps(checklist: SetupChecklist, updates: UpdateFacts = {}): SetupStep[] {
  const facts = { ...emptyFacts, ...checklist.facts };
  const confirmed = new Set(checklist.confirmed ?? []);
  const sitesDone = facts.sites.filter(siteComplete).length;
  const syncedSite = facts.sites.some((site) => !site.isLocal && site.hasSyncEndpoint && site.hasSyncToken);
  const step = (
    id: SetupStepId,
    title: string,
    auto: boolean,
    detail: string,
    page: GuidePage,
    options: { tab?: SettingsTab; manual?: boolean; optional?: boolean } = {},
  ): SetupStep => {
    const manual = Boolean(options.manual);
    return {
      id,
      title,
      detail,
      auto,
      manual,
      optional: Boolean(options.optional),
      done: auto || (manual && confirmed.has(id)),
      page,
      tab: options.tab,
    };
  };
  return [
    step(
      "company",
      "Société complète",
      facts.companyMissing.length === 0,
      facts.companyMissing.length ? t("setup.aRenseigner", { companyMissing: facts.companyMissing.join(", ") }) : t("setup.iceIfRcCnssEt"),
      "settings",
      { tab: "company" },
    ),
    step("letterhead", "En-tête & logo", facts.hasLogo, facts.hasLogo ? t("setup.logoEnregistre") : t("setup.ajoutezLeLogoImprimeSur"), "settings", { tab: "company" }),
    step(
      "sites",
      "Sites",
      facts.sites.length > 0 && sitesDone === facts.sites.length,
      t("setup.siteSAvecCouleurAffiliation", { sitesDone, sitesCount: facts.sites.length }),
      "sites",
    ),
    step(
      "users",
      "Utilisateurs & droits",
      facts.nonAdminUsers > 0,
      facts.nonAdminUsers > 0 ? plural(facts.nonAdminUsers, "compte gestionnaire") : t("setup.creezLesComptesDesGestionnaires"),
      "access",
      { manual: true },
    ),
    step("employees", "Salariés", facts.employees > 0, facts.employees > 0 ? plural(facts.employees, "salarié") : t("setup.ajoutezOuImportezVosSalaries"), "employees"),
    step(
      "payroll",
      "Paramètres de paie vérifiés",
      false,
      "Relisez les règles intégrées (CNSS, AMO, IR, heures supplémentaires, ancienneté) dans le Centre d’aide",
      "settings",
      { tab: "help", manual: true },
    ),
    step(
      "devices",
      "Pointeuses / navette",
      facts.devices > 0,
      facts.devices > 0 ? plural(facts.devices, "pointeuse") : t("setup.facultatifRaccordezUnePointeuseOu"),
      "devices",
      { manual: true, optional: true },
    ),
    step("period", "Premier mois de paie", facts.periods > 0, facts.periods > 0 ? plural(facts.periods, "mois") + " de paie" : t("setup.creezVotrePremierMoisDe"), "periods"),
    step("sage", "Comptabilité Sage", facts.sageMapped, facts.sageMapped ? t("setup.comptesSageEnregistres") : t("setup.verifiezLeJournalEtLes"), "settings", {
      tab: "company",
      manual: true,
    }),
    step(
      "backup",
      "Sauvegarde",
      facts.relayDailyBackup || facts.relayLastBackupAt !== "",
      facts.relayDailyBackup ? t("setup.sauvegardeQuotidienneDistanteActive") : t("setup.faitesUneSauvegardePaiebakEt"),
      "settings",
      { tab: "data", manual: true },
    ),
    step(
      "sync",
      "Synchronisation",
      facts.relayConfigured || syncedSite,
      facts.relayConfigured || syncedSite ? t("setup.synchronisationConfiguree") : t("setup.facultatifReliezVosSitesOu"),
      "settings",
      { tab: "sync", manual: true, optional: true },
    ),
    step(
      "updates",
      "Mises à jour",
      Boolean(updates.silentUpdates || updates.lastCheck),
      updates.silentUpdates ? t("setup.installationAutomatiqueActivee") : updates.lastCheck ? t("setup.rechercheDeMisesAJour") : t("setup.choisissezLeModeDeMise"),
      "settings",
      { tab: "data", manual: true },
    ),
  ];
}

export function useSetupChecklist() {
  const [checklist, setChecklist] = useState<SetupChecklist | null>(null);
  const [updates, setUpdates] = useState<UpdateFacts>({});
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    if (!isNative()) {
      setChecklist({ confirmed: [], dismissed: false, facts: emptyFacts });
      return;
    }
    try {
      setChecklist((await GetSetupChecklist()) as unknown as SetupChecklist);
      setError("");
    } catch (err) {
      setError(String(err));
    }
    GetUpdateStatus()
      .then((status) => setUpdates(status as UpdateFacts))
      .catch(() => {});
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = useCallback(
    async (next: { confirmed: string[]; dismissed: boolean }) => {
      if (!checklist) return;
      if (!isNative()) {
        setChecklist({ ...checklist, ...next });
        return;
      }
      try {
        setChecklist((await SaveSetupChecklist({ ...checklist, ...next } as never)) as unknown as SetupChecklist);
      } catch (err) {
        setError(String(err));
      }
    },
    [checklist],
  );

  return { checklist, updates, error, reload: load, save };
}

/** localStorage key of the open/closed state of the steps (one per placement). */
export const setupChecklistOpenKey = (placement: string) => `paiemaroc.setupChecklist.open.${placement}`;

function readOpen(placement: string): boolean {
  try {
    return window.localStorage.getItem(setupChecklistOpenKey(placement)) === "1";
  } catch {
    return false;
  }
}

/** Both labels share one grid cell: the button keeps the width of the longer one. */
function StableLabel({ on, whenOn, whenOff }: { on: boolean; whenOn: string; whenOff: string }) {
  return (
    <span className="stable-label">
      <span className={on ? undefined : "off"} aria-hidden={on ? undefined : true}>{whenOn}</span>
      <span className={on ? "off" : undefined} aria-hidden={on ? true : undefined}>{whenOff}</span>
    </span>
  );
}

export function SetupChecklistPanel({ placement }: { placement: "overview" | "settings" }) {
  const guide = useGuide();
  const { checklist, updates, error, reload, save } = useSetupChecklist();
  const [siteId, setSiteId] = useState("");
  // A dropdown: closed by default to its header row, the choice remembered.
  const [open, setOpen] = useState(() => readOpen(placement));
  const toggleOpen = () => {
    setOpen((current) => {
      try {
        window.localStorage.setItem(setupChecklistOpenKey(placement), current ? "0" : "1");
      } catch {
        // storage unavailable: the choice lasts for this session only
      }
      return !current;
    });
  };
  if (!checklist) return null;
  if (placement === "overview" && checklist.dismissed) return null;
  const steps = computeSetupSteps(checklist, updates);
  const done = steps.filter((step) => step.done).length;
  const confirmed = checklist.confirmed ?? [];
  const toggle = (id: string, on: boolean) =>
    save({ dismissed: checklist.dismissed, confirmed: on ? [...confirmed, id] : confirmed.filter((value) => value !== id) });

  return (
    <section className={`panel setup-checklist${open ? " open" : ""}`} data-tour="setup-checklist" aria-labelledby={`setup-title-${placement}`}>
      <div className="panel-head setup-head">
        <div>
          <span className="eyebrow">{t("setup.premiersPas")}</span>
          <h2 id={`setup-title-${placement}`}>{t("settings.tab.setup")}</h2>
        </div>
        <div className="setup-progress-box">
          <span className="setup-progress-label" aria-live="polite">
            {t("setup.stepsDone", { done, total: steps.length })}
          </span>
          <progress className="setup-progress" max={steps.length} value={done} aria-label={`Progression : ${done} sur ${steps.length}`} />
          <button
            type="button"
            className="button secondary small setup-toggle"
            aria-expanded={open}
            aria-controls={`setup-steps-${placement}`}
            aria-label={open ? t("setup.hideSteps") : t("setup.showSteps")}
            onClick={toggleOpen}
          >
            <StableLabel on={open} whenOn={t("setup.hideSteps")} whenOff={t("setup.showSteps")} />
          </button>
          {placement === "overview" ? (
            <button type="button" className="button secondary small" onClick={() => save({ confirmed, dismissed: true })}>
              {t("setup.masquerLaListe")}
            </button>
          ) : (
            checklist.dismissed && (
              <button type="button" className="button secondary small" onClick={() => save({ confirmed, dismissed: false })}>
                {t("setup.afficherSurLaVueDensemble")}
              </button>
            )
          )}
        </div>
      </div>
      {error && <p className="setup-error" role="alert">{error}</p>}
      <div className="setup-body" id={`setup-steps-${placement}`} hidden={!open}>
      <p className="setup-intro">{t("setup.lesEtapesSeCochentSeules")}</p>
      <ol className="setup-steps">
        {steps.map((step) => (
          <li key={step.id} className={step.done ? "done" : ""} data-step={step.id}>
            <span className="setup-mark" aria-hidden="true">{step.done ? "✓" : ""}</span>
            <span className="setup-text">
              <strong>
                {translateKnown(step.title)}
                {step.optional && <em> {t("common.optional")}</em>}
                <span className="visually-hidden">{step.done ? " : fait" : t("setup.aFaire")}</span>
              </strong>
              <small>{translateKnown(step.detail)}</small>
              {step.id === "sites" && checklist.facts.sites.length > 0 && (
                <span className="setup-sites">
                  {checklist.facts.sites.map((site) => (
                    <button
                      key={site.id}
                      type="button"
                      className={`setup-site${siteComplete(site) ? " done" : ""}`}
                      onClick={() => setSiteId(site.id)}
                      aria-label={t("setup.terminerLaConfigurationDuSite2", { name: site.name })}
                    >
                      <i style={{ background: site.color || undefined }} aria-hidden="true" />
                      {site.name}
                      {siteComplete(site) ? " ✓" : ""}
                    </button>
                  ))}
                </span>
              )}
            </span>
            <span className="setup-actions">
              {step.manual && !step.auto && (
                <button
                  type="button"
                  className="button secondary small"
                  onClick={() => toggle(step.id, !step.done)}
                  aria-label={
                    step.done
                      ? t("setup.rouvrirLetape", { title: translateKnown(step.title) })
                      : t("setup.marquerCommeFait2", { title: translateKnown(step.title) })
                  }
                >
                  <StableLabel on={step.done} whenOn={t("setup.rouvrir")} whenOff={t("setup.marquerCommeFait")} />
                </button>
              )}
              <button type="button" className="button secondary small" aria-label={t("setup.ouvrirLetape", { title: translateKnown(step.title) })} onClick={() => guide.open(step.page, step.tab)}>
                {t("ef.open")}
              </button>
            </span>
          </li>
        ))}
      </ol>
      </div>
      {siteId && (
        <SiteSetupDialog
          siteId={siteId}
          onClose={() => setSiteId("")}
          onSaved={reload}
        />
      )}
    </section>
  );
}

type SiteRecord = { id: string; name: string; cnssAffiliate: string; rib: string; color: string; [key: string]: unknown };

/** « Terminer la configuration du site »: what is missing, with the CNSS affiliate and RIB editable in place. */
export function SiteSetupDialog({ siteId, onClose, onSaved }: { siteId: string; onClose: () => void; onSaved?: () => void | Promise<void> }) {
  const guide = useGuide();
  const [facts, setFacts] = useState<SetupSiteFacts | null>(null);
  const [record, setRecord] = useState<SiteRecord | null>(null);
  const [cnss, setCnss] = useState("");
  const [rib, setRib] = useState("");
  const [message, setMessage] = useState("");

  const load = useCallback(async () => {
    if (!isNative()) {
      setFacts({ id: siteId, name: siteId, color: "", isLocal: true, hasCnssAffiliate: false, hasRib: false, hasSyncEndpoint: false, hasSyncToken: false, employees: 0 });
      return;
    }
    const [checklist, sites] = await Promise.all([GetSetupChecklist(), ListSites()]);
    const site = (checklist as unknown as SetupChecklist).facts.sites.find((item) => item.id === siteId) ?? null;
    const full = ((sites ?? []) as unknown as SiteRecord[]).find((item) => item.id === siteId) ?? null;
    setFacts(site);
    setRecord(full);
    setCnss(full?.cnssAffiliate ?? "");
    setRib(full?.rib ?? "");
  }, [siteId]);

  useEffect(() => {
    load().catch((err) => setMessage(String(err)));
  }, [load]);

  async function save(event: FormEvent) {
    event.preventDefault();
    // Same formats as the server (ma-validation.ts ↔ store.SaveSite).
    const affiliate = checkCNSSAffiliate(cnss);
    const cleanRib = checkRIB(rib);
    setCnss(affiliate.value);
    setRib(cleanRib.value);
    if (affiliate.error) return setMessage(affiliate.error);
    if (cleanRib.error) return setMessage(cleanRib.error);
    if (!record) return;
    try {
      // An empty syncToken keeps the stored one (store.SaveSite).
      await SaveSite({ ...record, cnssAffiliate: affiliate.value, rib: cleanRib.value, syncToken: "" } as never);
      setMessage(t("setup.siteEnregistre"));
      await load();
      await onSaved?.();
    } catch (err) {
      setMessage(String(err).replace(/^Error:\s*/, "").replace(/^(name|address|cnssAffiliate|rib):\s*/, ""));
    }
  }

  const items = facts ? siteSetupItems(facts) : [];
  const done = items.filter((item) => item.done).length;
  return (
    <div className="backdrop">
      <form className="dialog compact site-setup-dialog" onSubmit={save} aria-label={t("setup.configurationDuSite", { siteId: facts?.name ?? siteId })}>
        <div className="dialog-head">
          <div>
            <span className="eyebrow">SITE {siteId}</span>
            <h2>{t("setup.terminerLaConfigurationDuSite")}</h2>
          </div>
          <button type="button" onClick={onClose} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <p className="setup-progress-label">
          <strong>{done}/{items.length}</strong> éléments
        </p>
        <ul className="setup-steps site-setup-items">
          {items.map((item) => (
            <li key={item.id} className={item.done ? "done" : ""} data-item={item.id}>
              <span className="setup-mark" aria-hidden="true">{item.done ? "✓" : ""}</span>
              <span className="setup-text">
                <strong>
                  {item.label}
                  {item.optional && <em> {t("common.optional")}</em>}
                  <span className="visually-hidden">{item.done ? " : fait" : t("setup.aFaire")}</span>
                </strong>
              </span>
            </li>
          ))}
        </ul>
        {record && (
          <div className="site-setup-fields">
            <label className="field">
              <span>{t("setup.nDaffiliationCnssDuSite")}</span>
              <input value={cnss} onChange={(event) => setCnss(event.target.value)} inputMode="numeric" placeholder="6389408" maxLength={maInputMax.cnssAffiliate} />
            </label>
            <label className="field">
              <span>{t("setup.ribDuSite24Chiffres")}</span>
              <input value={rib} onChange={(event) => setRib(event.target.value)} inputMode="numeric" placeholder="011780000012345678901296" maxLength={maInputMax.rib} />
            </label>
          </div>
        )}
        {message && <p className="setup-message" role="status">{message}</p>}
        <div className="dialog-actions">
          <button
            type="button"
            className="button secondary"
            onClick={() => {
              onClose();
              guide.open("sites");
            }}
          >
            {t("setup.couleurSynchroPageSites")}
          </button>
          {record && <button className="button primary">{t("setup.enregistrerCnssEtRib")}</button>}
        </div>
      </form>
    </div>
  );
}

/** Site card entry point (Sites page): opens « Terminer la configuration du site ». */
export function SiteSetupButton({ siteId, siteName, onSaved }: { siteId: string; siteName: string; onSaved?: () => void | Promise<void> }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className="button secondary small" onClick={() => setOpen(true)} aria-label={t("setup.terminerLaConfigurationDuSite3", { siteName })}>
        {t("setup.terminerLaConfiguration")}
      </button>
      {open && <SiteSetupDialog siteId={siteId} onClose={() => setOpen(false)} onSaved={onSaved} />}
    </>
  );
}
