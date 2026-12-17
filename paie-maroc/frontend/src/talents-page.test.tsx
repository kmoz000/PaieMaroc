import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ListTalents: vi.fn(),
  TalentReport: vi.fn(),
  SaveTalent: vi.fn(),
  DeleteTalent: vi.fn(),
  GetTalentOnboarding: vi.fn(),
  SaveTalentOnboarding: vi.fn(),
  UpgradeTalentToEmployee: vi.fn(),
  PeekMatricule: vi.fn(),
  RenderTalentDocumentPDF: vi.fn(),
  SaveTalentDocumentPDF: vi.fn(),
  PrintTalentDocument: vi.fn(),
  ListDocumentPrinters: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", () => api);
vi.mock("../wailsjs/runtime/runtime", () => ({ Environment: () => Promise.resolve({ platform: "darwin" }) }));
vi.mock("./pdf-render", () => ({
  getDocument: () => ({ promise: Promise.resolve({ numPages: 0 }), destroy: () => Promise.resolve() }),
}));

import TalentsPage from "./talents-page";
import { DialogHost } from "./ui-dialogs";

const talent = {
  id: "T1",
  kind: "talent",
  status: "active",
  firstName: "Salma",
  lastName: "Alaoui",
  jobTitle: "Réceptionniste",
  siteId: "SITE-01",
  skills: ["accueil"],
  personUid: "P-1",
  notes: "cooptation",
};
const stagiaire = {
  id: "S1",
  kind: "stagiaire",
  status: "active",
  firstName: "Youssef",
  lastName: "Idrissi",
  siteId: "SITE-01",
  stage: { regime: "stage_academique", etablissement: "ENCG Agadir", endDate: "2026-12-30", indemniteMonthlyCentimes: 150000 },
};
const report = {
  total: 2,
  withinDays: 30,
  byKind: { talent: 1, stagiaire: 1 },
  byStatus: { active: 2 },
  bySite: { "SITE-01": 2 },
  activeStagiaires: 1,
  converted: 0,
  stagesEndingSoon: [{ talentId: "S1", firstName: "Youssef", lastName: "Idrissi", endDate: "2026-12-30", daysLeft: 13 }],
};
const sites = [{ id: "SITE-01", name: "Agadir" }];
const today = new Date().toISOString().slice(0, 10);

function renderPage(notify = vi.fn()) {
  render(
    <>
      <TalentsPage sites={sites} notify={notify} />
      <DialogHost />
    </>,
  );
  return notify;
}

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go: unknown }).go = {};
  api.ListTalents.mockResolvedValue({ items: [talent, stagiaire], nextCursor: "", total: 2 });
  api.TalentReport.mockResolvedValue(report);
  api.SaveTalent.mockImplementation((x: { firstName: string; lastName: string }) =>
    Promise.resolve({ talent: { ...x, id: "T9" }, warnings: [] }),
  );
  api.DeleteTalent.mockResolvedValue(undefined);
  api.PeekMatricule.mockResolvedValue({ value: "AT-0042", mode: "auto", editable: true });
  api.RenderTalentDocumentPDF.mockResolvedValue({ name: "a.pdf", title: "Attestation de fin de stage", pdfBase64: "JVBERi0=", pages: 1 });
});

describe("TalentsPage", () => {
  it("loads once and renders the list, segments and report", async () => {
    renderPage();
    expect(await screen.findByRole("button", { name: "Alaoui Salma" })).toBeTruthy();
    expect(api.ListTalents).toHaveBeenCalledTimes(1);
    expect(api.ListTalents).toHaveBeenCalledWith("", "", "", "", 200);
    expect(api.TalentReport).toHaveBeenCalledWith(30);
    // Stagiaires are in the other segment (client-side, no new request).
    const table = screen.getByRole("table");
    expect(within(table).queryByRole("button", { name: "Idrissi Youssef" })).toBeNull();
    fireEvent.click(screen.getByRole("tab", { name: "Stagiaires (1)" }));
    expect(within(table).getByRole("button", { name: "Idrissi Youssef" })).toBeTruthy();
    expect(screen.getByText("ENCG Agadir")).toBeTruthy();
    expect(screen.getByText("Stagiaires actifs")).toBeTruthy();
    expect(api.ListTalents).toHaveBeenCalledTimes(1);
  });

  it("creates a talent and reloads the list", async () => {
    const notify = renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getByRole("button", { name: "Nouveau talent" }));
    const dialog = await screen.findByRole("form", { name: "Nouvelle fiche" });
    fireEvent.change(within(dialog).getByLabelText("Nom"), { target: { value: "Berrada" } });
    fireEvent.change(within(dialog).getByLabelText("Prénom"), { target: { value: "Nadia" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
    await waitFor(() =>
      expect(api.SaveTalent).toHaveBeenCalledWith(expect.objectContaining({ id: "", kind: "talent", status: "active", lastName: "Berrada", firstName: "Nadia" })),
    );
    await waitFor(() => expect(api.ListTalents).toHaveBeenCalledTimes(2));
    expect(notify).toHaveBeenCalledWith("Fiche de Berrada Nadia enregistrée.");
  });

  it("keeps every loaded field when editing", async () => {
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getAllByRole("button", { name: "Modifier" })[0]);
    const dialog = await screen.findByRole("form", { name: "Modifier la fiche" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
    await waitFor(() =>
      expect(api.SaveTalent).toHaveBeenCalledWith(expect.objectContaining({ id: "T1", personUid: "P-1", skills: ["accueil"], notes: "cooptation" })),
    );
  });

  it("does not save without a name", async () => {
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getByRole("button", { name: "Nouveau talent" }));
    const dialog = await screen.findByRole("form", { name: "Nouvelle fiche" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
    expect(await within(dialog).findByText("Nom requis.")).toBeTruthy();
    expect(api.SaveTalent).not.toHaveBeenCalled();
  });

  it("upgrades a talent once, with the Go field names, and shows the matricule", async () => {
    let resolve: (value: unknown) => void = () => undefined;
    api.UpgradeTalentToEmployee.mockReturnValue(new Promise((r) => (resolve = r)));
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getByRole("button", { name: "Passer collaborateur" }));
    const dialog = await screen.findByRole("form", { name: "Créer le collaborateur" });
    expect(within(dialog).getByRole("note").textContent).toMatch(/crée une fiche collaborateur/);
    await waitFor(() => expect((within(dialog).getByLabelText("Matricule") as HTMLInputElement).value).toBe("AT-0042"));
    fireEvent.change(within(dialog).getByLabelText("Salaire brut mensuel (MAD)"), { target: { value: "4 500,00" } });
    fireEvent.submit(dialog);
    fireEvent.submit(dialog); // double submit while in flight
    expect(api.UpgradeTalentToEmployee).toHaveBeenCalledTimes(1);
    expect(api.UpgradeTalentToEmployee).toHaveBeenCalledWith("T1", {
      Matricule: "AT-0042",
      HireDate: today,
      ContractType: "CDI",
      GrossCentimes: 450000,
      BaseSalaryCentimes: 0,
      Period: today.slice(0, 7),
    });
    resolve({ employee: { id: "AT-0042" }, warnings: [], talent: { ...talent, status: "converted" } });
    expect((await screen.findByTestId("created-matricule")).textContent).toBe("AT-0042");
    await waitFor(() => expect(api.ListTalents).toHaveBeenCalledTimes(2));
  });

  it("shows the upgrade error verbatim and does not retry", async () => {
    api.UpgradeTalentToEmployee.mockRejectedValue(new Error("le collaborateur \"AT-0042\" a été créé mais le talent n'a pas pu être marqué converti — ne relancez PAS la conversion"));
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getByRole("button", { name: "Passer collaborateur" }));
    const dialog = await screen.findByRole("form", { name: "Créer le collaborateur" });
    await waitFor(() => expect((within(dialog).getByLabelText("Matricule") as HTMLInputElement).value).toBe("AT-0042"));
    fireEvent.change(within(dialog).getByLabelText("Salaire brut mensuel (MAD)"), { target: { value: "4500" } });
    fireEvent.submit(dialog);
    expect((await within(dialog).findByRole("alert")).textContent).toMatch(/ne relancez PAS/);
    expect(api.UpgradeTalentToEmployee).toHaveBeenCalledTimes(1);
  });

  it("deletes only after the in-app confirmation", async () => {
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getAllByRole("button", { name: "Supprimer" })[0]);
    const confirm = await screen.findByRole("alertdialog");
    fireEvent.click(within(confirm).getByRole("button", { name: "Supprimer" }));
    await waitFor(() => expect(api.DeleteTalent).toHaveBeenCalledWith("T1"));
  });

  it("generates the attestation de fin de stage on demand", async () => {
    renderPage();
    await screen.findByRole("button", { name: "Alaoui Salma" });
    fireEvent.click(screen.getByRole("tab", { name: "Stagiaires (1)" }));
    fireEvent.click(screen.getByRole("button", { name: "Documents" }));
    const dialog = await screen.findByRole("dialog", { name: "Documents" });
    expect(api.RenderTalentDocumentPDF).not.toHaveBeenCalled();
    fireEvent.change(within(dialog).getByLabelText("Signataire"), { target: { value: "Karim Benali" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Générer" }));
    await waitFor(() =>
      expect(api.RenderTalentDocumentPDF).toHaveBeenCalledWith(
        expect.objectContaining({ kind: "attestation_fin_stage", talentId: "S1", signatoryName: "Karim Benali", appreciation: "" }),
      ),
    );
    expect(await within(dialog).findByRole("button", { name: "Enregistrer en PDF" })).toBeTruthy();
  });

  it("ticks an onboarding step at once and rolls it back when the save fails", async () => {
    const steps = [
      { key: "contrat", label: "Contrat signé", done: false, doneAt: "" },
      { key: "badge", label: "Badge remis", done: false, doneAt: "" },
    ];
    api.GetTalentOnboarding.mockResolvedValue({ talentId: "T1", steps });
    let fail: (e: Error) => void = () => {};
    api.SaveTalentOnboarding.mockReturnValue(new Promise((_, reject) => { fail = reject; }));
    const notify = renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Alaoui Salma" }));
    const side = await screen.findByRole("complementary", { name: "Intégration" });
    const box = (await within(side).findAllByRole("checkbox"))[0] as HTMLInputElement;
    fireEvent.click(box);
    // Shown before the save answers (a controlled box would spring back).
    expect(box.checked).toBe(true);
    expect(within(side).getByRole("progressbar").getAttribute("aria-valuenow")).toBe("1");
    fail(new Error("hors ligne"));
    await waitFor(() => expect(box.checked).toBe(false));
    expect(notify).toHaveBeenCalled();
  });
});
