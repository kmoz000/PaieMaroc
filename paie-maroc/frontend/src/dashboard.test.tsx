import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { costSegments, DashboardView, niceMax, percentDelta } from "./dashboard";
import type { DashboardData, PeriodTrend } from "./dashboard";

const month = (period: string, gross: number, overrides: Partial<PeriodTrend> = {}): PeriodTrend => ({
  period,
  status: "closed",
  headcount: 10,
  gross,
  net: Math.round(gross * 0.8),
  incomeTax: Math.round(gross * 0.1),
  employeeSocial: Math.round(gross * 0.07),
  employerCharges: Math.round(gross * 0.2),
  employerCost: Math.round(gross * 1.2),
  overtime: 0,
  advances: 0,
  errors: 0,
  ...overrides,
});

const fixture: DashboardData = {
  generatedAt: "2026-12-11T10:00:00Z",
  headcount: 12,
  averageGross: 812_345,
  medianGross: 700_000,
  trend: [month("2026-10", 9_000_000), month("2026-11", 10_000_000, { errors: 2, status: "open" })],
  bySite: [
    { label: "SITE-01", count: 8, gross: 6_000_000 },
    { label: "SITE-02", count: 4, gross: 4_000_000 },
  ],
  byDepartment: [{ label: "Production", count: 12, gross: 10_000_000 }],
  byContract: [{ label: "CDI", count: 12, gross: 10_000_000 }],
  byGender: [
    { label: "Femmes", count: 5, gross: 1 },
    { label: "Hommes", count: 7, gross: 1 },
  ],
  byAge: [
    { label: "< 25 ans", count: 2, gross: 1 },
    { label: "25-34 ans", count: 10, gross: 1 },
  ],
  bySeniority: [{ label: "< 2 ans", count: 12, gross: 1 }],
  bySalaryBand: [{ label: "6 000-9 999", count: 12, gross: 1 }],
  missingCnss: 3,
  missingBirthDate: 0,
  missingHireDate: 1,
  leaveDaysYear: 42,
};

describe("dashboard helpers", () => {
  it("splits employer cost into segments that add up", () => {
    const t = month("2026-11", 1_000_000, { net: 700_000, advances: 50_000 });
    const total = costSegments(t).reduce((s, x) => s + x.value, 0);
    expect(total).toBe(t.gross + t.employerCharges);
  });

  it("computes deltas and nice axis bounds", () => {
    expect(percentDelta(110, 100)).toBeCloseTo(10);
    expect(percentDelta(110, 0)).toBeUndefined();
    expect(niceMax(0)).toBe(1);
    expect(niceMax(8_300)).toBe(10_000);
    expect(niceMax(1_900)).toBe(2_000);
  });
});

describe("DashboardView", () => {
  it("renders KPIs, accessible charts and data quality from a fixture", () => {
    const navigate = vi.fn();
    render(<DashboardView data={fixture} months={12} setMonths={() => undefined} navigate={navigate} />);

    expect(screen.getByText("Effectif", { selector: ".dash-kpi > span" }).parentElement).toHaveTextContent("12");
    const gross = screen.getByText("Masse salariale brute", { selector: ".dash-kpi > span" }).parentElement!;
    expect(gross).toHaveTextContent(/100\s000,00\sMAD/);
    expect(gross).toHaveTextContent(/\+11,1\s%\svs 2026-10/);

    const charts = screen.getAllByRole("img");
    expect(charts.length).toBeGreaterThanOrEqual(8);
    expect(charts[0]).toHaveAccessibleName(/Coût employeur mensuel de 2026-10 à 2026-11/);
    expect(screen.getByRole("img", { name: /Effectif par site : SITE-01 8, SITE-02 4/ })).toBeInTheDocument();
    expect(screen.getByRole("table", { name: "Évolution mensuelle de la paie" })).toBeInTheDocument();

    expect(screen.getByText("5 point(s) à corriger")).toBeInTheDocument();
    expect(screen.getByText("2026-11 (2)")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Voir les mois →" }));
    expect(navigate).toHaveBeenCalledWith("periods");
  });

  it("shows a tooltip on hover over a month", () => {
    const { container } = render(<DashboardView data={fixture} months={12} setMonths={() => undefined} />);
    const hits = container.querySelectorAll(".dash-hit");
    fireEvent.mouseEnter(hits[1]);
    const tip = screen.getByRole("status");
    expect(within(tip).getByText(/2026-11/)).toBeInTheDocument();
    expect(within(tip).getByText("Erreurs de calcul")).toBeInTheDocument();
  });

  it("handles an empty or null trend", () => {
    render(
      <DashboardView
        data={{ ...fixture, trend: null, bySite: null, byGender: [] }}
        months={6}
        setMonths={() => undefined}
      />,
    );
    expect(screen.getByText(/Aucun mois de paie pour l’instant/)).toBeInTheDocument();
    expect(screen.getByText("Pas encore de paie calculée.")).toBeInTheDocument();
    expect(screen.getByText("Masse salariale brute", { selector: ".dash-kpi > span" }).parentElement).toHaveTextContent("—");
  });

  it("switches period range and shows empty state without data", () => {
    const setMonths = vi.fn();
    render(<DashboardView data={null} months={12} setMonths={setMonths} />);
    expect(screen.getByText("Aucune donnée à afficher")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "24 mois" }));
    expect(setMonths).toHaveBeenCalledWith(24);
    expect(screen.getByRole("button", { name: "12 mois" })).toHaveAttribute("aria-pressed", "true");
  });

  it("colours the per-site bars with each site's frame colour and shows its name", () => {
    const sites = [
      { id: "SITE-01", name: "Siège", color: "#02522A" },
      { id: "SITE-02", name: "Agadir", color: "#B54708" },
    ];
    const { container } = render(<DashboardView data={fixture} months={12} setMonths={() => undefined} sites={sites} />);
    const bars = container.querySelectorAll<HTMLElement>(".dash-hbar.site-bar");
    expect(bars).toHaveLength(2);
    expect(bars[1].style.getPropertyValue("--site-color")).toBe("#B54708");
    expect(bars[1]).toHaveTextContent("Agadir");
  });
});
