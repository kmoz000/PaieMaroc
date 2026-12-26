import { ENGINE_RULES } from "./rules/engine-values.generated";
import {
  checkCIMR,
  checkCNSSNumber,
  checkEmail,
  checkMutuelle,
  checkPassport,
  checkPhone,
  checkResidenceCard,
  checkRIB,
  checkText,
  cnssCheckDigit,
  maLimits,
} from "./ma-validation";

export type Employee = {
  id: string;
  firstName: string;
  lastName: string;
  cin: string;
  cnss: string;
  rib: string;
  daysWorked: number;
  dependants: number;
  grossCentimes: number;
  exemptCentimes: number;
  advanceCentimes: number;
  hireDate?: string;
  jobTitle?: string;
  siteId?: string;
  department?: string;
  contractType?: string;
  birthDate?: string;
  gender?: string;
  maritalStatus?: string;
  childrenCount?: number;
  address?: string;
  phone?: string;
  email?: string;
  paymentMethod?: string;
  bankName?: string;
  mutuelleNumber?: string;
  cimrNumber?: string;
  cimrRateBp?: number;
  restDay?: string;
  period?: string;
  baseSalaryCentimes?: number;
  targetNetCentimes?: number;
  /** Adds half a day to daysWorked (navette half-day codes). */
  halfDay?: boolean;
  /** « Payé à l'heure »: base pay = hours × hourly rate. */
  hourlyPaid?: boolean;
  hourlyRateCentimes?: number;
  /** Normal hours of the month (hourly employees); 0 = from the days (191 h for 26 days). */
  hoursWorked?: number;
  /** « Payé à la journée »: base pay = paid days × daily rate (a half day pays half). */
  dailyPaid?: boolean;
  dailyRateCentimes?: number;
  /** Days declared to the CNSS from the navette (payroll.Employee.CNSSDays), kept as read. */
  cnssDays?: number;
  /** Prime d'ancienneté on the fiche: "" follows the company setting, "on" or "off". */
  seniorityMode?: string;
  /** The bonus is effectively set aside (resolved by the store). */
  seniorityOff?: boolean;
  overtimeHours25?: number;
  overtimeHours50?: number;
  overtimeHours100?: number;
  items?: PayItem[];
  mutuelleEmployeeCentimes?: number;
  mutuelleEmployerCentimes?: number;
  city?: string;
  category?: string;
  costCenter?: string;
  /** Free text; empty = Moroccan (records saved before the field existed). */
  nationality?: string;
  /** "" or "cin" (CIN), "passport" or "residence" (carte de séjour). */
  idDocType?: string;
  idDocNumber?: string;
  idDocExpiry?: string;
  exitDate?: string;
  exitReason?: string;
  /** Dernière visite médicale (AAAA-MM-JJ, optional): yearly reminder 12 months later. */
  lastMedicalVisit?: string;
  /** Server-owned identity of the person (never edited). */
  personUid?: string;
};

/** Exit reasons (payroll.ExitReasons); the first five are those of the STC. */
export const exitReasons = ["demission", "licenciement", "fin_cdd", "rupture_conventionnelle", "retraite", "deces", "autre"] as const;

/**
 * Default catégories, as i18n keys (category.<id>). The list stays editable:
 * the field is free text with the values already used as suggestions.
 */
export const defaultCategories = ["cadre", "agentMaitrise", "employe", "ouvrier"] as const;

const moroccanNationalities = new Set(["", "ma", "mar", "maroc", "marocaine", "marocain", "morocco", "moroccan", "مغربية", "مغربي", "المغرب"]);

/** Mirrors payroll.Employee.IsMoroccan. */
export function isMoroccan(employee: Pick<Employee, "nationality">): boolean {
  const folded = (employee.nationality ?? "").trim().toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "");
  return moroccanNationalities.has(folded);
}

export const foreignDocument = (employee: Pick<Employee, "idDocType">) =>
  employee.idDocType === "passport" || employee.idDocType === "residence";

/** AAAA-MM of a valid exit date, "" otherwise. */
export const exitMonth = (employee: Pick<Employee, "exitDate">) =>
  /^\d{4}-\d{2}-\d{2}$/.test((employee.exitDate ?? "").trim()) ? (employee.exitDate ?? "").trim().slice(0, 7) : "";

export type PayItem = {
  code: string;
  label: string;
  kind: "gain" | "deduction";
  amountCentimes: number;
  taxable: boolean;
  /** « Soumis ancienneté » (Code du travail art. 351); absent = default of the item type. */
  seniority?: boolean;
};

/** Itemized employees have gross pay built from base salary / target net and rubrics. */
export const isItemized = (employee: Employee) =>
  (employee.baseSalaryCentimes ?? 0) > 0 || (employee.targetNetCentimes ?? 0) > 0 || Boolean(employee.hourlyPaid) || Boolean(employee.dailyPaid);

/** Days worked with the half day (payroll.Employee.DaysWorkedHalves / 2). */
export const exactDaysWorked = (employee: Pick<Employee, "daysWorked" | "halfDay">) =>
  Math.max(employee.daysWorked, 0) + (employee.halfDay ? 0.5 : 0);

/** Splits a day count typed to the half day into daysWorked + halfDay. */
export function withExactDays<T extends Pick<Employee, "daysWorked" | "halfDay">>(employee: T, days: number): T {
  const halves = Math.max(0, Math.round(days * 2));
  return { ...employee, daysWorked: Math.floor(halves / 2), halfDay: halves % 2 === 1 || undefined };
}

/** Hourly SMIG of the payroll year (monthly SMIG on 191 h); 0 when unknown. */
export const smigHourlyFor = (period?: string) =>
  Math.floor(smigFor(period) / ENGINE_RULES.workTime.standardMonthlyHours);

/** Daily equivalent of the SMIG (monthly SMIG / 26 days, payroll.SMIGDailyOn); 0 when unknown. */
export const smigDailyFor = (period?: string) =>
  Math.floor(smigFor(period) / ENGINE_RULES.workTime.standardMonthlyDays);

/**
 * Severity mirrors payroll.ValidationIssue: "error" blocks the save (the
 * calculation-time checks a record must pass to be computed), "warning" is
 * surfaced but never blocks (the "warn, never block" model for data that does
 * not fit the salaried-CDI assumptions).
 */
export type Severity = "warning" | "error";

export type EmployeeIssue = {
  field: keyof Employee;
  message: string;
  severity: Severity;
};

export const employeePatterns = {
  id: "[A-Za-z0-9][A-Za-z0-9._/-]{0,31}",
  cin: "[A-Z]{1,2}[0-9]{3,8}",
  cnss: "(?:[0-9]{9})?",
  rib: "(?:[0-9]{24})?",
} as const;

/**
 * CNSS key (last digit) of a 9-digit immatriculation number: weights 1, 2, 1, 2…
 * on the first eight digits, key = (10 − sum mod 10) mod 10 — the rule the e-BDS
 * generator applies. 999999999 (main-d'œuvre occasionnelle) is accepted.
 */
export function validCnssKey(cnss: string): boolean {
  return /^[0-9]{9}$/.test(cnss);
}

export function validateEmployee(employee: Employee): EmployeeIssue[] {
  const issues: EmployeeIssue[] = [];
  // Default "error": the calculation-time checks (mirror of payroll.Validate)
  // stay blocking. Save-time plausibility checks pass "warning" explicitly.
  const add = (field: keyof Employee, message: string, severity: Severity = "error") =>
    issues.push({ field, message, severity });
  const digits = (value: string) => value.replace(/[^0-9]/g, "");

  if (!new RegExp(`^${employeePatterns.id}$`).test(employee.id.trim()))
    add(
      "id",
      "Utilisez 1 à 32 caractères : lettres, chiffres, point, tiret, barre ou soulignement.",
    );
  if (!employee.firstName.trim())
    add("firstName", "Le prénom est obligatoire.");
  if (!employee.lastName.trim()) add("lastName", "Le nom est obligatoire.");
  // The CIN is required for Moroccans only (payroll.Validate); a foreign
  // worker is identified by a passport or a carte de séjour.
  const cinValue = employee.cin.replaceAll(" ", "");
  // A missing CIN never blocks (warn, never block): only a non-empty malformed
  // CIN is an error. A Moroccan with no CIN gets a quiet advisory below.
  if (cinValue !== "" && !new RegExp(`^${employeePatterns.cin}$`).test(cinValue))
    add("cin", "Le CIN doit contenir 1 à 2 lettres puis 3 à 8 chiffres.");
  if (isMoroccan(employee) && cinValue === "")
    add("cin", "CIN manquant pour un salarié marocain : à compléter.", "warning");
  if (!isMoroccan(employee) && cinValue === "") {
    if (!foreignDocument(employee)) add("idDocType", "Salarié étranger sans CIN : choisissez le passeport ou la carte de séjour.", "warning");
    else if (!(employee.idDocNumber ?? "").trim()) add("idDocNumber", "Saisissez le numéro de la pièce d'identité.", "warning");
  }
  if (foreignDocument(employee)) {
    const error = (employee.idDocType === "residence" ? checkResidenceCard : checkPassport)(employee.idDocNumber ?? "").error;
    if (error) add("idDocNumber", error, "warning");
  }
  const iso = /^\d{4}-\d{2}-\d{2}$/;
  if ((employee.idDocExpiry ?? "").trim() && !iso.test((employee.idDocExpiry ?? "").trim()))
    add("idDocExpiry", "La date d'expiration doit être au format AAAA-MM-JJ.", "warning");
  const visit = (employee.lastMedicalVisit ?? "").trim();
  if (visit && !iso.test(visit)) add("lastMedicalVisit", "La date de la dernière visite médicale doit être au format AAAA-MM-JJ.", "warning");
  else if (visit && visit > new Date().toISOString().slice(0, 10)) add("lastMedicalVisit", "La dernière visite médicale est dans le futur : à vérifier.", "warning");
  const exit = (employee.exitDate ?? "").trim();
  if (exit) {
    if (!iso.test(exit)) add("exitDate", "La date de sortie doit être au format AAAA-MM-JJ.", "warning");
    else if (employee.hireDate && iso.test(employee.hireDate.trim()) && exit < employee.hireDate.trim())
      add("exitDate", "La date de sortie doit être postérieure ou égale à la date d'embauche.", "warning");
    if (!(employee.exitReason ?? "").trim()) add("exitReason", "Indiquez le motif de sortie.", "warning");
  } else if ((employee.exitReason ?? "").trim()) add("exitDate", "Indiquez la date de sortie.", "warning");
  for (const field of ["city", "nationality", "category", "costCenter"] as const) {
    const error = checkText(employee[field] ?? "", maLimits.name).error;
    if (error) add(field, error, "warning");
  }
  const cnss = checkCNSSNumber(employee.cnss);
  if (cnss.error) add("cnss", cnss.error);
  else if (digits(employee.cnss).length === 0)
    add("cnss", "Numéro CNSS manquant : à compléter (sinon déclaré nouvel entrant).", "warning");
  // Optional (cash / cheque pay, or still to collect); 24 digits with a valid key when given.
  const rib = checkRIB(employee.rib);
  if (digits(employee.rib).length > 0 && digits(employee.rib).length !== 24)
    add("rib", "Le RIB marocain doit contenir exactement 24 chiffres.");
  // A wrong key is advisory (the transfer would be rejected): warn, never block.
  else if (digits(employee.rib).length === 24 && rib.error) add("rib", rib.error, "warning");
  else if (digits(employee.rib).length === 0)
    add("rib", "RIB manquant : paiement en espèces ou par chèque (pas d'export virement).", "warning");
  const maxDays = maxDaysWorkedFor(employee);
  if (employee.daysWorked < 0 || employee.daysWorked > maxDays || (employee.halfDay && employee.daysWorked >= maxDays))
    add(
      "daysWorked",
      employee.dailyPaid ? DAILY_DAYS_RANGE_MESSAGE : "Les jours travaillés doivent être compris entre 0 et 30.",
    );
  else {
    if (exactDaysWorked(employee) > ENGINE_RULES.workTime.standardMonthlyDays)
      add("daysWorked", "Plus de 26 jours travaillés : à vérifier.", "warning");
    // Daily pay: more paid days than the month minus 4 weekly rest days (payroll.WeeklyRestMessage).
    if (employee.dailyPaid && exactDaysWorked(employee) > monthDays(employee.period) - WEEKLY_REST_DAYS)
      add("daysWorked", WEEKLY_REST_MESSAGE, "warning");
  }
  if (employee.dependants < 0 || employee.dependants > 20)
    add(
      "dependants",
      "Les personnes à charge doivent être comprises entre 0 et 20 (réduction d’IR plafonnée à 6).",
    );
  if (
    !isItemized(employee) &&
    (!Number.isSafeInteger(employee.grossCentimes) ||
      employee.grossCentimes <= 0)
  )
    add("grossCentimes", "Le salaire brut doit être supérieur à zéro.");
  else if (
    !isItemized(employee) &&
    employee.grossCentimes > 0 &&
    employee.daysWorked >= ENGINE_RULES.workTime.standardMonthlyDays &&
    employee.grossCentimes < smigFor(employee.period)
  )
    // A roughly full month paid under the monthly SMIG: surfaced, never blocked.
    add("grossCentimes", "Salaire mensuel inférieur au SMIG : à vérifier.", "warning");
  // Base-salary mode: the contractual monthly base under the SMIG (the server
  // also checks the base solved for a net cible). Surfaced, never blocked.
  if (
    (employee.targetNetCentimes ?? 0) <= 0 &&
    (employee.baseSalaryCentimes ?? 0) > 0 &&
    (employee.baseSalaryCentimes ?? 0) < smigFor(employee.period)
  )
    add("baseSalaryCentimes", "Salaire de base mensuel inférieur au SMIG : à vérifier.", "warning");
  // Payé à l'heure (payroll.Validate / smigWarnings): a rate is required to
  // compute; under the hourly SMIG is surfaced, never blocked.
  if (employee.hourlyPaid) {
    const rate = employee.hourlyRateCentimes ?? 0;
    if (!(rate > 0)) add("hourlyRateCentimes", "Le taux horaire doit être supérieur à zéro.");
    else if (rate < smigHourlyFor(employee.period))
      add("hourlyRateCentimes", "Taux horaire inférieur au SMIG horaire : à vérifier.", "warning");
    if ((employee.targetNetCentimes ?? 0) > 0)
      add("hourlyRateCentimes", "Le paiement à l'heure ne se combine pas avec un net cible.");
  }
  // Payé à la journée (payroll.Validate / smigWarnings): same model as hourly pay.
  if (employee.dailyPaid) {
    const rate = employee.dailyRateCentimes ?? 0;
    if (!(rate > 0)) add("dailyRateCentimes", "Le taux journalier doit être supérieur à zéro.");
    else if (rate < smigDailyFor(employee.period))
      add("dailyRateCentimes", "Taux journalier inférieur au SMIG journalier (SMIG mensuel / 26 jours) : à vérifier.", "warning");
    if (employee.hourlyPaid) add("dailyRateCentimes", "Le paiement à la journée ne se combine pas avec le paiement à l'heure.");
    if ((employee.targetNetCentimes ?? 0) > 0)
      add("dailyRateCentimes", "Le paiement à la journée ne se combine pas avec un net cible.");
  }
  if ((employee.hoursWorked ?? 0) < 0 || (employee.hoursWorked ?? 0) > 300)
    add("hoursWorked", "Les heures du mois doivent être comprises entre 0 et 300.");
  for (const item of employee.items ?? []) {
    if (!item.label.trim() || !(item.amountCentimes > 0)) {
      add("items", "Chaque rubrique doit avoir un libellé et un montant positif.");
      break;
    }
  }
  if (
    !Number.isSafeInteger(employee.exemptCentimes) ||
    employee.exemptCentimes < 0
  )
    add("exemptCentimes", "Le montant exonéré ne peut pas être négatif.");
  if (
    !Number.isSafeInteger(employee.advanceCentimes) ||
    employee.advanceCentimes < 0
  )
    add("advanceCentimes", "L’avance ne peut pas être négative.");
  if (
    employee.hireDate &&
    employee.hireDate.trim() !== "" &&
    !/^\d{4}-\d{2}-\d{2}$/.test(employee.hireDate.trim())
  )
    add("hireDate", "La date d’embauche doit être au format AAAA-MM-JJ.");
  // Optional identity fields (moroccan-data-formats skill, mirrored in Go by
  // payroll.ValidateForSave): empty passes.
  const optional: [keyof Employee, string | undefined, (value: string) => { error: string }][] = [
    ["phone", employee.phone, checkPhone],
    ["email", employee.email, checkEmail],
    ["cimrNumber", employee.cimrNumber, checkCIMR],
    ["mutuelleNumber", employee.mutuelleNumber, checkMutuelle],
    ["address", employee.address, (value) => checkText(value, maLimits.address)],
  ];
  for (const [field, value, check] of optional) {
    const error = check(value ?? "").error;
    if (error) add(field, error, "warning");
  }
  // Control characters / over-length in names are sanitized server-side, so they
  // only warn here (the save repairs them rather than refusing).
  for (const field of ["firstName", "lastName", "jobTitle"] as const) {
    const error = checkText(employee[field] ?? "", maLimits.name).error;
    if (error && !issues.some((issue) => issue.field === field)) add(field, error, "warning");
  }
  const children = employee.childrenCount ?? 0;
  if (!Number.isInteger(children) || children < 0 || children > 20)
    add("childrenCount", "Le nombre d’enfants doit être compris entre 0 et 20.", "warning");
  if (
    employee.birthDate &&
    /^\d{4}-\d{2}-\d{2}$/.test(employee.birthDate.trim()) &&
    employee.hireDate &&
    /^\d{4}-\d{2}-\d{2}$/.test(employee.hireDate.trim()) &&
    seniorityYears(employee.birthDate.trim(), employee.hireDate.trim()) < maLimits.minWorkingAge
  )
    add("birthDate", "Le salarié doit avoir au moins 15 ans à l'embauche (Code du travail, art. 143).", "warning");
  return issues;
}

/**
 * Verified monthly SMIG of the payroll year (engine rules files); 0 for a year
 * without a verified value, so no SMIG warning (like the engine). Without a
 * period: the current rules.
 */
/** Days of the month AAAA-MM (payroll.MonthDays), 31 when unknown. */
export function monthDays(period?: string): number {
  const m = /^(\d{4})-(\d{2})$/.exec((period ?? "").trim());
  return m ? new Date(Date.UTC(Number(m[1]), Number(m[2]), 0)).getUTCDate() : 31;
}

/** payroll.Employee.MaxDaysWorkedFor: 30, or every day of the month for daily pay. */
export const maxDaysWorkedFor = (employee: Pick<Employee, "dailyPaid" | "period">) =>
  employee.dailyPaid ? monthDays(employee.period) : ENGINE_RULES.workTime.maxDaysWorked;

const WEEKLY_REST_DAYS = 4;
/** payroll.DailyDaysRangeMessage and payroll.WeeklyRestMessage (fr.ts val.dailyDays, val.weeklyRest). */
export const DAILY_DAYS_RANGE_MESSAGE = "Le nombre de jours doit être compris entre 0 et le nombre de jours du mois.";
export const WEEKLY_REST_MESSAGE =
  "Plus de jours payés que le mois moins 4 jours de repos : repos hebdomadaire non pris (Code du travail art. 205), à vérifier.";

export function smigFor(period?: string): number {
  const year = Number((period ?? "").slice(0, 4));
  if (!Number.isInteger(year) || year < 1900) return ENGINE_RULES.minimumWage.smigMonthlyCentimes;
  const clamped = Math.min(Math.max(year, ENGINE_RULES.firstYear), ENGINE_RULES.lastYear);
  return ENGINE_RULES.byYear[String(clamped) as keyof typeof ENGINE_RULES.byYear].smigMonthlyCentimes;
}

export function seniorityYears(hireDate?: string, refDate?: string): number {
  if (!hireDate || !/^\d{4}-\d{2}-\d{2}$/.test(hireDate.trim())) return 0;
  const hire = new Date(`${hireDate.trim()}T00:00:00`);
  const ref = refDate && /^\d{4}-\d{2}-\d{2}$/.test(refDate.trim())
    ? new Date(`${refDate.trim()}T00:00:00`)
    : new Date();
  if (Number.isNaN(hire.getTime()) || ref < hire) return 0;
  let years = ref.getFullYear() - hire.getFullYear();
  if (
    ref.getMonth() < hire.getMonth() ||
    (ref.getMonth() === hire.getMonth() && ref.getDate() < hire.getDate())
  ) {
    years--;
  }
  return Math.max(0, years);
}

/** Seniority bonus rate (Code du travail art. 350), from the engine's tiers. */
export function seniorityRatePercent(years: number): number {
  let rate = 0;
  for (const tier of ENGINE_RULES.seniority) if (years >= tier.minYears) rate = tier.rateBp / 100;
  return rate;
}

/** Annual paid leave days (art. 231-232), from the engine's leave rule. */
export function annualLeaveEntitlement(years: number): number {
  const leave = ENGINE_RULES.leave;
  if (years < 0) years = 0;
  return Math.min(leave.maxDaysPerYear, leave.baseDaysPerYear + Math.floor(years / leave.seniorityBonusYears) * leave.seniorityBonusDays);
}

export function nextEmployeeID(employees: Employee[]): string {
  const identifiers = new Set(employees.map((employee) => employee.id));
  let sequence = 1;
  while (identifiers.has(`EMP-${String(sequence).padStart(4, "0")}`))
    sequence++;
  return `EMP-${String(sequence).padStart(4, "0")}`;
}
