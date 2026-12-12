import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  SaveLivrePDF: vi.fn(),
  PrintLivre: vi.fn(),
  RenderLivrePDF: vi.fn(),
  ListDocumentPrinters: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", () => api);
vi.mock("../wailsjs/runtime/runtime", () => ({ Environment: () => Promise.resolve({ platform: "darwin" }) }));

import { LivreExportActions } from "./livre-export";

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go: unknown }).go = {};
  api.SaveLivrePDF.mockResolvedValue({ path: "/tmp/Livre_de_paie_2026-10.pdf" });
  api.PrintLivre.mockResolvedValue(undefined);
  api.ListDocumentPrinters.mockResolvedValue({ printers: [{ name: "Bureau", systemDefault: true, storedDefault: false }], defaultPrinter: "", configured: false });
});

describe("Livre de paie export", () => {
  it("saves the backend PDF instead of window.print()", async () => {
    const print = vi.spyOn(window, "print").mockImplementation(() => undefined);
    const notify = vi.fn();
    render(<LivreExportActions period="2026-10" notify={notify} />);
    fireEvent.click(screen.getByRole("button", { name: "Livre de paie (PDF)" }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith("Livre de paie enregistré : /tmp/Livre_de_paie_2026-10.pdf"));
    expect(api.SaveLivrePDF).toHaveBeenCalledWith("2026-10");
    expect(print).not.toHaveBeenCalled();
  });

  it("prints on the chosen printer (PDF to CUPS on macOS)", async () => {
    const notify = vi.fn();
    render(<LivreExportActions period="2026-10" notify={notify} />);
    fireEvent.click(screen.getByRole("button", { name: /Imprimer le Livre de paie/ }));
    const confirm = await screen.findByRole("button", { name: /^Imprimer$/ });
    await waitFor(() => expect(confirm).toBeEnabled());
    fireEvent.click(confirm);
    await waitFor(() => expect(api.PrintLivre).toHaveBeenCalledWith("2026-10", { printer: "Bureau", copies: 1, pageImages: [] }));
    expect(notify).toHaveBeenCalledWith("Livre de paie 2026-10 envoyé à Bureau.");
  });
});
