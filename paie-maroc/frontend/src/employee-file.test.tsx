import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { PayrollEmployeeTable } from "./App";
import EmployeeFilePage, { demoTimeline, describeItem, displayDate, monthLabel } from "./employee-file";
import type { EmployeeTimeline, TimelineItem, TimelineQuery } from "./employee-file";
import type { Employee } from "./employee-validation";

const nadia: Employee = {
  id: "EMP-0001",
  firstName: "Nadia",
  lastName: "Idrissi",
  cin: "AB123456",
  cnss: "123456784",
  rib: "011780000012345678901296",
  daysWorked: 26,
  dependants: 0,
  grossCentimes: 900_000,
  exemptCentimes: 0,
  advanceCentimes: 0,
  hireDate: "2019-03-01",
  jobTitle: "Chef comptable",
};

const payslip: TimelineItem = {
  id: "payslip:2026-10",
  kind: "payslip",
  at: "2026-10",
  period: "2026-10",
  payslip: { status: "closed", grossCentimes: 900_000, netCentimes: 712_345 },
};

describe("describeItem", () => {
  it("shows payslip amounts only when allowed", () => {
    expect(describeItem(payslip, false).detail).toMatch(/Brut 9\s?000,00 MAD · Net 7\s?123,45 MAD/);
    const hidden = describeItem({ ...payslip, payslip: { status: "closed" } }, true);
    expect(hidden.detail).toBe("Montants masqués (droits insuffisants)");
    expect(hidden.badge).toBe("Clôturé");
  });

  it("describes leaves, attendance, transfers and changes", () => {
    expect(
      describeItem({ id: "l", kind: "leave", at: "2026-08-10", leave: { type: "maladie", startDate: "2026-08-10", endDate: "2026-08-12", days: 3, status: "approved" } }, false),
    ).toMatchObject({ title: "Maladie", badge: "Validé", detail: "du 10/08/2026 au 12/08/2026 · 3 j" });
    expect(
      describeItem({ id: "n", kind: "attendance", at: "2026-09", period: "2026-09", attendance: { source: "navette", count: 22, codes: { P: 20, ABS: 2 } } }, false).detail,
    ).toBe("P 20 · ABS 2");
    expect(describeItem({ id: "t", kind: "transfer", at: "2026-11-01 10:00:00", changes: [{ field: "siteId", before: "SITE-01", after: "SITE-02" }] }, false).detail).toBe("SITE-01 → SITE-02");
    expect(describeItem({ id: "c", kind: "change", at: "x", changes: [{ field: "grossCentimes", before: "", after: "", hidden: true }, { field: "jobTitle", before: "A", after: "B" }] }, true).detail).toBe(
      "Salaire brut, Fonction",
    );
  });

  it("formats dates and months in French", () => {
    expect(monthLabel("2026-02")).toBe("février 2026");
    expect(displayDate("2026-11-03 10:15:00")).toBe("03/11/2026 · 10:15");
    expect(displayDate("2026-11-03")).toBe("03/11/2026");
  });
});

function page(items: TimelineItem[], nextCursor = "", overrides: Partial<EmployeeTimeline> = {}): EmployeeTimeline {
  return { employee: nadia, amountsHidden: false, kinds: ["payslip", "leave", "change"], items, nextCursor, ...overrides };
}

describe("EmployeeFilePage", () => {
  it("loads the first page, filters server-side and loads more", async () => {
    const load = vi.fn(async (query: TimelineQuery) => {
      if (query.kinds.length) return page([{ id: "leave:1", kind: "leave", at: "2026-08-10", leave: { type: "conge_paye", startDate: "2026-08-10", endDate: "2026-08-14", days: 5, status: "approved" } }]);
      if (query.cursor === "c1") return page([{ ...payslip, id: "payslip:2026-09", period: "2026-09" }]);
      return page([payslip], "c1");
    });
    render(<EmployeeFilePage employee={nadia} onBack={vi.fn()} notify={vi.fn()} load={load} />);
    expect(screen.getByRole("heading", { name: "Nadia Idrissi" })).toBeInTheDocument();
    expect(await screen.findByText("Bulletin de paie · octobre 2026")).toBeInTheDocument();
    expect(load).toHaveBeenLastCalledWith({ employeeId: "EMP-0001", kinds: [], cursor: "", limit: 30 });

    fireEvent.click(screen.getByRole("button", { name: "Afficher plus" }));
    expect(await screen.findByText("Bulletin de paie · septembre 2026")).toBeInTheDocument();
    expect(screen.getByText("Bulletin de paie · octobre 2026")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Afficher plus" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Absences & congés" }));
    expect(await screen.findByText("Congé payé")).toBeInTheDocument();
    expect(load).toHaveBeenLastCalledWith({ employeeId: "EMP-0001", kinds: ["leave"], cursor: "", limit: 30 });
    expect(screen.queryByText("Bulletin de paie · octobre 2026")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Absences & congés" })).toHaveAttribute("aria-pressed", "true");
  });

  it("hides amounts and identity numbers for users without payroll access", async () => {
    const load = vi.fn(async () =>
      page(
        [
          { ...payslip, payslip: { status: "draft" } },
          { id: "change:c:1", kind: "change", at: "2026-11-01 09:00:00", actor: "Admin", changes: [{ field: "grossCentimes", before: "", after: "", hidden: true }] },
        ],
        "",
        { amountsHidden: true, employee: { ...nadia, cnss: "", cin: "", rib: "", grossCentimes: 0 } },
      ),
    );
    const { container } = render(<EmployeeFilePage employee={nadia} onBack={vi.fn()} notify={vi.fn()} load={load} />);
    expect(await screen.findByText("valeur masquée")).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/MAD/);
    expect(container.textContent).not.toContain("123456784");
    expect(screen.queryByRole("button", { name: "Ouvrir" })).not.toBeInTheDocument();
  });

  it("keeps a fixed skeleton while loading and reports errors", async () => {
    let fail: (reason: Error) => void = () => undefined;
    const load = vi.fn(() => new Promise<EmployeeTimeline>((_, reject) => (fail = reject)));
    const { container } = render(<EmployeeFilePage employee={nadia} onBack={vi.fn()} notify={vi.fn()} load={load} />);
    expect(container.querySelectorAll(".ef-skeleton")).toHaveLength(6);
    await act(async () => fail(new Error("accès restreint : ce site n'est pas autorisé pour votre compte")));
    expect(await screen.findByRole("alert")).toHaveTextContent("ce site n'est pas autorisé");
    expect(container.querySelectorAll(".ef-skeleton")).toHaveLength(0);
  });

  it("goes back with the back button, focused on open", async () => {
    const onBack = vi.fn();
    render(<EmployeeFilePage employee={nadia} onBack={onBack} notify={vi.fn()} load={async () => page([])} />);
    const back = screen.getByRole("button", { name: /Collaborateurs/ });
    expect(back).toHaveFocus();
    expect(await screen.findByText("Aucun événement pour ce filtre.")).toBeInTheDocument();
    fireEvent.click(back);
    expect(onBack).toHaveBeenCalledOnce();
  });

  it("previews a demo history in the browser", async () => {
    render(<EmployeeFilePage employee={nadia} onBack={vi.fn()} notify={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Embauche")).toBeInTheDocument());
    expect(demoTimeline(nadia).items.length).toBeGreaterThan(5);
  });
});

describe("PayrollEmployeeTable", () => {
  it("opens the employee file from the name", () => {
    const onOpen = vi.fn();
    const row = { employee: nadia, employeeCnss: 0, employeeAmo: 0, incomeTax: 0, netPay: 700_000, employerCost: 1_000_000 };
    render(<PayrollEmployeeTable rows={[row]} canEdit onPayslip={vi.fn()} onEdit={vi.fn()} onOpen={onOpen} />);
    fireEvent.click(screen.getByRole("button", { name: "Nadia Idrissi" }));
    expect(onOpen).toHaveBeenCalledWith(nadia);
  });
});
