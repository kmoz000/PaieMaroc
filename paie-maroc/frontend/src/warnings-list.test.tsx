import { afterEach, describe, expect, it } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { resolve } from "node:path";
import { WarningsHost, WarningsList, clearWarnings, parseRowMessage, showWarnings } from "./warnings-list";
import { resetLocaleForTests, setLocale } from "./i18n";
import { pt } from "./command-palette/palette-messages";
import { PrivacyChoices } from "./privacy-settings";
import { bucketLabel, costSegments } from "./dashboard";

afterEach(() => {
  act(() => clearWarnings());
  resetLocaleForTests("fr");
});

describe("parseRowMessage", () => {
  it("splits the server's « ligne N: motif » and « ligne N : motif » forms", () => {
    expect(parseRowMessage("ligne 12: cin invalide")).toEqual({ row: 12, reason: "cin invalide" });
    expect(parseRowMessage("ligne 4 : guillemet isolé (colonne 2)")).toEqual({ row: 4, reason: "guillemet isolé (colonne 2)" });
    expect(parseRowMessage("fichier vide")).toEqual({ reason: "fichier vide" });
  });
});

describe("WarningsList", () => {
  it("shows one row per problem with only the columns somebody fills", () => {
    render(<WarningsList items={[{ row: 3, reason: "RIB invalide" }, { row: 7, reason: "CIN manquant" }]} />);
    const table = screen.getByRole("table");
    expect(within(table).getAllByRole("columnheader").map((cell) => cell.textContent)).toEqual(["Ligne", "Motif"]);
    expect(within(table).getAllByRole("row")).toHaveLength(3);
    expect(within(table).getByText("CIN manquant")).toBeInTheDocument();
  });

  it("adds the employee and status columns when given", () => {
    render(<WarningsList items={[{ employee: "Lina B. (EMP-1)", status: "Rejetée", reason: "RIB invalide" }]} />);
    expect(screen.getAllByRole("columnheader").map((cell) => cell.textContent)).toEqual(["Collaborateur", "État", "Motif"]);
  });

  it("is translated in Arabic", () => {
    setLocale("ar");
    render(<WarningsList items={[{ row: 3, employee: "Lina", reason: "x" }]} />);
    expect(screen.getAllByRole("columnheader").map((cell) => cell.textContent)).toEqual(["السطر", "المتعاون", "السبب"]);
  });
});

describe("WarningsHost toast", () => {
  it("shows a count and opens the detail list on « Voir le détail », Escape-able by its close button", () => {
    render(<WarningsHost />);
    expect(screen.queryByTestId("warnings-toast")).toBeNull();
    act(() =>
      showWarnings({
        text: "Fiche de Lina Benjelloun enregistrée",
        items: [
          { employee: "Lina Benjelloun (EMP-1)", reason: "Téléphone inhabituel" },
          { employee: "Lina Benjelloun (EMP-1)", reason: "Clé RIB incorrecte" },
        ],
      }),
    );
    const toast = screen.getByTestId("warnings-toast");
    expect(toast).toHaveTextContent("Fiche de Lina Benjelloun enregistrée");
    expect(toast).toHaveTextContent("2 points à vérifier");
    // The reasons are not dumped into the toast as one long sentence.
    expect(toast).not.toHaveTextContent("Clé RIB incorrecte");
    fireEvent.click(within(toast).getByRole("button", { name: "Voir le détail" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getAllByRole("row")).toHaveLength(3);
    expect(within(dialog).getByRole("button", { name: "Fermer" })).toHaveAttribute("data-dialog-close");
    fireEvent.click(within(dialog).getByRole("button", { name: "Fermer" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("says how many rows were not listed when the server capped the list", () => {
    render(<WarningsHost />);
    act(() => showWarnings({ text: "Import", items: [{ row: 2, reason: "x" }], total: 40 }));
    expect(screen.getByTestId("warnings-toast")).toHaveTextContent("40 points à vérifier");
    fireEvent.click(screen.getByRole("button", { name: "Voir le détail" }));
    expect(screen.getByRole("dialog")).toHaveTextContent("… et 39 autres lignes non affichées.");
  });

  it("disappears when cleared (a newer status message) or dismissed", () => {
    render(<WarningsHost />);
    act(() => showWarnings({ text: "Import", items: [{ reason: "x" }] }));
    act(() => clearWarnings());
    expect(screen.queryByTestId("warnings-toast")).toBeNull();
    act(() => showWarnings({ text: "Import", items: [{ reason: "x" }] }));
    fireEvent.click(screen.getByRole("button", { name: "Fermer" }));
    expect(screen.queryByTestId("warnings-toast")).toBeNull();
  });
});

describe("no hard-coded French in the components touched for the Arabic UI", () => {
  const touched = [
    "warnings-list.tsx",
    "dashboard.tsx",
    "privacy-settings.tsx",
    "combobox.tsx",
    "date-picker.tsx",
    "site-ui.tsx",
    "pay-frequency-toggle.tsx",
    "undo-redo.tsx",
    "notifications/data-notices.tsx",
    "command-palette/command-palette.tsx",
    "command-palette/palette-host.tsx",
  ];

  it("check-i18n finds nothing in them", () => {
    // vitest runs from frontend/ (jsdom: import.meta.url is not a file URL).
    const script = resolve("scripts/check-i18n.mjs");
    const files = touched.map((file) => resolve("src", file));
    const out = execFileSync(process.execPath, [script, "--list", ...files], { encoding: "utf8" });
    expect(out.trim()).toBe("0  total hard-coded strings");
  });

  it("the palette strings come from the shared catalogs (no French-only table left)", () => {
    const source = readFileSync(resolve("src/command-palette/palette-messages.ts"), "utf8");
    expect(source).not.toMatch(/[éèàç«»]/);
  });

  it("renders the search trigger, the consent choices and the dashboard labels in Arabic", () => {
    setLocale("ar");
    expect(pt("palette.trigger")).toBe("بحث…");
    render(<PrivacyChoices value={{ crashReports: false, usageStats: false }} onChange={() => {}} />);
    expect(screen.getByText("إرسال تقارير الأعطال")).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/plantage|utilisation|Statistiques/);
    expect(bucketLabel("25-34 ans")).toBe("25-34 سنة");
    expect(bucketLabel("Non renseigné")).toBe("غير محدد");
    expect(bucketLabel("Casablanca")).toBe("Casablanca");
    const month = { period: "2026-10", status: "draft", headcount: 1, gross: 100, net: 80, incomeTax: 5, employeeSocial: 10, employerCharges: 20, employerCost: 120, overtime: 0, advances: 0, errors: 0 };
    expect(costSegments(month).map((segment) => segment.label)).not.toContain("Net versé");
  });
});
