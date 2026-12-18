/**
 * Incremental update of the month's roster and payroll after one edit.
 *
 * Saving one collaborateur used to re-page the whole roster (200 per page),
 * send every employee back across the Wails bridge to CalculatePayroll and
 * replace the whole batch. Here only the edited row is fetched and calculated;
 * the totals are summed again from the rows, exactly as the engine does
 * (payroll.CalculateBatch). Whenever the result could differ from a full
 * recalculation (the previous calculation failed, a RIB shared with another
 * collaborateur, the row not found, a calculation error) the functions return
 * null and the caller falls back to the full reload, which also reports the
 * error exactly as before.
 */

type PageLike<T> = { items?: T[] | null; nextCursor?: string | null };

export type EmployeeLike = { id: string; rib?: string; grossCentimes: number };

export type RowLike<E extends EmployeeLike> = {
  employee: E;
  employeeCnss: number;
  employeeAmo: number;
  employeeCimr?: number;
  incomeTax: number;
  netPay: number;
  employerCost: number;
};

export type BatchLike<E extends EmployeeLike, R extends RowLike<E>> = {
  rows: R[];
  grossTotalCentimes: number;
  netTotalCentimes: number;
  employeeSocialTotal: number;
  incomeTaxTotal: number;
  employerChargesTotal: number;
  employerCostCentimes: number;
  rulesVersion: string;
};

// Same normalisation as payroll.compactDigits (Go): trim, then drop spaces, dashes and dots.
const compactDigits = (value = "") => value.trim().replace(/[ .-]/g, "");

/**
 * One employee by matricule, through the paginated list filtered on its
 * prefix (a few rows, never the whole roster). null when not found.
 */
export async function fetchEmployeeById<E extends EmployeeLike>(
  fetchPage: (cursor: string, prefix: string, limit: number) => Promise<PageLike<E>>,
  id: string,
  maxPages = 5,
): Promise<E | null> {
  let cursor = "";
  for (let i = 0; i < maxPages; i++) {
    const page = await fetchPage(cursor, id, 50);
    const found = (page.items ?? []).find((item) => item.id === id);
    if (found) return found;
    if (!page.nextCursor || page.nextCursor === cursor) return null;
    cursor = page.nextCursor;
  }
  return null;
}

/** Control totals of the rows, the same sums as payroll.CalculateBatch. */
export function sumBatch<E extends EmployeeLike, R extends RowLike<E>, B extends BatchLike<E, R>>(
  base: B,
  rows: R[],
  rulesVersion = base.rulesVersion,
): B {
  let gross = 0,
    net = 0,
    social = 0,
    tax = 0,
    charges = 0,
    cost = 0;
  for (const row of rows) {
    const mutuelle = (row as { mutuelleEmployee?: number }).mutuelleEmployee ?? 0;
    gross += row.employee.grossCentimes;
    net += row.netPay;
    social += row.employeeCnss + row.employeeAmo + (row.employeeCimr ?? 0) + mutuelle;
    tax += row.incomeTax;
    charges += row.employerCost - row.employee.grossCentimes;
    cost += row.employerCost;
  }
  return {
    ...base,
    rows,
    grossTotalCentimes: gross,
    netTotalCentimes: net,
    employeeSocialTotal: social,
    incomeTaxTotal: tax,
    employerChargesTotal: charges,
    employerCostCentimes: cost,
    rulesVersion,
  };
}

/** True when the batch holds exactly one calculated row per employee, in order. */
function rowsMatch<E extends EmployeeLike>(employees: E[], rows: RowLike<E>[]) {
  if (employees.length !== rows.length) return false;
  for (let i = 0; i < employees.length; i++) if (rows[i].employee.id !== employees[i].id) return false;
  return true;
}

/**
 * Roster with `employee` replaced in place; null when it is not in the list
 * (a new row goes through the full reload: the server orders by matricule
 * under the database collation, which JavaScript cannot reproduce exactly).
 */
export function replaceEmployee<E extends EmployeeLike>(employees: E[], employee: E): { list: E[]; index: number } | null {
  const index = employees.findIndex((item) => item.id === employee.id);
  if (index < 0) return null;
  const list = employees.slice();
  list[index] = employee;
  return { list, index };
}

/**
 * Recalculates one employee and patches the batch. `calculate` is null when
 * the user may not calculate the payroll (the batch stays as it is).
 * Returns null when a full recalculation is required.
 */
export async function patchPeriodRow<E extends EmployeeLike, R extends RowLike<E>, B extends BatchLike<E, R>>(input: {
  employees: E[];
  batch: B;
  /** The last full calculation succeeded on the engine (no fallback). */
  batchExact: boolean;
  employee: E;
  calculate: ((list: E[]) => Promise<B>) | null;
}): Promise<{ employees: E[]; batch: B } | null> {
  const { employees, batch, batchExact, employee, calculate } = input;
  const merged = replaceEmployee(employees, employee);
  if (!merged) return null;
  if (!calculate) return { employees: merged.list, batch };
  if (!batchExact || !rowsMatch(employees, batch.rows)) return null;
  // Batch-wide controls of the engine (shared RIB): only a full run reports them.
  const rib = compactDigits(employee.rib);
  if (rib && merged.list.some((item) => item.id !== employee.id && compactDigits(item.rib) === rib)) return null;
  let single: B;
  try {
    single = await calculate([employee]);
  } catch {
    return null;
  }
  if (!single || single.rows?.length !== 1 || single.rows[0].employee.id !== employee.id) return null;
  const rows = batch.rows.slice();
  rows[merged.index] = single.rows[0];
  return { employees: merged.list, batch: sumBatch<E, R, B>(batch, rows, single.rulesVersion || batch.rulesVersion) };
}

/** Removes one employee and its row; null when a full recalculation is required. */
export function removePeriodRow<E extends EmployeeLike, R extends RowLike<E>, B extends BatchLike<E, R>>(input: {
  employees: E[];
  batch: B;
  batchExact: boolean;
  id: string;
  calculated: boolean;
}): { employees: E[]; batch: B } | null {
  const { employees, batch, batchExact, id, calculated } = input;
  const list = employees.filter((item) => item.id !== id);
  if (!calculated) return { employees: list, batch };
  if (!batchExact || !rowsMatch(employees, batch.rows)) return null;
  return { employees: list, batch: sumBatch<E, R, B>(batch, batch.rows.filter((row) => row.employee.id !== id)) };
}
