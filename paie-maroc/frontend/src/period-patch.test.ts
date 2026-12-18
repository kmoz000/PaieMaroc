import { describe, expect, it, vi } from "vitest";
import { fetchEmployeeById, replaceEmployee, patchPeriodRow, removePeriodRow, sumBatch } from "./period-patch";

type E = { id: string; rib?: string; grossCentimes: number; daysWorked: number };
type R = {
  employee: E;
  employeeCnss: number;
  employeeAmo: number;
  employeeCimr?: number;
  mutuelleEmployee?: number;
  incomeTax: number;
  netPay: number;
  employerCost: number;
};
type B = {
  rows: R[];
  grossTotalCentimes: number;
  netTotalCentimes: number;
  employeeSocialTotal: number;
  incomeTaxTotal: number;
  employerChargesTotal: number;
  employerCostCentimes: number;
  rulesVersion: string;
};

const blank: B = {
  rows: [],
  grossTotalCentimes: 0,
  netTotalCentimes: 0,
  employeeSocialTotal: 0,
  incomeTaxTotal: 0,
  employerChargesTotal: 0,
  employerCostCentimes: 0,
  rulesVersion: "MA-2026.2",
};

// Stand-in for the engine: per-employee rows, totals summed like payroll.CalculateBatch.
function engineRow(employee: E): R {
  const cnss = Math.round(Math.min(employee.grossCentimes, 600000) * 0.0448),
    amo = Math.round(employee.grossCentimes * 0.0226),
    cimr = employee.id.endsWith("2") ? 1234 : 0,
    mutuelle = employee.id.endsWith("3") ? 777 : 0,
    tax = Math.max(0, Math.round((employee.grossCentimes - 400000) * 0.1)),
    net = employee.grossCentimes - cnss - amo - cimr - mutuelle - tax;
  return {
    employee,
    employeeCnss: cnss,
    employeeAmo: amo,
    employeeCimr: cimr,
    mutuelleEmployee: mutuelle,
    incomeTax: tax,
    netPay: net,
    employerCost: employee.grossCentimes + Math.round(employee.grossCentimes * 0.21),
  };
}
function engine(list: E[]): B {
  const rows = list.map(engineRow);
  return {
    ...blank,
    rows,
    grossTotalCentimes: rows.reduce((s, r) => s + r.employee.grossCentimes, 0),
    netTotalCentimes: rows.reduce((s, r) => s + r.netPay, 0),
    employeeSocialTotal: rows.reduce((s, r) => s + r.employeeCnss + r.employeeAmo + (r.employeeCimr ?? 0) + (r.mutuelleEmployee ?? 0), 0),
    incomeTaxTotal: rows.reduce((s, r) => s + r.incomeTax, 0),
    employerChargesTotal: rows.reduce((s, r) => s + r.employerCost - r.employee.grossCentimes, 0),
    employerCostCentimes: rows.reduce((s, r) => s + r.employerCost, 0),
  };
}

const roster: E[] = Array.from({ length: 450 }, (_, i) => ({
  id: `AT-${String(i + 1).padStart(4, "0")}`,
  rib: String(100000000000000000000000n + BigInt(i)),
  grossCentimes: 300000 + i * 1371,
  daysWorked: 26,
}));

describe("patchPeriodRow (save one employee)", () => {
  it("recalculates only the edited row and gives the same batch as a full recalculation", async () => {
    const before = engine(roster);
    const edited = { ...roster[211], grossCentimes: 912345, daysWorked: 20 };
    const calculate = vi.fn(async (list: E[]) => engine(list));
    const result = await patchPeriodRow<E, R, B>({ employees: roster, batch: before, batchExact: true, employee: edited, calculate });
    expect(calculate).toHaveBeenCalledTimes(1);
    expect(calculate.mock.calls[0][0]).toEqual([edited]);
    const full = engine(roster.map((e) => (e.id === edited.id ? edited : e)));
    expect(result).not.toBeNull();
    expect(result!.batch).toEqual(full);
    expect(result!.employees[211]).toBe(edited);
    // Untouched rows keep their identity (no re-render of the whole table).
    expect(result!.batch.rows[0]).toBe(before.rows[0]);
  });

  it("a new row (new hire, fiche added to the month) goes through the full reload", async () => {
    const list = roster.slice(0, 5).filter((e) => e.id !== "AT-0003");
    const calculate = vi.fn(async (l: E[]) => engine(l));
    expect(await patchPeriodRow<E, R, B>({ employees: list, batch: engine(list), batchExact: true, employee: roster[2], calculate })).toBeNull();
    expect(await patchPeriodRow<E, R, B>({ employees: [], batch: blank, batchExact: true, employee: roster[0], calculate: null })).toBeNull();
    expect(calculate).not.toHaveBeenCalled();
  });

  it("falls back to the full reload when the result could differ", async () => {
    const batch = engine(roster.slice(0, 3));
    const base = { employees: roster.slice(0, 3), batch, calculate: async (l: E[]) => engine(l) };
    // Previous calculation was a fallback (engine error).
    expect(await patchPeriodRow<E, R, B>({ ...base, batchExact: false, employee: roster[1] })).toBeNull();
    // RIB shared with another collaborateur: only the batch run reports it.
    expect(await patchPeriodRow<E, R, B>({ ...base, batchExact: true, employee: { ...roster[1], rib: ` ${roster[0].rib} ` } })).toBeNull();
    expect(await patchPeriodRow<E, R, B>({ employees: [{ ...roster[0], rib: "N/A" }, roster[1]], batch: engine([roster[0], roster[1]]), calculate: base.calculate, batchExact: true, employee: { ...roster[1], rib: "n/a" } })).not.toBeNull();
    expect(await patchPeriodRow<E, R, B>({ employees: [{ ...roster[0], rib: "N/A" }, roster[1]], batch: engine([{ ...roster[0], rib: "N/A" }, roster[1]]), calculate: base.calculate, batchExact: true, employee: { ...roster[1], rib: "N/A" } })).toBeNull();
    // The single calculation fails: the full run reproduces the error message.
    expect(
      await patchPeriodRow<E, R, B>({ ...base, batchExact: true, employee: roster[1], calculate: async () => Promise.reject(new Error("AT-0002 (rib): invalide")) }),
    ).toBeNull();
    // Rows out of step with the roster.
    expect(await patchPeriodRow<E, R, B>({ ...base, batch: engine(roster.slice(0, 2)), batchExact: true, employee: roster[1] })).toBeNull();
  });

  it("without the calculation module only the roster changes", async () => {
    const edited = { ...roster[1], daysWorked: 10 };
    const result = await patchPeriodRow<E, R, B>({ employees: roster.slice(0, 3), batch: blank, batchExact: false, employee: edited, calculate: null });
    expect(result!.batch).toBe(blank);
    expect(result!.employees[1]).toBe(edited);
  });
});

describe("removePeriodRow", () => {
  it("drops the row and recomputes the totals", () => {
    const list = roster.slice(0, 10);
    const result = removePeriodRow<E, R, B>({ employees: list, batch: engine(list), batchExact: true, id: "AT-0004", calculated: true });
    expect(result!.batch).toEqual(engine(list.filter((e) => e.id !== "AT-0004")));
    expect(removePeriodRow<E, R, B>({ employees: list, batch: engine(list), batchExact: false, id: "AT-0004", calculated: true })).toBeNull();
  });
});

describe("fetchEmployeeById", () => {
  it("reads one prefix-filtered page, not the roster", async () => {
    const fetchPage = vi.fn(async (_cursor: string, prefix: string) => ({
      items: roster.filter((e) => e.id.startsWith(prefix)).slice(0, 50),
      nextCursor: "",
    }));
    expect(await fetchEmployeeById(fetchPage, "AT-0042")).toEqual(roster[41]);
    expect(fetchPage).toHaveBeenCalledTimes(1);
    expect(fetchPage).toHaveBeenCalledWith("", "AT-0042", 50);
  });

  it("follows the cursor when name matches come first, and returns null when absent", async () => {
    const pages: Record<string, { items: E[]; nextCursor: string }> = {
      "": { items: [roster[0]], nextCursor: "AT-0001" },
      "AT-0001": { items: [roster[9]], nextCursor: "" },
    };
    expect(await fetchEmployeeById(async (cursor) => pages[cursor], "AT-0010")).toEqual(roster[9]);
    expect(await fetchEmployeeById(async (cursor) => pages[cursor], "AT-0999")).toBeNull();
  });
});

describe("helpers", () => {
  it("sumBatch matches the engine totals", () => {
    const full = engine(roster);
    expect(sumBatch<E, R, B>(blank, full.rows)).toEqual(full);
  });
  it("replaceEmployee replaces in place, null when absent", () => {
    const edited = { ...roster[3], daysWorked: 1 };
    const merged = replaceEmployee(roster.slice(0, 5), edited);
    expect(merged!.index).toBe(3);
    expect(merged!.list[3]).toBe(edited);
    expect(replaceEmployee(roster.slice(0, 2), edited)).toBeNull();
  });
});
