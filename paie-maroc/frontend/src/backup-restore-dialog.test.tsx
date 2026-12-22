import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ChooseBackupToRestore: vi.fn(),
  RestoreDatabase: vi.fn(),
  GetSnapshotStatus: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { BackupPanel } from "./system-settings";

const info = {
  employees: 70, periods: 1, lastMonth: "2026-12", createdAt: "2026-12-19T12:28:40Z",
  users: ["hicham"], lastMonthStatus: "draft", navette: 510,
};

beforeEach(() => {
  vi.clearAllMocks();
  api.GetSnapshotStatus.mockResolvedValue({ snapshots: [], limitBytes: 0, usedBytes: 0 });
});

async function choose(candidate: object) {
  api.ChooseBackupToRestore.mockResolvedValue(candidate);
  render(<BackupPanel isAdmin />);
  fireEvent.click(screen.getByRole("button", { name: "Restaurer une sauvegarde…" }));
  return screen.findByRole("alertdialog");
}

describe("Paramètres › Sauvegardes › Restaurer", () => {
  it("shows what tells two backups apart before restoring", async () => {
    const dialog = await choose({ path: "/Users/x/Downloads/RadexPaieRH-sauvegarde-2026-12-19.paiebak", info });
    const box = within(dialog);
    expect(box.getByText("RadexPaieRH-sauvegarde-2026-12-19.paiebak")).toBeVisible();
    expect(box.getByText("hicham")).toBeVisible();
    expect(box.getByText("510")).toBeVisible();
    expect(box.getByText("2026-12 (ouvert)")).toBeVisible();
    expect(box.getByRole("button", { name: "Restaurer" })).toBeEnabled();
  });

  it("warns and disables the restore while this poste is in a sync group", async () => {
    const dialog = await choose({
      path: "/tmp/b.paiebak", info: { ...info, users: null },
      group: { room: "6effa9f0", label: "NOBI-HOTELS", joinPending: true },
    });
    const box = within(dialog);
    expect(box.getByRole("alert")).toHaveTextContent("NOBI-HOTELS (adhésion en attente)");
    expect(box.getByRole("alert")).toHaveTextContent("Quittez d'abord le groupe");
    expect(box.getByRole("button", { name: "Restaurer" })).toBeDisabled();
    fireEvent.click(box.getByRole("button", { name: "Restaurer" }));
    expect(api.RestoreDatabase).not.toHaveBeenCalled();
  });
});
