import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ListDocumentTemplates: vi.fn(),
  SaveDocumentTemplate: vi.fn(),
  DeleteDocumentTemplate: vi.fn(),
  CheckDocumentTemplate: vi.fn(),
  ListDocumentTemplateHistory: vi.fn(),
  ListEmployees: vi.fn(),
  GetCompanySettings: vi.fn(),
  GetLetterhead: vi.fn(),
  PreviewHRDocumentPDF: vi.fn(),
  SaveTemplatePreviewPDF: vi.fn(),
  DefaultDocumentTemplate: vi.fn(),
  ListPeriods: vi.fn(),
  RenderPayslipsPDF: vi.fn(),
}));
vi.mock("../../wailsjs/go/main/App", () => api);
vi.mock("./pdf-preview", () => ({ default: ({ pdfBase64 }: { pdfBase64: string }) => <div data-testid="pdf-preview">{pdfBase64}</div> }));

import TemplateWorkspace from "./editor";
import { DialogHost } from "../ui-dialogs";

const page = { marginTop: 0, marginRight: 0, marginBottom: 0, marginLeft: 0, landscape: false, hideHeader: false, hideFooter: false, fontFamily: "Helvetica", fontSize: 11, lineHeight: 1.35 };
const placeholders = [
  { key: "salarie.nom", label: "Nom (majuscules)", example: "EL AMRANI", category: "Salarié", block: false },
  { key: "bloc_signature", label: "Bloc signature", example: "", category: "Document", block: true },
];

function catalog(body = "<p>Bonjour</p>") {
  return {
    templates: [
      { id: "attestation_travail", title: "Attestation de travail", body, format: "html", page, needsExitDate: false, builtin: true, modified: true },
      { id: "ordre_mission", title: "Ordre de mission", body: "<p>Mission</p>", format: "html", page, needsExitDate: false, builtin: false, modified: false },
    ],
    placeholders,
    fonts: ["Arial", "Helvetica", "Times New Roman", "Georgia", "Courier New"],
  };
}

beforeAll(() => {
  // ProseMirror needs a few layout APIs jsdom lacks.
  const rect = () => ({ x: 0, y: 0, top: 0, left: 0, bottom: 0, right: 0, width: 0, height: 0, toJSON: () => ({}) }) as DOMRect;
  Range.prototype.getBoundingClientRect = rect;
  Range.prototype.getClientRects = () => ({ length: 0, item: () => null, [Symbol.iterator]: [][Symbol.iterator] }) as unknown as DOMRectList;
  document.elementFromPoint = () => null;
});

beforeEach(() => {
  (window as unknown as { go: unknown }).go = {};
  localStorage.clear();
  Object.values(api).forEach((fn) => fn.mockReset());
  api.ListDocumentTemplates.mockResolvedValue(catalog());
  api.SaveDocumentTemplate.mockImplementation(async (t) => ({ ...t, modified: true }));
  api.DeleteDocumentTemplate.mockResolvedValue(undefined);
  api.CheckDocumentTemplate.mockResolvedValue([]);
  api.ListEmployees.mockResolvedValue({ items: [{ id: "E1", firstName: "Sara", lastName: "Bennani" }], nextCursor: "", total: 1 });
  api.GetCompanySettings.mockResolvedValue({ name: "Valoris SARL", address: "1 rue X", city: "Casablanca", ice: "", if: "", rc: "", patente: "", affiliateCnss: "" });
  api.ListPeriods.mockResolvedValue([{ period: "2026-11" }, { period: "2026-10" }]);
  api.RenderPayslipsPDF.mockResolvedValue({ name: "Bulletin.pdf", title: "", pdfBase64: "UERG", pages: 1 });
  api.GetLetterhead.mockResolvedValue({ logoPng: "", logoPosition: "left", tagline: "", legalForm: "SARL", capital: "", phone: "", email: "", website: "", footerLine: "", hideFooter: false });
});

afterEach(() => {
  vi.restoreAllMocks();
  delete (window as unknown as { go?: unknown }).go;
});

async function ready() {
  render(<><TemplateWorkspace isAdmin /><DialogHost /></>);
  await screen.findByRole("button", { name: /Ordre de mission/ });
  await waitFor(() => expect(document.querySelector(".wd-doc")?.textContent).toContain("Bonjour"));
}

describe("TemplateWorkspace", () => {
  it("lists the built-in payslip as a read-only model previewed with the latest month", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Bulletin de paie (modèle intégré)" }));
    expect(await screen.findByTestId("pdf-preview")).toHaveTextContent("UERG");
    expect(api.RenderPayslipsPDF).toHaveBeenCalledTimes(1);
    expect(api.RenderPayslipsPDF).toHaveBeenCalledWith({ period: "2026-11", employeeIds: ["E1"], zip: false });
    expect(screen.getByText("Lecture seule")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Dupliquer" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Renommer" })).not.toBeInTheDocument();
    expect(api.SaveDocumentTemplate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /Attestation de travail/ }));
    await waitFor(() => expect(screen.queryByTestId("pdf-preview")).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: "Dupliquer" })).toBeInTheDocument();
    expect(document.querySelector(".wd-doc")?.textContent).toContain("Bonjour");
  });

  it("explains an empty built-in payslip preview when no month exists", async () => {
    api.ListPeriods.mockResolvedValue([]);
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Bulletin de paie (modèle intégré)" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Aucun mois de paie");
    expect(api.RenderPayslipsPDF).not.toHaveBeenCalled();
  });

  it("loads the template list with the « Modifié » badge", async () => {
    await ready();
    expect(screen.getByRole("button", { name: /Attestation de travail/ })).toHaveTextContent("Modifié");
    expect(screen.getByText("Modèles standard")).toBeInTheDocument();
    expect(screen.getByText("Mes modèles")).toBeInTheDocument();
  });

  it("inserts a placeholder chip and saves it as HTML", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: /Nom \(majuscules\)/ }));
    await waitFor(() => expect(document.querySelector(".wd-doc [data-chip-key='salarie.nom']")).not.toBeNull());
    expect(document.querySelector(".wd-doc [data-chip-key='salarie.nom']")).toHaveTextContent("Nom (majuscules)");
    const save = screen.getByRole("button", { name: "Enregistrer" });
    await waitFor(() => expect(save).toBeEnabled());
    fireEvent.click(save);
    await waitFor(() => expect(api.SaveDocumentTemplate).toHaveBeenCalledTimes(1));
    const saved = api.SaveDocumentTemplate.mock.calls[0][0];
    expect(saved.format).toBe("html");
    expect(saved.id).toBe("attestation_travail");
    expect(saved.body).toContain('<span data-placeholder="salarie.nom">{{salarie.nom}}</span>');
    expect(saved.body).not.toMatch(/contenteditable|class=|colgroup/);
    expect(await screen.findByText("Modèle enregistré.")).toBeInTheDocument();
  });

  it("inserts block placeholders in their own paragraph", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Champs" }));
    fireEvent.click(await screen.findByRole("button", { name: "Bloc signature" }));
    fireEvent.click(await screen.findByRole("button", { name: "Enregistrer" }));
    await waitFor(() => expect(api.SaveDocumentTemplate).toHaveBeenCalled());
    expect(api.SaveDocumentTemplate.mock.calls[0][0].body).toMatch(/<p><span data-placeholder="bloc_signature">\{\{bloc_signature\}\}<\/span><\/p>/);
  });

  it("resets a modified built-in after confirmation", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Rétablir le modèle par défaut" }));
    fireEvent.click(await screen.findByRole("button", { name: "Rétablir" }));
    await waitFor(() => expect(api.DeleteDocumentTemplate).toHaveBeenCalledWith("attestation_travail"));
    expect(api.ListDocumentTemplates).toHaveBeenCalledTimes(2);
  });

  it("does not reset when the confirmation is refused", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Rétablir le modèle par défaut" }));
    fireEvent.click(await screen.findByRole("button", { name: "Annuler" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(api.DeleteDocumentTemplate).not.toHaveBeenCalled();
  });

  it("flags unknown placeholders on chips and in the checks panel", async () => {
    api.ListDocumentTemplates.mockResolvedValue(catalog('<p>Bonjour <span data-placeholder="salarie.inconnu">{{salarie.inconnu}}</span> {{salarie.nom}}</p>'));
    await ready();
    await waitFor(() => expect(document.querySelector(".wd-chip-unknown")).not.toBeNull());
    expect(document.querySelector(".wd-chip-unknown")).toHaveTextContent("{{salarie.inconnu}}");
    // Legacy {{key}} text became a known chip.
    expect(document.querySelector("[data-chip-key='salarie.nom']")).toHaveTextContent("Nom (majuscules)");
    fireEvent.click(screen.getByRole("tab", { name: /Vérification/ }));
    expect(await screen.findByRole("button", { name: "Champ inconnu : {{salarie.inconnu}}" })).toBeInTheDocument();
  });

  it("is read-only for non-admins", async () => {
    render(<TemplateWorkspace isAdmin={false} />);
    await screen.findByRole("button", { name: /Ordre de mission/ });
    expect(screen.getByRole("button", { name: "Enregistrer" })).toBeDisabled();
    expect(screen.getByRole("button", { name: /Gras/ })).toBeDisabled();
    await waitFor(() => expect(document.querySelector(".wd-doc")?.getAttribute("contenteditable")).toBe("false"));
  });
});
