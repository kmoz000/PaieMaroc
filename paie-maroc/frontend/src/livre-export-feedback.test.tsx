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
});

const click = async (behaviour: () => unknown) => {
  api.SaveLivrePDF.mockImplementation(behaviour);
  const notify = vi.fn();
  const { unmount } = render(<LivreExportActions period="2026-10" notify={notify} />);
  fireEvent.click(screen.getByRole("button", { name: "Livre de paie (PDF)" }));
  await waitFor(() => expect(notify).toHaveBeenCalled());
  unmount();
  return String(notify.mock.calls[0][0]);
};

// Every click on « Livre de paie (PDF) » ends in a visible, non-empty message:
// a binding that throws synchronously, rejects with an Error, with an empty
// string or with nothing, or resolves with employees left out.
describe("Livre de paie export feedback", () => {
  it("shows a message whatever the binding does", async () => {
    expect(
      await click(() => {
        throw new Error("aucun salarié dans cette période");
      }),
    ).toContain("aucun salarié");
    expect(await click(() => Promise.reject(new Error("aucun salarié calculable : corrigez E1 (cin) : CIN invalide")))).toContain(
      "aucun salarié calculable",
    );
    for (const reason of ["", undefined, null]) {
      const message = await click(() => Promise.reject(reason));
      expect(message.trim(), `reject(${JSON.stringify(reason)})`).not.toBe("");
      expect(message).not.toMatch(/^(undefined|null)$/);
    }
    const left = await click(() =>
      Promise.resolve({
        path: "/tmp/Livre.pdf",
        warnings: [{ employeeId: "E7", employee: "سعيد", field: "cin", message: "CIN invalide", action: "salarié exclu" }],
      }),
    );
    expect(left).toContain("/tmp/Livre.pdf");
    expect(left).toContain("1 point(s) à vérifier");
    expect(left).toContain("E7");
  });
});

describe("settleExport with a reason-less rejection", () => {
  it("gives an error outcome with a readable detail", async () => {
    const { settleExport } = await import("./export-feedback");
    for (const reason of [undefined, null, ""]) {
      const outcome = await settleExport(() => Promise.reject(reason), () => ({ title: "ok" }));
      expect(outcome.tone).toBe("error");
      expect(outcome.detail ?? "").not.toMatch(/^(|undefined|null)$/);
    }
  });
});
