// Desktop (native) data flow of « Préparer la paie »: saving one collaborateur's
// variables must refresh only that row and the totals — no full roster reload
// (ListPeriodEmployees without prefix) and no recalculation of the whole month.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";

type Emp = {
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
  hireDate: string;
  siteId: string;
};

const state = vi.hoisted(() => ({
  roster: [] as Emp[],
  fns: {} as Record<string, ReturnType<typeof vi.fn>>,
}));

vi.mock("../wailsjs/go/main/App", async () => {
  const { readFileSync: read } = await import("node:fs");
  const source = read(`${process.cwd()}/wailsjs/go/main/App.js`, "utf8");
  const names = [...source.matchAll(/export function (\w+)/g)].map((m) => m[1]);
  const module: Record<string, ReturnType<typeof vi.fn>> = {};
  for (const name of names) module[name] = vi.fn(() => Promise.resolve(null));
  state.fns = module;
  return module;
});
vi.mock("../wailsjs/runtime/runtime", async () => {
  const { readFileSync: read } = await import("node:fs");
  const source = read(`${process.cwd()}/wailsjs/runtime/runtime.js`, "utf8");
  const names = [...source.matchAll(/export function (\w+)/g)].map((m) => m[1]);
  const module: Record<string, unknown> = {};
  for (const name of names) module[name] = vi.fn(() => (name.startsWith("Events") ? () => undefined : Promise.resolve(null)));
  module.Environment = vi.fn(() => Promise.resolve({ platform: "darwin", buildType: "production", arch: "arm64" }));
  return module;
});

const employee = (i: number): Emp => ({
  id: `AT-${String(i).padStart(4, "0")}`,
  firstName: `Prenom${i}`,
  lastName: `Nom${i}`,
  cin: `AB${String(100000 + i)}`,
  cnss: String(100000000 + i),
  rib: "",
  daysWorked: 26,
  dependants: 0,
  grossCentimes: 400000 + i * 1000,
  exemptCentimes: 0,
  advanceCentimes: 0,
  hireDate: "2024-01-01",
  siteId: "SITE-01",
});
const row = (e: Emp) => ({
  employee: e,
  employeeCnss: Math.round(e.grossCentimes * 0.0448),
  employeeAmo: Math.round(e.grossCentimes * 0.0226),
  employeeCimr: 0,
  incomeTax: 1000,
  netPay: e.grossCentimes - Math.round(e.grossCentimes * 0.0448) - Math.round(e.grossCentimes * 0.0226) - 1000 - e.advanceCentimes,
  employerCost: e.grossCentimes + Math.round(e.grossCentimes * 0.21),
});
const calc = (list: Emp[]) => {
  const rows = list.map(row);
  const sum = (f: (r: ReturnType<typeof row>) => number) => rows.reduce((s, r) => s + f(r), 0);
  return {
    rows,
    grossTotalCentimes: sum((r) => r.employee.grossCentimes),
    netTotalCentimes: sum((r) => r.netPay),
    employeeSocialTotal: sum((r) => r.employeeCnss + r.employeeAmo),
    incomeTaxTotal: sum((r) => r.incomeTax),
    employerChargesTotal: sum((r) => r.employerCost - r.employee.grossCentimes),
    employerCostCentimes: sum((r) => r.employerCost),
    rulesVersion: "MA-2026.2",
  };
};

beforeAll(() => {
  (window as unknown as { go: unknown }).go = {};
});

describe("save one employee (desktop)", () => {
  it("re-reads and recalculates only the edited row, then patches the totals", async () => {
    state.roster = Array.from({ length: 450 }, (_, i) => employee(i + 1));
    const { default: App } = await import("./App");
    const f = state.fns;
    f.GetStartupStatus.mockResolvedValue({ phase: "pret", message: "", detail: "" });
    f.GetAuthState.mockResolvedValue({
      setupRequired: false,
      authenticated: true,
      user: { id: 1, username: "admin", displayName: "Admin", role: "admin", enabled: true, createdAt: "", lastLoginAt: "" },
    });
    f.ListPeriods.mockResolvedValue([
      { period: "2026-10", status: "draft", copiedFrom: "", employeeCount: 450, grossCentimes: 0, createdAt: "", closedAt: "" },
    ]);
    f.ListSites.mockResolvedValue([]);
    f.ListPeriodEmployees.mockImplementation(async (_period: string, cursor: string, prefix: string, limit: number) => {
      const matching = state.roster.filter((e) => e.id > cursor && (!prefix || e.id.startsWith(prefix.toUpperCase())));
      const items = matching.slice(0, limit);
      return { items, nextCursor: matching.length > limit ? items[items.length - 1].id : "" };
    });
    f.CalculatePayroll.mockImplementation(async (list: Emp[]) => calc(list));
    f.SavePeriodEmployee.mockImplementation(async (_period: string, e: Emp) => {
      state.roster = state.roster.map((item) => (item.id === e.id ? { ...e } : item));
      return { employee: e, warnings: [] };
    });

    render(<App />);
    await waitFor(() => expect(f.CalculatePayroll).toHaveBeenCalledTimes(1), { timeout: 5000 });
    expect(f.CalculatePayroll.mock.calls[0][0]).toHaveLength(450);
    const fullPages = f.ListPeriodEmployees.mock.calls.filter((call) => call[2] === "").length;
    expect(fullPages).toBe(3); // 450 rows, 200 per page

    // « Préparer la paie » › « Variables » of the first row.
    const payroll = await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 5000 });
    fireEvent.click(payroll);
    const variables = await screen.findAllByRole("button", { name: "Variables" }, { timeout: 5000 });
    fireEvent.click(variables[0]);
    const dialog = await screen.findByRole("dialog", {}, { timeout: 5000 });
    const days = dialog.querySelector<HTMLInputElement>('input[name="daysWorked"]')!;
    fireEvent.change(days, { target: { value: "20" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));

    await waitFor(() => expect(f.SavePeriodEmployee).toHaveBeenCalledTimes(1), { timeout: 5000 });
    await waitFor(() => expect(f.CalculatePayroll).toHaveBeenCalledTimes(2), { timeout: 5000 });
    // The second calculation received only the edited collaborateur.
    const second = f.CalculatePayroll.mock.calls[1][0] as Emp[];
    expect(second.map((e) => e.id)).toEqual(["AT-0001"]);
    expect(second[0].daysWorked).toBe(20);
    // No new full roster walk: only the prefix-filtered read of that row.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(f.ListPeriodEmployees.mock.calls.filter((call) => call[2] === "").length).toBe(fullPages);
    expect(f.ListPeriodEmployees.mock.calls.filter((call) => call[2] === "AT-0001")).toHaveLength(1);
    expect(f.CalculatePayroll).toHaveBeenCalledTimes(2);
    // The table shows the patched row (days column of the first row).
    await waitFor(() => expect(document.querySelector("tbody tr td.num")?.textContent).toContain("20"));
  }, 30_000);
});

// Render-cost probe (not part of the suite): PERF_BENCH=1 npx vitest run src/payroll-save-one-row.test.tsx --silent=false
describe.runIf(process.env.PERF_BENCH)("render cost at 2,000 rows (React Profiler, jsdom)", () => {
  it("measures keystrokes, page switches and a save", async () => {
    const { Profiler, act } = await import("react");
    const N = Number(process.env.BENCH_N ?? 2000);
    state.roster = Array.from({ length: N }, (_, i) => employee(i + 1));
    const { default: App } = await import("./App");
    const f = state.fns;
    f.GetStartupStatus.mockResolvedValue({ phase: "pret", message: "", detail: "" });
    f.GetAuthState.mockResolvedValue({ setupRequired: false, authenticated: true, user: { id: 1, username: "admin", displayName: "Admin", role: "admin", enabled: true, createdAt: "", lastLoginAt: "" } });
    f.ListPeriods.mockResolvedValue([{ period: "2026-10", status: "draft", copiedFrom: "", employeeCount: N, grossCentimes: 0, createdAt: "", closedAt: "" }]);
    f.ListSites.mockResolvedValue([]);
    f.ListPeriodEmployees.mockImplementation(async (_p: string, cursor: string, prefix: string, limit: number) => {
      const matching = state.roster.filter((e) => e.id > cursor && (!prefix || e.id.startsWith(prefix.toUpperCase())));
      const items = matching.slice(0, limit);
      return JSON.parse(JSON.stringify({ items, nextCursor: matching.length > limit ? items[items.length - 1].id : "" }));
    });
    f.ListEmployees.mockImplementation(async (cursor: string, _prefix: string, limit: number) => {
      const matching = state.roster.filter((e) => e.id > cursor);
      const items = matching.slice(0, limit);
      return JSON.parse(JSON.stringify({ items, nextCursor: matching.length > limit ? items[items.length - 1].id : "" }));
    });
    f.CalculatePayroll.mockImplementation(async (list: Emp[]) => JSON.parse(JSON.stringify(calc(list))));
    f.SavePeriodEmployee.mockImplementation(async (_p: string, e: Emp) => {
      state.roster = state.roster.map((item) => (item.id === e.id ? { ...e } : item));
      return { employee: e, warnings: [] };
    });
    let total = 0;
    render(
      <Profiler id="app" onRender={(_id, _phase, actual) => (total += actual)}>
        <App />
      </Profiler>,
    );
    const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 30)));
    const measure = async (label: string, run: () => void | Promise<void>, out: Record<string, number>) => {
      await settle();
      total = 0;
      const start = performance.now();
      await act(async () => {
        await run();
      });
      await settle();
      out[label] = Math.round(total * 10) / 10;
      out[`${label}Wall`] = Math.round(performance.now() - start - 30);
    };
    const out: Record<string, number> = {};
    fireEvent.click(await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 8000 }));
    await screen.findAllByRole("button", { name: "Variables" }, { timeout: 8000 });
    const search = () => screen.getByPlaceholderText("Nom, CIN ou CNSS") as HTMLInputElement;
    await measure("payrollSearchKey", () => void fireEvent.change(search(), { target: { value: "P" } }), out);
    await measure("payrollSearchKey2", () => void fireEvent.change(search(), { target: { value: "" } }), out);
    fireEvent.click(document.querySelector<HTMLButtonElement>("thead .th-sort")!);
    await measure("payrollSearchKeySorted", () => void fireEvent.change(search(), { target: { value: "Pr" } }), out);
    await act(async () => void fireEvent.change(search(), { target: { value: "" } }));
    await measure("toEmployees", () => void fireEvent.click(screen.getAllByRole("button", { name: /Collaborateurs/ })[0]), out);
    await settle();
    await measure("toPayroll", () => void fireEvent.click(screen.getAllByRole("button", { name: /Préparer la paie/ })[0]), out);
    fireEvent.click((await screen.findAllByRole("button", { name: "Variables" }))[0]);
    const dialog = await screen.findByRole("dialog", {}, { timeout: 5000 });
    const days = dialog.querySelector<HTMLInputElement>('input[name="daysWorked"]')!;
    await measure("dialogKey", () => void fireEvent.change(days, { target: { value: "2" } }), out);
    await act(async () => void fireEvent.change(days, { target: { value: "20" } }));
    await measure(
      "saveOne",
      async () => {
        fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
        await new Promise((resolve) => setTimeout(resolve, 60));
      },
      out,
    );
    console.log("PROFILE", JSON.stringify({ N, ...out, calcCalls: f.CalculatePayroll.mock.calls.map((c) => c[0].length) }));
  }, 120_000);
});
