import { fireEvent, render } from "@testing-library/react";
import type { ComponentProps } from "react";
import { describe, expect, it, vi } from "vitest";
import { PayrollEmployeeTable } from "./App";
import { navetteWindow as fromGrid } from "./navette-grid";
import { MAX_LEAD_ROWS, VIRTUAL_ROW_THRESHOLD, VirtualTable, navetteWindow } from "./virtual-rows";

type Rows = ComponentProps<typeof PayrollEmployeeTable>["rows"];

function payRows(count: number): Rows {
  return Array.from({ length: count }, (_, i) => {
    const id = `EMP-${String(i + 1).padStart(4, "0")}`;
    return {
      employee: {
        id,
        firstName: "Salarié",
        lastName: `N${i + 1}`,
        cin: "AB123456",
        cnss: "123456784",
        rib: "011780000012345678901234",
        daysWorked: 26,
        dependants: 0,
        grossCentimes: 500_000 + i,
        exemptCentimes: 0,
        advanceCentimes: 0,
      },
      employeeCnss: 0,
      employeeAmo: 0,
      incomeTax: 0,
      netPay: 400_000,
      employerCost: 600_000,
    } as Rows[number];
  });
}

function renderTable(rows: Rows, onEdit = vi.fn()) {
  const view = render(<PayrollEmployeeTable rows={rows} canEdit onPayslip={vi.fn()} onEdit={onEdit} />);
  const table = view.container.querySelector<HTMLTableElement>(".payroll-table")!;
  const scroller = table.closest<HTMLElement>(".table-scroll")!;
  const dataRows = () => [...table.querySelectorAll<HTMLTableRowElement>("tbody tr:not(.virtual-spacer)")];
  return { ...view, table, scroller, dataRows };
}

describe("virtual row window", () => {
  it("is shared with the navette grid", () => {
    expect(fromGrid).toBe(navetteWindow);
  });

  it("covers the viewport plus overscan and clamps at both ends", () => {
    expect(navetteWindow(2000, 50, 0, 500, 10)).toEqual({ start: 0, end: 21 });
    expect(navetteWindow(2000, 50, 50 * 1000, 500, 10)).toEqual({ start: 990, end: 1021 });
    expect(navetteWindow(2000, 50, 50 * 1999, 500, 10)).toEqual({ start: 1989, end: 2000 });
    expect(navetteWindow(0, 50, 0, 500)).toEqual({ start: 0, end: 0 });
  });

  it("mounts extra rows on the side the last scroll went, capped", () => {
    expect(navetteWindow(2000, 50, 50 * 1000, 500, 10, 600)).toEqual({ start: 990, end: 1033 });
    expect(navetteWindow(2000, 50, 50 * 1000, 500, 10, -600)).toEqual({ start: 978, end: 1021 });
    expect(navetteWindow(2000, 50, 50 * 1000, 500, 10, 1e6)).toEqual({ start: 990, end: 1021 + MAX_LEAD_ROWS });
  });
});

describe("Collaborateurs table virtualisation", () => {
  it("renders every row below the threshold, exactly as before", () => {
    const { table, scroller, dataRows } = renderTable(payRows(150));
    expect(150).toBeLessThanOrEqual(VIRTUAL_ROW_THRESHOLD);
    expect(dataRows()).toHaveLength(150);
    expect(table.querySelectorAll("tr.virtual-spacer")).toHaveLength(0);
    expect(scroller.className).toBe("table-scroll tall");
    expect(table.dataset.totalRows).toBe("150");
  });

  it("mounts a small window of a 2000-row table but exposes the full count", () => {
    const { table, scroller, dataRows } = renderTable(payRows(2000));
    expect(dataRows().length).toBeGreaterThan(0);
    expect(dataRows().length).toBeLessThan(100);
    expect(table.getAttribute("aria-rowcount")).toBe("2000");
    expect(table.dataset.totalRows).toBe("2000");
    expect(scroller.classList.contains("virtual-scroll")).toBe(true);
    expect(dataRows()[0].getAttribute("aria-rowindex")).toBe("1");
    expect(dataRows()[0].textContent).toContain("EMP-0001");
    const spacer = table.querySelector<HTMLTableRowElement>("tr.virtual-spacer")!;
    expect(spacer.getAttribute("aria-hidden")).toBe("true");
  });

  it("changes the rendered slice when the scroll box scrolls", () => {
    const { scroller, dataRows } = renderTable(payRows(2000));
    scroller.scrollTop = 57 * 1000;
    fireEvent.scroll(scroller);
    const indexes = dataRows().map((row) => Number(row.getAttribute("aria-rowindex")));
    expect(indexes[0]).toBeGreaterThan(900);
    expect(indexes).toContain(1001);
    expect(dataRows().some((row) => row.textContent?.includes("EMP-1001"))).toBe(true);
    expect(dataRows().length).toBeLessThan(100);
  });

  it("mounts the rows of a new scroll position within the scroll event (no blank frame)", () => {
    const { scroller, dataRows } = renderTable(payRows(2000));
    const act = (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = false;
    try {
      scroller.scrollTop = 57 * 1000;
      // Plain dispatch, outside act(): only a synchronous commit updates the DOM here.
      scroller.dispatchEvent(new Event("scroll"));
      expect(dataRows().map((row) => Number(row.getAttribute("aria-rowindex")))).toContain(1001);
    } finally {
      (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = act;
    }
  });

  it("keeps the given order and row actions on rendered rows", () => {
    const rows = payRows(2000).reverse();
    const onEdit = vi.fn();
    const { dataRows } = renderTable(rows, onEdit);
    expect(dataRows()[0].textContent).toContain("EMP-2000");
    expect(dataRows()[1].textContent).toContain("EMP-1999");
    fireEvent.click(dataRows()[1].querySelector("button[title^='Jours, heures']")!);
    expect(onEdit).toHaveBeenCalledWith(rows[1].employee);
  });

  it("still shows rows when a filter shrinks the list while scrolled deep", () => {
    const { rerender, scroller, table, dataRows } = renderTable(payRows(2000));
    scroller.scrollTop = 57 * 1500;
    fireEvent.scroll(scroller);
    const filtered = payRows(2000).slice(0, 300);
    rerender(<PayrollEmployeeTable rows={filtered} canEdit onPayslip={vi.fn()} onEdit={vi.fn()} />);
    expect(table.dataset.totalRows).toBe("300");
    const indexes = dataRows().map((row) => Number(row.getAttribute("aria-rowindex")));
    expect(indexes.length).toBeGreaterThan(0);
    expect(indexes[indexes.length - 1]).toBe(300);
  });
});

// Journal « Grille interactive » / Synthèse: one row per employee through
// VirtualTable; a cell click deep in the list must reach the right employee.
describe("Journal tables through VirtualTable", () => {
  function grid(count: number, onCell: (id: string, day: number) => void) {
    const ids = Array.from({ length: count }, (_, i) => `EMP-${String(i + 1).padStart(4, "0")}`);
    const view = render(
      <VirtualTable
        count={ids.length}
        colSpan={8}
        tableClassName="att-grid"
        head={<thead><tr><th>SALARIÉ</th>{[1, 2, 3, 4, 5, 6, 7].map((d) => <th key={d}>{d}</th>)}</tr></thead>}
        renderRow={(index, rowProps) => (
          <tr key={ids[index]} {...rowProps}>
            <td>{ids[index]}</td>
            {[1, 2, 3, 4, 5, 6, 7].map((d) => (
              <td key={d}><button type="button" aria-label={`${ids[index]} jour ${d}`} onClick={() => onCell(ids[index], d)}>·</button></td>
            ))}
          </tr>
        )}
      />,
    );
    const table = view.container.querySelector<HTMLTableElement>("table.att-grid")!;
    return { ...view, table, scroller: table.closest<HTMLElement>(".table-scroll")! };
  }

  it("exposes the full count and selects the clicked cell after scrolling deep", () => {
    const onCell = vi.fn();
    const { table, scroller, getByRole } = grid(2000, onCell);
    expect(table.dataset.totalRows).toBe("2000");
    expect(table.querySelectorAll("tbody tr[aria-rowindex]").length).toBeLessThan(100);
    scroller.scrollTop = 48 * 1500;
    fireEvent.scroll(scroller);
    fireEvent.click(getByRole("button", { name: "EMP-1501 jour 3" }));
    expect(onCell).toHaveBeenCalledWith("EMP-1501", 3);
  });

  it("renders every employee of a small site", () => {
    const { table } = grid(VIRTUAL_ROW_THRESHOLD, vi.fn());
    expect(table.querySelectorAll("tbody tr[aria-rowindex]").length).toBe(VIRTUAL_ROW_THRESHOLD);
  });
});
