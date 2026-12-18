import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  RenderHRDocumentPDF: vi.fn(),
  GenerateHRDocument: vi.fn(),
  SaveHRDocumentPDF: vi.fn(),
  PrintHRDocument: vi.fn(),
  ListDocumentPrinters: vi.fn(),
  ListEmployees: vi.fn(),
  ComputeSTC: vi.fn(),
  GetLeaveBalance: vi.fn(),
  SavePayslipsPDF: vi.fn(),
  PrintPayslips: vi.fn(),
  RenderPayslipsPDF: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", () => api);
vi.mock("../wailsjs/runtime/runtime", () => ({ Environment: () => Promise.resolve({ platform: "darwin" }) }));
vi.mock("./pdf-render", () => ({
  getDocument: () => ({ promise: Promise.resolve({ numPages: 0 }), destroy: () => Promise.resolve() }),
}));

import HRDocumentsPage from "./hr-documents";
import { PayslipExportActions } from "./payslip";
import { friendlyError } from "./document-output";

const employee = {
  id: "E1", firstName: "Aïcha", lastName: "Bennani", cin: "JM1", cnss: "1", rib: "", daysWorked: 26, dependants: 0,
  grossCentimes: 900000, exemptCentimes: 0, advanceCentimes: 0, hireDate: "2019-01-01",
};
const pdf = { name: "Attestation_travail_BENNANI_Aicha_2026-12-12.pdf", title: "Attestation de travail", pdfBase64: "JVBERi0=", pages: 1 };

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go: unknown }).go = {};
  api.ListEmployees.mockResolvedValue({ items: [employee], nextCursor: "" });
  api.RenderHRDocumentPDF.mockResolvedValue(pdf);
  api.GenerateHRDocument.mockResolvedValue({ title: "Attestation de travail", html: "<!doctype html><html><head></head><body>ok</body></html>" });
  api.SaveHRDocumentPDF.mockResolvedValue({ path: "/tmp/a.pdf" });
  api.PrintHRDocument.mockResolvedValue(undefined);
  api.ListDocumentPrinters.mockResolvedValue({ printers: [{ name: "Bureau", systemDefault: true, storedDefault: false }], defaultPrinter: "", configured: false });
  api.SavePayslipsPDF.mockResolvedValue({ path: "/tmp/b.zip" });
  api.PrintPayslips.mockResolvedValue(undefined);
});

async function generateAttestation(notify = vi.fn()) {
  render(<HRDocumentsPage employees={[employee as never]} notify={notify} />);
  // Employee picker: type, then choose the match under the field.
  const picker = screen.getByRole("combobox", { name: /Rechercher un collaborateur/ });
  fireEvent.focus(picker);
  fireEvent.change(picker, { target: { value: "Bennani" } });
  fireEvent.mouseDown(await screen.findByRole("option", { name: /Bennani Aïcha/ }));
  fireEvent.change(screen.getByLabelText(/Signataire/), { target: { value: "Karim Benali" } });
  fireEvent.click(screen.getByRole("button", { name: "Générer" }));
  await waitFor(() => expect(api.RenderHRDocumentPDF).toHaveBeenCalled());
  return notify;
}

describe("HR document export", () => {
  it("saves the generated document as PDF through the backend", async () => {
    const notify = await generateAttestation();
    fireEvent.click(await screen.findByRole("button", { name: "Enregistrer en PDF" }));
    await waitFor(() => expect(api.SaveHRDocumentPDF).toHaveBeenCalledWith(expect.objectContaining({ kind: "attestation_travail", employeeId: "E1" })));
    await waitFor(() => expect(notify).toHaveBeenCalledWith("PDF enregistré : /tmp/a.pdf"));
  });

  it("prints on the chosen printer with copies (PDF to CUPS outside Windows)", async () => {
    await generateAttestation();
    fireEvent.click(await screen.findByRole("button", { name: "Imprimer…" }));
    const copies = await screen.findByLabelText("Exemplaires");
    fireEvent.change(copies, { target: { value: "2" } });
    await waitFor(() => expect(screen.getByRole("option", { name: /Bureau/, hidden: true })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Imprimer" }));
    await waitFor(() =>
      expect(api.PrintHRDocument).toHaveBeenCalledWith(
        expect.objectContaining({ employeeId: "E1" }),
        { printer: "Bureau", copies: 2, pageImages: [] },
      ),
    );
  });
});

describe("payslip export", () => {
  it("saves one payslip, the month as one PDF or as a ZIP", async () => {
    const notify = vi.fn();
    const { unmount } = render(<PayslipExportActions period="2026-11" employeeIds={["E1"]} notify={notify} />);
    fireEvent.click(screen.getByRole("button", { name: "Enregistrer en PDF" }));
    await waitFor(() => expect(api.SavePayslipsPDF).toHaveBeenCalledWith({ period: "2026-11", employeeIds: ["E1"], zip: false }));
    unmount();
    render(<PayslipExportActions period="2026-11" notify={notify} />);
    fireEvent.click(screen.getByRole("button", { name: "Bulletins (ZIP)" }));
    await waitFor(() => expect(api.SavePayslipsPDF).toHaveBeenCalledWith({ period: "2026-11", employeeIds: [], zip: true }));
  });

  it("prints the month's payslips", async () => {
    render(<PayslipExportActions period="2026-11" notify={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Imprimer les bulletins…" }));
    await waitFor(() => expect(screen.getByRole("option", { name: /Bureau/, hidden: true })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Imprimer" }));
    await waitFor(() =>
      expect(api.PrintPayslips).toHaveBeenCalledWith({ period: "2026-11", employeeIds: [], zip: false }, { printer: "Bureau", copies: 1, pageImages: [] }),
    );
  });

  it("saves and prints a part-month payslip with its day range", async () => {
    render(<PayslipExportActions period="2026-12" employeeIds={["E1"]} notify={vi.fn()} startDay={16} endDay={31} />);
    fireEvent.click(screen.getByRole("button", { name: "Enregistrer en PDF" }));
    await waitFor(() =>
      expect(api.SavePayslipsPDF).toHaveBeenCalledWith({ period: "2026-12", employeeIds: ["E1"], zip: false, startDay: 16, endDay: 31 }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Imprimer…" }));
    await waitFor(() => expect(screen.getByRole("option", { name: /Bureau/, hidden: true })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Imprimer" }));
    await waitFor(() =>
      expect(api.PrintPayslips).toHaveBeenCalledWith(
        { period: "2026-12", employeeIds: ["E1"], zip: false, startDay: 16, endDay: 31 },
        { printer: "Bureau", copies: 1, pageImages: [] },
      ),
    );
  });

  it("points permission errors to the system permissions panel", () => {
    expect(friendlyError(new Error("open /Users/x/Documents/a.pdf: operation not permitted"))).toMatch(/Autorisations système/);
  });
});
