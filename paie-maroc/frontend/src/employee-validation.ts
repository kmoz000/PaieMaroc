import { checkCIMR, checkCNSSNumber, checkEmail, checkMutuelle, checkPhone, checkRIB, checkText, cnssCheckDigit, maLimits } from "./ma-validation";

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
  overtimeHours25?: number;
  overtimeHours50?: number;
  overtimeHours100?: number;
  items?: PayItem[];
  mutuelleEmployeeCentimes?: number;
  mutuelleEmployerCentimes?: number;
};

export type PayItem = {
  code: string;
  label: string;
  kind: "gain" | "deduction";
  amountCentimes: number;
  taxable: boolean;
};

/** Itemized employees have gross pay built from base salary / target net and rubrics. */
export const isItemized = (employee: Employee) =>
  (employee.baseSalaryCentimes ?? 0) > 0 || (employee.targetNetCentimes ?? 0) > 0;

export type EmployeeIssue = {
  field: keyof Employee;
  message: string;
};

export const employeePatterns = {
  id: "[A-Za-z0-9][A-Za-z0-9._/-]{0,31}",
  cin: "[A-Z]{1,2}[0-9]{3,8}",
  cnss: "(?:[0-9]{9})?",
  rib: "[0-9]{24}",
} as const;

/**
 * CNSS key (last digit) of a 9-digit immatriculation number: weights 1, 2, 1, 2…
 * on the first eight digits, key = (10 − sum mod 10) mod 10 — the rule the e-BDS
 * generator applies. 999999999 (main-d'œuvre occasionnelle) is accepted.
 */
export function validCnssKey(cnss: string): boolean {
  if (!/^[0-9]{9}$/.test(cnss)) return false;
  return cnss === "999999999" || cnssCheckDigit(cnss);
}

export function validateEmployee(employee: Employee): EmployeeIssue[] {
  const issues: EmployeeIssue[] = [];
  const add = (field: keyof Employee, message: string) =>
    issues.push({ field, message });
  const digits = (value: string) => value.replace(/[^0-9]/g, "");

  if (!new RegExp(`^${employeePatterns.id}$`).test(employee.id.trim()))
    add(
      "id",
      "Utilisez 1 à 32 caractères : lettres, chiffres, point, tiret, barre ou soulignement.",
    );
  if (!employee.firstName.trim())
    add("firstName", "Le prénom est obligatoire.");
  if (!employee.lastName.trim()) add("lastName", "Le nom est obligatoire.");
  if (
    !new RegExp(`^${employeePatterns.cin}$`).test(
      employee.cin.replaceAll(" ", ""),
    )
  )
    add("cin", "Le CIN doit contenir 1 à 2 lettres puis 3 à 8 chiffres.");
  const cnss = checkCNSSNumber(employee.cnss);
  if (cnss.error) add("cnss", cnss.error);
  const rib = checkRIB(employee.rib);
  if (digits(employee.rib).length !== 24)
    add("rib", "Le RIB marocain doit contenir exactement 24 chiffres.");
  else if (rib.error) add("rib", rib.error);
  if (employee.daysWorked < 0 || employee.daysWorked > 30)
    add(
      "daysWorked",
      "Les jours travaillés doivent être compris entre 0 et 30.",
    );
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
    if (error) add(field, error);
  }
  for (const field of ["firstName", "lastName", "jobTitle"] as const) {
    const error = checkText(employee[field] ?? "", maLimits.name).error;
    if (error && !issues.some((issue) => issue.field === field)) add(field, error);
  }
  const children = employee.childrenCount ?? 0;
  if (!Number.isInteger(children) || children < 0 || children > 20)
    add("childrenCount", "Le nombre d’enfants doit être compris entre 0 et 20.");
  if (
    employee.birthDate &&
    /^\d{4}-\d{2}-\d{2}$/.test(employee.birthDate.trim()) &&
    employee.hireDate &&
    /^\d{4}-\d{2}-\d{2}$/.test(employee.hireDate.trim()) &&
    seniorityYears(employee.birthDate.trim(), employee.hireDate.trim()) < maLimits.minWorkingAge
  )
    add("birthDate", "Le salarié doit avoir au moins 15 ans à l'embauche (Code du travail, art. 143).");
  return issues;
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

export function seniorityRatePercent(years: number): number {
  if (years >= 25) return 25;
  if (years >= 20) return 20;
  if (years >= 12) return 15;
  if (years >= 5) return 10;
  if (years >= 2) return 5;
  return 0;
}

export function annualLeaveEntitlement(years: number): number {
  if (years < 0) years = 0;
  return Math.min(30, 18 + Math.floor(years / 5) * 1.5);
}

export function nextEmployeeID(employees: Employee[]): string {
  const identifiers = new Set(employees.map((employee) => employee.id));
  let sequence = 1;
  while (identifiers.has(`EMP-${String(sequence).padStart(4, "0")}`))
    sequence++;
  return `EMP-${String(sequence).padStart(4, "0")}`;
}
