// Legal tooltips: one entry per rule, keyed by rule id.
//
// Texts are translatable message keys with a French source (legalFr). They
// never contain a figure: every value is a placeholder {path|format} read from
// ENGINE_RULES (engine-values.generated.ts, written from the Go engine), so
// the tooltip always shows what the calculation applies. "year.*" paths read
// the rules of the active payroll year; {year} is that year.
//
// Formats: pct (basis points), mad (centimes), int, num, tenths, plain, and
// list formats irBrackets, seniorityTiers, severanceTiers.
//
// Translating: add an `en` / `ar` object with the same keys to LEGAL_MESSAGES
// (missing keys fall back to French). Keep {placeholders} unchanged.
import { getLocale, type Locale } from "../i18n";
import { ENGINE_RULES } from "./engine-values.generated";

export const legalFr = {
  // --- Shared labels ---------------------------------------------------------
  "legal.ui.button": "Règle : {title}",
  "legal.ui.source": "Source",
  "legal.ui.toConfirm": "à confirmer",
  "legal.ui.appRule": "Règle de l’application (pas un texte légal)",
  "legal.ui.applied": "Valeurs appliquées par le calcul · règles {version} · année {year}",
  "legal.ui.referenceOnly": "Valeur de référence : le calcul ne l’applique pas et ne la contrôle pas.",
  "legal.fmt.bracket": "{rate} jusqu’à {upTo}",
  "legal.fmt.bracketLast": "{rate} au-delà",
  "legal.fmt.seniorityTier": "{rate} après {years} ans",
  "legal.fmt.severanceTier": "{hours} h de salaire par année de service de la {from}e à la {to}e année",
  "legal.fmt.severanceTierLast": "{hours} h au-delà de la {from}e année",
  "legal.fmt.listSeparator": " ; ",

  // --- Cotisations ---------------------------------------------------------
  "legal.cnss.title": "Cotisations CNSS",
  "legal.cnss.text":
    "Prestations sociales : {cnss.employeeRateBp|pct} à la charge du salarié et {cnss.employerRateBp|pct} à la charge de l’employeur, sur le salaire imposable plafonné à {cnss.monthlyCeilingCentimes|mad} par mois.",
  "legal.cnss.source": "Dahir portant loi n° 1-72-184 relatif au régime de sécurité sociale ; taux fixés par décret",

  "legal.amo.title": "Assurance maladie obligatoire (AMO)",
  "legal.amo.text":
    "{amo.employeeRateBp|pct} salarié et {amo.employerRateBp|pct} employeur ({amo.employeeRateBp|pct} plus {amo.employerParticipationRateBp|pct} de participation), sur tout le salaire imposable, sans plafond.",
  "legal.amo.source": "Loi n° 65-00 portant code de la couverture médicale de base ; taux fixés par décret",

  "legal.employerCharges.title": "Allocations familiales et formation professionnelle",
  "legal.employerCharges.text":
    "À la charge de l’employeur seul, sans plafond : allocations familiales {employerOnly.familyAllowanceRateBp|pct} et taxe de formation professionnelle {employerOnly.trainingTaxRateBp|pct} du salaire imposable.",
  "legal.employerCharges.source": "Taux CNSS (allocations familiales) et taxe de formation professionnelle fixés par décret",

  "legal.cimr.title": "Retraite complémentaire CIMR",
  "legal.cimr.text":
    "Taux salarié choisi dans la fiche, de zéro à {cimr.maxEmployeeRateBp|pct} du salaire imposable ; part employeur égale à {cimr.employerFactorTenths|tenths} fois le taux salarié. La part salariale est déduite du net imposable.",
  "legal.cimr.source": "Règlement de la CIMR (régime complémentaire, adhésion de l’employeur)",

  // --- IR ------------------------------------------------------------------
  "legal.irScale.title": "Barème de l’IR",
  "legal.irScale.text":
    "Barème annuel appliqué en {year} : {year.incomeTaxBrackets|irBrackets}. Le net imposable mensuel est annualisé, l’IR annuel est diminué de la réduction pour charges de famille puis ramené au mois.",
  "legal.irScale.source": "CGI, art. 73 ; {year.citations.incomeTax|plain}",

  "legal.professionalExpense.title": "Frais professionnels",
  "legal.professionalExpense.text":
    "Déduction de {year.professionalExpense.rateBp|pct} du brut imposable annuel, ou {year.professionalExpense.highIncomeRateBp|pct} au-delà de {year.professionalExpense.highIncomeThresholdAnnualCentimes|mad} par an, plafonnée à {year.professionalExpense.capAnnualCentimes|mad} par an (année {year}).",
  "legal.professionalExpense.textFlat":
    "Déduction de {year.professionalExpense.rateBp|pct} du brut imposable annuel, plafonnée à {year.professionalExpense.capAnnualCentimes|mad} par an (année {year}).",
  "legal.professionalExpense.source": "CGI, art. 59 ; {year.citations.professionalExpense|plain}",

  "legal.family.title": "Charges de famille",
  "legal.family.text":
    "Réduction d’IR de {year.familyReliefPerDependantAnnualCentimes|mad} par an et par personne à charge en {year}, dans la limite de {family.maxReliefDependants|int} personnes. La fiche accepte jusqu’à {family.maxDependants|int} personnes ; au-delà de la limite, elles ne réduisent plus l’IR.",
  "legal.family.source": "CGI, art. 74 ; {year.citations.familyRelief|plain}",

  "legal.exempt.title": "Éléments exonérés",
  "legal.exempt.text":
    "Indemnités hors base CNSS, AMO et IR (transport, panier, représentation… dans les limites admises). Le calcul ne plafonne pas ces montants : vérifiez les limites avant la saisie.",
  "legal.exempt.source": "CGI, art. 57 ; plafonds d’exonération admis par l’administration fiscale",

  // --- Temps de travail et rémunération -------------------------------------
  "legal.overtime.title": "Heures supplémentaires",
  "legal.overtime.text":
    "Taux horaire = salaire de base ÷ {workTime.standardMonthlyHours|int} h. Majoration de {overtime.majoration25Bp|pct}, {overtime.majoration50Bp|pct} ou {overtime.majoration100Bp|pct} selon le moment (jour ou nuit, jour ouvrable ou repos hebdomadaire). Saisissez les heures dans la colonne de majoration correspondante (au plus {overtime.maxHours|int} h par colonne et par mois) ; la prime d’ancienneté s’applique aussi aux heures supplémentaires.",
  "legal.overtime.source": "Code du travail (loi n° 65-99), art. 201",

  "legal.seniority.title": "Prime d’ancienneté",
  "legal.seniority.text":
    "{seniority|seniorityTiers}. Le taux s’applique au salaire de base, aux heures supplémentaires et aux rubriques « soumis ancienneté » (primes imposables par défaut ; ni indemnités de frais, ni gratifications liées aux bénéfices, ni pourboires) ; l’ancienneté court de la date d’embauche au mois de paie.",
  "legal.seniority.source": "Code du travail, art. 350 à 353",

  "legal.minimumWage.title": "SMIG et SMAG",
  "legal.minimumWage.text":
    "SMIG (activités non agricoles) : {minimumWage.smigHourlyCentimes|mad} de l’heure, soit {minimumWage.smigMonthlyCentimes|mad} par mois sur {workTime.standardMonthlyHours|int} h. SMAG : {minimumWage.smagDailyCentimes|mad} par jour. Le calcul ne bloque pas un salaire inférieur (temps partiel, prorata).",
  "legal.minimumWage.source": "Décret n° 2.25.983 (Bulletin officiel non vérifié) ; date d’effet du SMAG",

  "legal.leave.title": "Congés payés",
  "legal.leave.text":
    "{leave.daysPerMonth|num} jour ouvrable par mois de service, soit {leave.baseDaysPerYear|num} jours par an, plus {leave.seniorityBonusDays|num} jour par période de {leave.seniorityBonusYears|int} ans d’ancienneté, dans la limite de {leave.maxDaysPerYear|num} jours par an.",
  "legal.leave.source": "Code du travail, art. 231 et 232",

  "legal.workTime.title": "Durée légale du travail",
  "legal.workTime.text":
    "{workTime.legalWeeklyHours|int} h par semaine, soit {workTime.annualHoursNonAgricultural|int} h par an dans les activités non agricoles et {workTime.annualHoursAgricultural|int} h par an dans l’agriculture. La paie compte un mois de {workTime.standardMonthlyHours|int} h et {workTime.standardMonthlyDays|int} jours ouvrables.",
  "legal.workTime.source": "Code du travail, art. 184",

  "legal.attendancePremiums.title": "Majorations du pointage",
  "legal.attendancePremiums.text":
    "Valeurs légales par défaut : {attendancePremiums.dayBp|pct} de jour un jour ouvrable, {attendancePremiums.nightBp|pct} de nuit, {attendancePremiums.restDayBp|pct} le jour du repos hebdomadaire et {attendancePremiums.restNightBp|pct} la nuit de ce jour ({attendanceRulesVersion|plain}). Vos réglages peuvent s’en écarter (convention, accord).",
  "legal.attendancePremiums.source": "Code du travail, art. 201",

  "legal.daysWorked.title": "Jours travaillés",
  "legal.daysWorked.text":
    "Le salaire de base est proratisé sur un mois de {workTime.standardMonthlyDays|int} jours ouvrables ; saisie de zéro à {workTime.maxDaysWorked|int} jours.",
  "legal.daysWorked.source": "Usage de paie marocain",

  "legal.netToGross.title": "Net → brut",
  "legal.netToGross.text":
    "Indiquez le net contractuel : le salaire de base est recherché pour que le net avant avances et autres retenues atteigne ce montant, pour un mois complet ({workTime.standardMonthlyDays|int} jours) sans heures supplémentaires.",
  "legal.netToGross.source": "Méthode de calcul de l’application",

  "legal.minAge.title": "Âge minimum d’embauche",
  "legal.minAge.text": "Le salarié doit avoir au moins {workTime.minWorkingAge|int} ans à la date d’embauche.",
  "legal.minAge.source": "Code du travail, art. 143",

  "legal.severance.title": "Solde de tout compte",
  "legal.severance.text":
    "L’indemnité de licenciement est due après {severance.minMonths|int} mois de service, sauf faute grave : {severance.tiers|severanceTiers}. Les fractions d’année comptent au prorata des mois. Le salaire de référence est la moyenne mensuelle brute des cinquante-deux dernières semaines ; s’ajoutent le préavis non effectué payé, les congés non pris et les autres sommes dues.",
  "legal.severance.source": "Code du travail, art. 52 et 53",

  // --- Identifiants --------------------------------------------------------
  "legal.ice.title": "ICE",
  "legal.ice.text":
    "Identifiant commun de l’entreprise : {ids.iceLength|int} chiffres (entreprise, établissement, clé). La clé de contrôle est vérifiée à l’enregistrement.",
  "legal.ice.source": "ice.gov.ma ; CGI, art. 145 — algorithme de clé empirique, non publié par la DGI",

  "legal.if.title": "Identifiant fiscal (IF)",
  "legal.if.text": "Chiffres uniquement, {ids.ifMaxLength|int} au maximum.",
  "legal.if.source": "DGI — longueur officielle",

  "legal.rc.title": "Registre de commerce (RC)",
  "legal.rc.text": "Le numéro, éventuellement suivi du tribunal ; {ids.rcMaxLength|int} caractères au maximum.",
  "legal.rc.source": "OMPIC / tribunal de commerce — longueur du numéro",

  "legal.taxePro.title": "Taxe professionnelle",
  "legal.taxePro.text": "Numéro de taxe professionnelle (ex-patente) : chiffres uniquement, {ids.taxeProMaxLength|int} au maximum.",
  "legal.taxePro.source": "Fiscalité locale — texte et longueur",

  "legal.cnssAffiliate.title": "N° d’affiliation CNSS",
  "legal.cnssAffiliate.text":
    "Numéro de l’employeur : {ids.cnssAffiliateLength|int} chiffres, repris dans la déclaration e-BDS et le bordereau CNSS.",
  "legal.cnssAffiliate.source": "Format du fichier e-BDS ; spécification CNSS officielle",

  "legal.cnssNumber.title": "N° d’immatriculation CNSS",
  "legal.cnssNumber.text":
    "Numéro du salarié : {ids.cnssNumberLength|int} chiffres, le dernier étant une clé vérifiée à l’enregistrement. Laissez vide pour un nouvel entrant.",
  "legal.cnssNumber.source": "CNSS / Damancom ; algorithme de clé repris de l’implémentation e-BDS",

  "legal.cin.title": "CIN / CNIE",
  "legal.cin.text":
    "Une ou deux lettres suivies de chiffres, sans espace ni tiret (contrôle volontairement souple). Obligatoire : la déclaration e-BDS l’exige.",
  "legal.cin.source": "DGSN — forme exacte de la CNIE et cas des salariés étrangers",

  "legal.rib.title": "RIB",
  "legal.rib.text":
    "{ids.ribLength|int} chiffres : banque, ville, compte et clé. La clé (deux derniers chiffres) est vérifiée : un RIB faux ferait rejeter le virement.",
  "legal.rib.source": "Norme RIB de Bank Al-Maghrib (texte non consulté)",

  "legal.cimrNumber.title": "Matricule CIMR",
  "legal.cimrNumber.text": "Lettres et chiffres, {ids.cimrMaxLength|int} caractères au maximum.",
  "legal.cimrNumber.source": "Format non publié par la CIMR",

  "legal.mutuelleNumber.title": "N° de mutuelle",
  "legal.mutuelleNumber.text":
    "Lettres, chiffres, tirets ou barres, {ids.mutuelleMaxLength|int} caractères au maximum ; propre à chaque assureur.",
  "legal.mutuelleNumber.source": "Format propre à chaque assureur",

  "legal.matricule.title": "Matricule",
  "legal.matricule.text":
    "Identifiant unique du collaborateur (lettres, chiffres, point, tiret, barre, soulignement), compatible Sage 100.",
  "legal.matricule.source": "Règle de l’application",

  // --- Exports -------------------------------------------------------------
  "legal.exportBds.title": "Déclaration CNSS (e-BDS)",
  "legal.exportBds.text":
    "Le fichier pré-établi téléchargé sur Damancom est complété avec les jours et salaires du mois ; la période et l’ordre des immatriculations sont contrôlés, les nouveaux entrants ajoutés.",
  "legal.exportBds.source": "Spécification e-BDS de la CNSS telle qu’implémentée ; spécification officielle",

  "legal.exportSimt.title": "Virement SIMT 500",
  "legal.exportSimt.text":
    "Fichier texte à positions fixes des virements de salaires du système interbancaire marocain ; l’export massif découpe en archives de {exports.simtMaxRows|int} opérations au plus. Chaque RIB est contrôlé avant l’export.",
  "legal.exportSimt.source": "Normes du GSIMT (système interbancaire marocain de télécompensation)",

  "legal.exportIso.title": "Virement ISO 20022",
  "legal.exportIso.text":
    "Ordre de virement XML (pain.001) ; la banque de chaque salarié est identifiée par le code banque de son RIB, contrôlé avant l’export.",
  "legal.exportIso.source": "Norme ISO 20022 (pain.001) ; acceptation par votre banque",

  "legal.exportSage.title": "Écritures Sage 100 Comptabilité i7",
  "legal.exportSage.text":
    "OD de paie équilibrée (plan CGNC) au format paramétrable de Sage 100 Comptabilité i7, champs séparés par « ; ». Chaque ligne (brut, charges, net à payer, CNSS, AMO, CIMR, IR…) porte son compte général et, si besoin, un compte tiers. Longueur des comptes à zéro : comptes exportés tels que saisis ; sinon ils sont complétés par des zéros jusqu’à la longueur choisie.",
  "legal.exportSage.source": "Format paramétrable Sage 100 i7 ; plan comptable CGNC",

  "legal.exportCnssControl.title": "Bordereau CNSS",
  "legal.exportCnssControl.text":
    "Récapitulatif des salaires déclarés et des cotisations CNSS du mois, à rapprocher de l’e-BDS avant le paiement.",
  "legal.exportCnssControl.source": "Règle de l’application",

  // --- Contrôler -----------------------------------------------------------
  "legal.checkDuplicateId.title": "Matricule en double",
  "legal.checkDuplicateId.text": "Un matricule ne peut figurer qu’une fois dans la paie du mois.",
  "legal.checkDuplicateId.source": "Règle de l’application",

  "legal.checkDuplicateRib.title": "RIB partagé",
  "legal.checkDuplicateRib.text": "Deux collaborateurs ne peuvent pas avoir le même RIB : le virement serait versé deux fois sur le même compte.",
  "legal.checkDuplicateRib.source": "Règle de l’application",

  "legal.checkGross.title": "Salaire brut",
  "legal.checkGross.text": "Le brut doit être positif, les éléments exonérés compris entre zéro et le brut, et les retenues ne peuvent pas dépasser le brut.",
  "legal.checkGross.source": "Règle de l’application",

  "legal.checkText.title": "Nom, prénom et textes",
  "legal.checkText.text": "Nom et prénom obligatoires ; {ids.nameMaxLength|int} caractères au maximum, sans caractère de contrôle.",
  "legal.checkText.source": "Règle de l’application",

  "legal.checkHireDate.title": "Date d’embauche",
  "legal.checkHireDate.text": "Format AAAA-MM-JJ, au plus tard dans le mois de paie ; elle fixe l’ancienneté et les droits à congé.",
  "legal.checkHireDate.source": "Règle de l’application",

  "legal.checkItems.title": "Rubriques",
  "legal.checkItems.text": "Chaque rubrique a un libellé, un type (gain ou retenue) et un montant positif. Un gain imposable entre dans les bases CNSS, AMO et IR.",
  "legal.checkItems.source": "Règle de l’application",

  "legal.checkAdvance.title": "Avances et retenues",
  "legal.checkAdvance.text": "Montants jamais négatifs, retenus sur le net du mois après l’IR. La mutuelle salariale est déduite du net imposable.",
  "legal.checkAdvance.source": "Règle de l’application",
} as const;

export type LegalKey = keyof typeof legalFr;
export type LegalMessages = Record<LegalKey, string>;

/** Translations (missing keys fall back to French). */
export const LEGAL_MESSAGES: Partial<Record<Locale, Partial<LegalMessages>>> = { fr: legalFr };

export type SourceStatus = "confirmed" | "toConfirm" | "app";

type RuleDef = {
  status: SourceStatus;
  /** Figures quoted for reference only (not applied by the calculation). */
  referenceOnly?: boolean;
  /** Variant of the text for years where the rule has another shape. */
  textFor?: (year: YearRules) => LegalKey;
};

const RULES = {
  cnss: { status: "toConfirm" },
  amo: { status: "toConfirm" },
  employerCharges: { status: "toConfirm" },
  cimr: { status: "toConfirm" },
  irScale: { status: "toConfirm" },
  professionalExpense: {
    status: "toConfirm",
    textFor: (year) =>
      year.professionalExpense.hasHighIncomeThreshold ? "legal.professionalExpense.text" : "legal.professionalExpense.textFlat",
  },
  family: { status: "confirmed" },
  exempt: { status: "toConfirm" },
  overtime: { status: "confirmed" },
  seniority: { status: "confirmed" },
  minimumWage: { status: "toConfirm", referenceOnly: true },
  leave: { status: "confirmed" },
  workTime: { status: "confirmed" },
  attendancePremiums: { status: "confirmed" },
  daysWorked: { status: "app" },
  netToGross: { status: "app" },
  minAge: { status: "confirmed" },
  severance: { status: "confirmed" },
  ice: { status: "toConfirm" },
  if: { status: "toConfirm" },
  rc: { status: "toConfirm" },
  taxePro: { status: "toConfirm" },
  cnssAffiliate: { status: "toConfirm" },
  cnssNumber: { status: "toConfirm" },
  cin: { status: "toConfirm" },
  rib: { status: "toConfirm" },
  cimrNumber: { status: "toConfirm" },
  mutuelleNumber: { status: "app" },
  matricule: { status: "app" },
  exportBds: { status: "toConfirm" },
  exportSimt: { status: "toConfirm" },
  exportIso: { status: "toConfirm" },
  exportSage: { status: "app" },
  exportCnssControl: { status: "app" },
  checkDuplicateId: { status: "app" },
  checkDuplicateRib: { status: "app" },
  checkGross: { status: "app" },
  checkText: { status: "app" },
  checkHireDate: { status: "app" },
  checkItems: { status: "app" },
  checkAdvance: { status: "app" },
} satisfies Record<string, RuleDef>;

export type RuleId = keyof typeof RULES;
export const RULE_IDS = Object.keys(RULES) as RuleId[];

type Snapshot = typeof ENGINE_RULES;
export type YearRules = Snapshot["byYear"][keyof Snapshot["byYear"]];

/** Rules the engine applies to a payroll year (outside the snapshot range: nearest bound). */
export function yearRules(year: number): YearRules {
  const clamped = Math.min(Math.max(Math.trunc(year) || ENGINE_RULES.lastYear, ENGINE_RULES.firstYear), ENGINE_RULES.lastYear);
  return ENGINE_RULES.byYear[String(clamped) as keyof Snapshot["byYear"]];
}

export function legalMessage(key: LegalKey, locale: Locale = getLocale()): string {
  return LEGAL_MESSAGES[locale]?.[key] ?? legalFr[key];
}

function fill(text: string, params: Record<string, string | number>): string {
  return text.replace(/\{(\w+)\}/g, (match, name: string) => (name in params ? String(params[name]) : match));
}

// --- Formatting ------------------------------------------------------------

function intlTag(locale: Locale) {
  return locale === "ar" ? "ar-MA-u-nu-latn" : locale === "en" ? "en-GB" : "fr-FR";
}

function number(value: number, locale: Locale, maxDigits = 2) {
  return new Intl.NumberFormat(intlTag(locale), { maximumFractionDigits: maxDigits }).format(value);
}

function pct(bp: number, locale: Locale) {
  return `${number(bp / 100, locale)} %`;
}

function mad(centimes: number, locale: Locale) {
  const dirhams = centimes / 100;
  const digits = Number.isInteger(dirhams) ? 0 : 2;
  return `${new Intl.NumberFormat(intlTag(locale), { minimumFractionDigits: digits, maximumFractionDigits: 2 }).format(dirhams)} MAD`;
}

type Bracket = { upToAnnualCentimes: number; rateBp: number };
type Tier = { minYears: number; rateBp: number };
type SeveranceTier = { months: number; hoursPerYear: number };

const FORMATS: Record<string, (value: unknown, locale: Locale) => string> = {
  pct: (v, l) => pct(Number(v), l),
  mad: (v, l) => mad(Number(v), l),
  int: (v, l) => number(Number(v), l, 0),
  num: (v, l) => number(Number(v), l),
  tenths: (v, l) => number(Number(v) / 10, l, 1),
  plain: (v) => String(v),
  irBrackets: (v, l) =>
    (v as readonly Bracket[])
      .map((b) =>
        b.upToAnnualCentimes
          ? fill(legalMessage("legal.fmt.bracket", l), { rate: pct(b.rateBp, l), upTo: mad(b.upToAnnualCentimes, l) })
          : fill(legalMessage("legal.fmt.bracketLast", l), { rate: pct(b.rateBp, l) }),
      )
      .join(legalMessage("legal.fmt.listSeparator", l)),
  seniorityTiers: (v, l) =>
    (v as readonly Tier[])
      .map((t) => fill(legalMessage("legal.fmt.seniorityTier", l), { rate: pct(t.rateBp, l), years: number(t.minYears, l, 0) }))
      .join(legalMessage("legal.fmt.listSeparator", l)),
  severanceTiers: (v, l) => {
    let monthsBefore = 0;
    return (v as readonly SeveranceTier[])
      .map((t) => {
        const from = monthsBefore / 12 + 1;
        monthsBefore += t.months;
        return t.months
          ? fill(legalMessage("legal.fmt.severanceTier", l), { hours: number(t.hoursPerYear, l, 0), from: number(from, l, 0), to: number(monthsBefore / 12, l, 0) })
          : fill(legalMessage("legal.fmt.severanceTierLast", l), { hours: number(t.hoursPerYear, l, 0), from: number(from - 1, l, 0) });
      })
      .join(legalMessage("legal.fmt.listSeparator", l));
  },
};

/** Value at a dotted path; "year.*" reads the rules of `year`. */
export function engineValue(path: string, year: number): unknown {
  const [head, ...rest] = path.split(".");
  let node: unknown = head === "year" ? yearRules(year) : (ENGINE_RULES as Record<string, unknown>)[head];
  for (const part of rest) {
    if (node === null || typeof node !== "object") return undefined;
    node = (node as Record<string, unknown>)[part];
  }
  return node;
}

const PLACEHOLDER = /\{([\w.]+)(?:\|(\w+))?\}/g;

/** Every {path|format} placeholder of a text. */
export function placeholders(text: string): { path: string; format: string }[] {
  return [...text.matchAll(PLACEHOLDER)].map((m) => ({ path: m[1], format: m[2] ?? "plain" }));
}

export function formatsKnown(format: string) {
  return format in FORMATS;
}

/** Replaces the placeholders with engine values. */
export function renderLegalText(text: string, year: number, locale: Locale = getLocale()): string {
  return text.replace(PLACEHOLDER, (match, path: string, format = "plain") => {
    if (path === "year") return String(Math.min(Math.max(year, ENGINE_RULES.firstYear), 9999));
    const value = engineValue(path, year);
    const formatter = FORMATS[format];
    return value === undefined || !formatter ? match : formatter(value, locale);
  });
}

export type LegalContent = {
  id: RuleId;
  title: string;
  text: string;
  source: string;
  status: SourceStatus;
  referenceOnly: boolean;
  footer: string;
};

function appliesEngineValues(id: RuleId, year: number): boolean {
  const def: RuleDef = RULES[id];
  if (def.referenceOnly) return false;
  return placeholders(legalFr[ruleTextKey(id, year)]).some(({ path }) => path !== "year" && !/^(ids|exports)\./.test(path));
}

export function ruleTextKey(id: RuleId, year: number): LegalKey {
  const def: RuleDef = RULES[id];
  return def.textFor?.(yearRules(year)) ?? (`legal.${id}.text` as LegalKey);
}

/** Title, text with the engine values, source and status of a rule. */
export function legalContent(id: RuleId, year: number, locale: Locale = getLocale()): LegalContent {
  const def: RuleDef = RULES[id];
  return {
    id,
    title: legalMessage(`legal.${id}.title` as LegalKey, locale),
    text: renderLegalText(legalMessage(ruleTextKey(id, year), locale), year, locale),
    source: renderLegalText(legalMessage(`legal.${id}.source` as LegalKey, locale), year, locale),
    status: def.status,
    referenceOnly: Boolean(def.referenceOnly),
    // « Valeurs appliquées » only where the text quotes values the calculation applies.
    footer: appliesEngineValues(id, year)
      ? fill(legalMessage("legal.ui.applied", locale), {
          version: ENGINE_RULES.rulesVersion,
          year: Math.min(Math.max(year, ENGINE_RULES.firstYear), 9999),
        })
      : "",
  };
}

/** Rule explaining a « Contrôler » / validation issue, from its field and message. */
export function ruleForIssue(field: string, message = ""): RuleId | null {
  const base = field.replace(/\[\d+\]$/, "");
  if (base === "id") return /plusieurs fois/i.test(message) ? "checkDuplicateId" : "matricule";
  if (base === "rib") return /aussi utilisé/i.test(message) ? "checkDuplicateRib" : "rib";
  const map: Record<string, RuleId> = {
    cin: "cin",
    cnss: "cnssNumber",
    daysWorked: "daysWorked",
    dependants: "family",
    childrenCount: "family",
    grossCentimes: "checkGross",
    baseSalaryCentimes: "checkGross",
    exemptCentimes: "exempt",
    advanceCentimes: "checkAdvance",
    mutuelle: "checkAdvance",
    hireDate: "checkHireDate",
    birthDate: "minAge",
    cimrRateBp: "cimr",
    cimrNumber: "cimrNumber",
    mutuelleNumber: "mutuelleNumber",
    overtimeHours25: "overtime",
    overtimeHours50: "overtime",
    overtimeHours100: "overtime",
    items: "checkItems",
    targetNetCentimes: "netToGross",
    hourlyRateCentimes: "minimumWage",
    hoursWorked: "overtime",
    firstName: "checkText",
    lastName: "checkText",
    jobTitle: "checkText",
    department: "checkText",
    bankName: "checkText",
    address: "checkText",
  };
  return map[base] ?? null;
}

/** Rule of an export format of the Exports page (null: no legal format). */
export function ruleForExportFormat(format: string): RuleId | null {
  const map: Record<string, RuleId> = {
    simt500: "exportSimt",
    iso20022: "exportIso",
    "cnss-control": "exportCnssControl",
    sage100: "exportSage",
  };
  return map[format] ?? null;
}

// --- Active payroll year ----------------------------------------------------

let activeYear = new Date().getFullYear();
const listeners = new Set<() => void>();

/** Year of the selected payroll period ("AAAA-MM"); tooltips quote its rules. */
export function setLegalPeriod(period: string) {
  const year = Number(period.slice(0, 4));
  const next = Number.isInteger(year) && year > 1900 ? year : new Date().getFullYear();
  if (next === activeYear) return;
  activeYear = next;
  listeners.forEach((listener) => listener());
}

export function getLegalYear() {
  return activeYear;
}

export function onLegalYearChange(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Basis points → "4,48 %" in the interface language (for labels quoting a rate). */
export function formatRate(bp: number, locale: Locale = getLocale()): string {
  return pct(bp, locale);
}
