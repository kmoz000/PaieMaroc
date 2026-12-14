import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import App, { suggestNextPeriod } from "./App";
import type { Employee } from "./employee-validation";
import { departmentsOf, rosterCandidates } from "./period-roster";

const base: Employee = {
  id: "E1", firstName: "Amine", lastName: "Alaoui", cin: "AB1", cnss: "", rib: "",
  daysWorked: 26, dependants: 0, grossCentimes: 600000, exemptCentimes: 0, advanceCentimes: 0,
};
const all: Employee[] = [
  { ...base, id: "E1", lastName: "Alaoui", siteId: "SITE-01", department: "Atelier" },
  { ...base, id: "E2", firstName: "Hélène", lastName: "Bennani", siteId: "SITE-02", department: "Logistique" },
  { ...base, id: "E3", firstName: "Omar", lastName: "Chraibi", siteId: "SITE-02", department: "Atelier" },
  { ...base, id: "E4", firstName: "Sara", lastName: "Zahi" }, // no site = SITE-01
];

describe("rosterCandidates", () => {
  it("offers only collaborateurs outside the month, by site, department and search", () => {
    const inMonth = new Set(["E1"]);
    const ids = (filter: Partial<Parameters<typeof rosterCandidates>[2]>) =>
      rosterCandidates(all, inMonth, { query: "", siteId: "ALL", department: "", ...filter }).map((e) => e.id);
    expect(ids({})).toEqual(["E2", "E3", "E4"]);
    expect(ids({ siteId: "SITE-02" })).toEqual(["E2", "E3"]);
    expect(ids({ siteId: "SITE-01" })).toEqual(["E4"]);
    expect(ids({ siteId: "SITE-02", department: "Atelier" })).toEqual(["E3"]);
    // Accents and word order do not matter.
    expect(ids({ query: "helene" })).toEqual(["E2"]);
    expect(ids({ query: "chraibi omar" })).toEqual(["E3"]);
    expect(ids({ query: "e4" })).toEqual(["E4"]);
    expect(departmentsOf(all)).toEqual(["Atelier", "Logistique"]);
  });
  it("leaves out collaborateurs who left before the month (still offered in their exit month)", () => {
    const leavers = [...all, { ...base, id: "E5", lastName: "Zz", exitDate: "2026-03-15", exitReason: "demission" }];
    const ids = (period: string) => rosterCandidates(leavers, new Set(["E1"]), { query: "", siteId: "ALL", department: "" }, period).map((e) => e.id);
    expect(ids("2026-03")).toContain("E5");
    expect(ids("2026-04")).not.toContain("E5");
    expect(ids("")).toContain("E5"); // directory: every fiche
  });
});

describe("suggestNextPeriod", () => {
  it("proposes the month after the latest one", () => {
    expect(suggestNextPeriod(["2026-10", "2026-12", "2026-11"], new Date(2026, 0, 5))).toBe("2027-01");
    expect(suggestNextPeriod(["2026-09"], new Date(2026, 0, 5))).toBe("2026-10");
    expect(suggestNextPeriod([], new Date(2026, 2, 5))).toBe("2026-03");
  });
});

describe("Préparer la paie (browser preview)", () => {
  it("adds existing collaborateurs to the month instead of creating employees", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 2000 }));
    // No employee creation nor CSV import on the month screen.
    expect(screen.queryByRole("button", { name: "Ajouter" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Importer CSV/ })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Ajouter des collaborateurs" }));
    const dialog = await screen.findByRole("dialog", { name: /Ajouter des collaborateurs à la paie 2026-10/ });
    const option = await within(dialog).findByRole("checkbox", { name: /Chraibi Omar/ });
    // Already in the month: not offered.
    expect(within(dialog).queryByText(/Benjelloun/)).toBeNull();
    await user.click(option);
    await user.click(within(dialog).getByRole("button", { name: /Ajouter 1 à la paie 2026-10/ }));
    expect(screen.queryByRole("dialog", { name: /Ajouter des collaborateurs/ })).toBeNull();
    expect(await screen.findByText("Omar Chraibi")).toBeVisible();
  });

  it("shows the control result on each row and asks before closing", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 2000 }));
    expect(screen.getAllByText("À contrôler").length).toBeGreaterThan(0);
    await user.click(screen.getByRole("button", { name: "Contrôler" }));
    expect((await screen.findAllByText("Contrôlé")).length).toBe(3);
    await user.click(screen.getByRole("button", { name: "Clôturer le mois" }));
    expect(screen.getByRole("group", { name: "Confirmer la clôture" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Annuler" }));
    expect(screen.getByRole("button", { name: "Clôturer le mois" })).toBeVisible();
  });

  it("opens the month's variables without the identity fields", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 2000 }));
    await user.click((await screen.findAllByRole("button", { name: "Variables" }))[0]);
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/VARIABLES DU MOIS · PAIE 2026-10/)).toBeVisible();
    expect(within(dialog).getByLabelText(/Jours ce mois/)).toBeVisible();
    expect(within(dialog).getByLabelText(/Avance ce mois/)).toBeVisible();
    expect(within(dialog).queryByLabelText(/^CIN/)).toBeNull();
    expect(within(dialog).queryByLabelText(/Prénom/)).toBeNull();
  });
});

describe("Collaborateurs (browser preview)", () => {
  it("lists every fiche with its presence in the month; creation hides month-only values", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Collaborateurs/ }, { timeout: 2000 }));
    expect(await screen.findByText("Omar Chraibi")).toBeVisible();
    expect(screen.getByText("Hors paie")).toBeVisible();
    expect(screen.getAllByText("Inclus")).toHaveLength(3);
    await user.click(screen.getByRole("button", { name: "Nouveau collaborateur" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByLabelText(/Prénom/)).toBeVisible();
    expect(within(dialog).queryByLabelText(/Jours ce mois/)).toBeNull();
    expect(within(dialog).queryByLabelText(/Avance ce mois/)).toBeNull();
  });
});
