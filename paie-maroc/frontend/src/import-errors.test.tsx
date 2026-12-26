import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ChooseBackupToRestore: vi.fn(),
  RestoreDatabase: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));
// The pickers ask file-pick (Go dialog in the app, detached input in a browser).
const picks: (File | null)[] = [];
vi.mock("./file-pick", async (original) => ({
  ...(await original<typeof import("./file-pick")>()),
  pickFile: vi.fn(async () => picks.shift() ?? null),
}));
/** Clicks « Remplacer » and answers the dialog with file (null = cancel). */
const choose = (file: File | null) => {
  picks.push(file);
  fireEvent.click(screen.getByRole("button", { name: /^Remplacer/ }));
};

import { BackupPanel } from "./system-settings";
import { PictureField } from "./picture";
import { LetterheadSection, normalizeLetterhead } from "./letterhead-settings";
import { employeeImportNotice } from "./import-summary";

const OLD_LOGO = "data:image/png;base64,T0xE";
const company = { name: "Atlas", address: "", city: "", ice: "", if: "", rc: "", patente: "", affiliateCnss: "" };

describe("picture upload refused by the server", () => {
  it("shows the reason inline, keeps the previous picture and re-enables the buttons", async () => {
    // A text file renamed logo.png passes the browser's type check; Go sniffs it.
    const onPick = vi.fn(async () => {
      throw new Error("Logo refusé : format d'image non reconnu : le fichier n'est pas une image PNG ou JPEG valide");
    });
    render(<PictureField label="Logo" hint="PNG ou JPEG." src={OLD_LOGO} onPick={onPick} onRemove={vi.fn(async () => {})} />);
    choose(new File(["pas une image"], "logo.png", { type: "image/png" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Logo refusé : format d'image non reconnu");
    expect(onPick).toHaveBeenCalledTimes(1);
    expect(document.querySelector(".picture-preview img")?.getAttribute("src")).toBe(OLD_LOGO);
    await waitFor(() => expect(screen.getByRole("button", { name: "Remplacer" })).toBeEnabled());
    expect(screen.getByRole("button", { name: "Retirer" })).toBeEnabled();
  });

  it("never shows a blank error when the server message is empty", async () => {
    const onPick = vi.fn(async () => {
      throw new Error("");
    });
    render(<PictureField label="Photo" hint="h" src={OLD_LOGO} onPick={onPick} onRemove={vi.fn(async () => {})} />);
    choose(new File(["x"], "p.jpg", { type: "image/jpeg" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent?.trim()).not.toBe("");
  });

  it("does nothing when the file dialog is cancelled (no error, no upload)", async () => {
    const onPick = vi.fn(async () => {});
    render(<PictureField label="Logo" hint="PNG ou JPEG." src={OLD_LOGO} onPick={onPick} onRemove={vi.fn(async () => {})} />);
    choose(null);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onPick).not.toHaveBeenCalled();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByText("PNG ou JPEG.")).toBeInTheDocument();
  });
});

describe("letterhead logo upload", () => {
  function renderSection(normalizeLogo: (dataURL: string) => Promise<string>) {
    const set = vi.fn();
    const notify = vi.fn();
    const value = { ...normalizeLetterhead({}), logoPng: "T0xE" };
    render(
      <LetterheadSection
        value={value}
        set={set}
        company={company}
        readOnly={false}
        normalizeLogo={normalizeLogo}
        normalizeAsset={vi.fn(async () => "")}
        notify={notify}
      />,
    );
    const input = (file: File) => choose(file);
    return { set, notify, input };
  }

  it("reports the server refusal and keeps the previous logo", async () => {
    const normalizeLogo = vi.fn(async () => {
      throw new Error("Logo refusé : image illisible ou tronquée : le fichier est peut-être endommagé");
    });
    const { set, notify, input } = renderSection(normalizeLogo);
    input(new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])], "logo.png", { type: "image/png" }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith("Logo refusé : image illisible ou tronquée : le fichier est peut-être endommagé"));
    expect(set).not.toHaveBeenCalled();
  });

  it("refuses other formats and oversized files before any upload", async () => {
    const normalizeLogo = vi.fn(async () => "x");
    const { notify, input } = renderSection(normalizeLogo);
    input(new File(["x"], "photo.heic", { type: "image/heic" }));
    input(new File([new Uint8Array(2 * 1024 * 1024 + 1)], "big.png", { type: "image/png" }));
    await waitFor(() => expect(notify).toHaveBeenCalledTimes(2));
    for (const [message] of notify.mock.calls) expect(String(message).trim()).not.toBe("");
    expect(normalizeLogo).not.toHaveBeenCalled();
  });

  it("never notifies an empty message", async () => {
    const { notify, input } = renderSection(vi.fn(async () => Promise.reject("")));
    input(new File(["x"], "logo.png", { type: "image/png" }));
    await waitFor(() => expect(notify).toHaveBeenCalled());
    expect(String(notify.mock.calls[0][0]).trim()).not.toBe("");
  });
});

describe("employee CSV import summary", () => {
  it("keeps the counts in the headline and lists every rejected row with its line number", () => {
    const notice = employeeImportNotice({
      imported: 1,
      rejected: 2,
      errors: ["ligne 3: jours invalides", "ligne 4 : guillemet ouvert mais jamais refermé (colonne 5)"],
      warnings: [],
    });
    expect(notice.text).toBe("1 collaborateur(s) importé(s) · 2 rejet(s)");
    expect(notice.items).toEqual([
      { row: 3, reason: "jours invalides", status: "Rejetée" },
      { row: 4, reason: "guillemet ouvert mais jamais refermé (colonne 5)", status: "Rejetée" },
    ]);
    expect(notice.total).toBe(2);
  });

  it("keeps the period, every row (no cut at 5) and the notices of imported rows", () => {
    const errors = Array.from({ length: 8 }, (_, i) => `ligne ${i + 2}: cin invalide`);
    const notice = employeeImportNotice(
      { imported: 0, rejected: 8, errors, warnings: ["ligne 9: matricule EMP-1 déjà présent ligne 2 du fichier"] },
      "2026-10",
    );
    expect(notice.text).toContain("ajoutés à la paie 2026-10");
    expect(notice.items).toHaveLength(9);
    expect(notice.items[7]).toEqual({ row: 9, reason: "cin invalide", status: "Rejetée" });
    expect(notice.items[8]).toEqual({ row: 9, reason: "matricule EMP-1 déjà présent ligne 2 du fichier", status: "Importée, à vérifier" });
  });

  it("counts the rejected rows the server did not list (lists capped at 100)", () => {
    const errors = Array.from({ length: 100 }, (_, i) => `ligne ${i + 2}: cin invalide`);
    expect(employeeImportNotice({ imported: 0, rejected: 140, errors, warnings: null }).total).toBe(140);
  });

  it("handles a result without lists (null from Go)", () => {
    expect(employeeImportNotice({ imported: 3, rejected: 0, errors: null, warnings: null })).toEqual({
      text: "3 collaborateur(s) importé(s) · 0 rejet(s)",
      items: [],
      total: 0,
    });
  });
});

describe("backup restore: choosing the file", () => {
  it("stays silent when the dialog is cancelled and shows a refused file's reason", async () => {
    api.ChooseBackupToRestore.mockRejectedValueOnce("restauration annulée");
    render(<BackupPanel isAdmin />);
    const choose = screen.getByRole("button", { name: "Restaurer une sauvegarde…" });
    fireEvent.click(choose);
    await waitFor(() => expect(api.ChooseBackupToRestore).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(choose).toBeEnabled());
    expect(screen.queryByRole("status")).toBeNull();

    api.ChooseBackupToRestore.mockRejectedValueOnce("ce fichier n'est pas une sauvegarde Radex Paie & RH");
    fireEvent.click(choose);
    expect(await screen.findByRole("status")).toHaveTextContent("ce fichier n'est pas une sauvegarde Radex Paie & RH");
    expect(choose).toBeEnabled();
    expect(api.RestoreDatabase).not.toHaveBeenCalled();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });
});
