// Static entries of the command palette (pages, actions, periods, sites,
// documents, settings, guide), built from what the signed-in user may open:
// `pages` is the navigation already filtered by module rights.
import { t, type MessageKey } from "../i18n";
import { formatPeriodLong, ofPeriod } from "./period-label";
import { pt, type PaletteKey } from "./palette-messages";

export type PaletteKind = "recent" | "employee" | "action" | "page" | "period" | "site" | "document" | "setting" | "guide";

export type PaletteItem = {
  /** Stable key, also stored in the recent list (never personal data beyond a label). */
  key: string;
  kind: Exclude<PaletteKind, "recent">;
  label: string;
  detail?: string;
  /** Extra searchable words (not shown). */
  keywords?: string;
  run: () => void;
};

export type SettingsTabId = "company" | "templates" | "system" | "data" | "sync" | "setup" | "privacy" | "diagnostic" | "help";

export type PaletteContext = {
  pages: { route: string; label: string }[];
  periods: { period: string; status: string }[];
  activePeriod: string;
  sites: { id: string; name: string }[];
  isAdmin: boolean;
  dark: boolean;
  guideArticles: { id: string; title: string; keywords?: string; tour?: string }[];
  tours: { page: string; title: string }[];
  actions: {
    goTo: (route: string) => void;
    selectPeriod: (period: string) => void;
    selectSite: (siteId: string) => void;
    newEmployee: () => void;
    newPeriod: () => void;
    toggleTheme: () => void;
    openSettings: (tab: SettingsTabId) => void;
    openArticle: (id: string) => void;
    startTour: (page: string) => void;
  };
};

const SETTINGS_TABS: [SettingsTabId, MessageKey, string][] = [
  ["company", "settings.tab.company", "ICE IF RC CNSS RIB Sage comptes matricule numérotation"],
  ["templates", "settings.tab.templates", "modèles attestation en-tête pied de page"],
  ["system", "settings.tab.system", "autorisations"],
  ["data", "settings.tab.data", "sauvegarde restauration base données instantané"],
  ["sync", "settings.tab.sync", "relais jeton synchronisation sites"],
  ["setup", "settings.tab.setup", "configuration checklist"],
  ["privacy", "settings.tab.privacy", "télémétrie confidentialité"],
  ["diagnostic", "settings.tab.diagnostic", "journal logs"],
  ["help", "settings.tab.help", "aide articles"],
];

const DOCUMENTS: [PaletteKey, string, string][] = [
  ["palette.doc.attestationTravail", "hrdocs", "attestation travail"],
  ["palette.doc.attestationSalaire", "hrdocs", "attestation salaire"],
  ["palette.doc.certificatTravail", "hrdocs", "certificat travail sortie"],
  ["palette.doc.soldeToutCompte", "hrdocs", "stc solde tout compte licenciement indemnité"],
  ["palette.doc.payslips", "payroll", "bulletin fiche de paie"],
  ["palette.doc.livre", "exports", "livre de paie journal"],
  ["palette.doc.bds", "cnss", "bds damancom cnss déclaration"],
  ["palette.doc.signature", "signature", "signature électronique pdf"],
];

export function buildPaletteItems(ctx: PaletteContext): PaletteItem[] {
  const allowed = new Set(ctx.pages.map((page) => page.route));
  const can = (route: string) => allowed.has(route);
  const { actions } = ctx;
  const items: PaletteItem[] = [];

  // --- Actions ---------------------------------------------------------------
  if (can("employees"))
    items.push({ key: "action:new-employee", kind: "action", label: pt("palette.action.newEmployee"), keywords: "ajouter créer embaucher salarié", run: actions.newEmployee });
  if (can("payroll")) {
    const drafts = ctx.periods.filter((period) => period.status !== "closed");
    const targets = drafts.length ? drafts.slice(0, 3) : ctx.activePeriod ? [{ period: ctx.activePeriod, status: "" }] : [];
    for (const { period } of targets)
      items.push({
        key: `action:prepare:${period}`,
        kind: "action",
        label: pt("palette.action.preparePayroll", { ofMonth: ofPeriod(period), month: formatPeriodLong(period) }),
        detail: period,
        keywords: "paie calculer variables contrôler",
        run: () => {
          actions.selectPeriod(period);
          actions.goTo("payroll");
        },
      });
    items.push({ key: "action:new-period", kind: "action", label: pt("palette.action.newPeriod"), keywords: "mois période ouvrir", run: actions.newPeriod });
  }
  if (can("cnss")) items.push({ key: "action:export-cnss", kind: "action", label: pt("palette.action.exportCnss"), keywords: "bds damancom", run: () => actions.goTo("cnss") });
  if (can("exports"))
    items.push({ key: "action:bank-transfer", kind: "action", label: pt("palette.action.bankTransfer"), keywords: "simt iso 20022 virement banque sage", run: () => actions.goTo("exports") });
  items.push({
    key: "action:theme",
    kind: "action",
    label: pt(ctx.dark ? "palette.action.lightMode" : "palette.action.darkMode"),
    keywords: "thème sombre clair dark",
    run: actions.toggleTheme,
  });

  // --- Pages -------------------------------------------------------------------
  for (const page of ctx.pages)
    items.push({ key: `page:${page.route}`, kind: "page", label: page.label, detail: pt("palette.detail.page"), keywords: page.route, run: () => actions.goTo(page.route) });

  // --- Pay periods -------------------------------------------------------------
  if (can("payroll") || can("periods"))
    for (const { period, status } of ctx.periods)
      items.push({
        key: `period:${period}`,
        kind: "period",
        label: formatPeriodLong(period),
        detail: `${period} · ${pt(status === "closed" ? "palette.detail.closed" : "palette.detail.draft")}`,
        keywords: period,
        run: () => {
          actions.selectPeriod(period);
          actions.goTo(can("payroll") ? "payroll" : "periods");
        },
      });

  // --- Sites -------------------------------------------------------------------
  for (const site of ctx.sites)
    items.push({
      key: `site:${site.id}`,
      kind: "site",
      label: site.name,
      detail: `${site.id} · ${pt("palette.detail.siteSelect")}`,
      keywords: site.id,
      run: () => {
        actions.selectSite(site.id);
        if (ctx.isAdmin && can("sites")) actions.goTo("sites");
      },
    });

  // --- Documents ---------------------------------------------------------------
  for (const [key, route, keywords] of DOCUMENTS)
    if (can(route)) items.push({ key: `document:${key}`, kind: "document", label: pt(key), keywords, run: () => actions.goTo(route) });

  // --- Settings ----------------------------------------------------------------
  if (can("settings"))
    for (const [tab, label, keywords] of SETTINGS_TABS)
      if (tab !== "setup" || ctx.isAdmin)
        items.push({ key: `setting:${tab}`, kind: "setting", label: t(label), keywords, run: () => actions.openSettings(tab) });

  // --- Guide -------------------------------------------------------------------
  if (can("settings"))
    for (const article of ctx.guideArticles)
      items.push({
        key: `guide:${article.id}`,
        kind: "guide",
        label: article.title,
        detail: pt("palette.detail.helpArticle"),
        keywords: article.keywords,
        run: () => actions.openArticle(article.id),
      });
  for (const tour of ctx.tours)
    if (can(tour.page))
      items.push({ key: `tour:${tour.page}`, kind: "guide", label: pt("palette.action.tour", { page: tour.title }), keywords: "visite tour guide", run: () => actions.startTour(tour.page) });

  return items;
}
