import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { StartupScreen, type StartupStatus } from "./startup-screen";

function fakeApi(sequence: StartupStatus[]) {
  let index = 0;
  return {
    status: vi.fn(async () => sequence[Math.min(index++, sequence.length - 1)]),
    retry: vi.fn(async () => ({})),
    repair: vi.fn(async () => ({})),
    diagnostic: vi.fn(async () => "diagnostic text"),
    copy: vi.fn(async () => true),
  };
}

describe("StartupScreen", () => {
  it("shows the phase and percentage, then calls onReady", async () => {
    const api = fakeApi([
      { phase: "extraction", percent: 30, message: "Installation de PostgreSQL… 50 %", attempt: 1 },
      { phase: "pret", percent: 100, message: "Prêt.", attempt: 1 },
    ]);
    const onReady = vi.fn();
    render(<StartupScreen onReady={onReady} api={api} pollMs={5} />);
    expect(await screen.findByText(/Installation de PostgreSQL… 50 %/)).toBeTruthy();
    await waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
  });

  it("never leaves a dead window on failure: retry, repair and copy diagnostic", async () => {
    const api = fakeApi([
      { phase: "erreur", percent: 80, message: "x", error: "Espace disque insuffisant", code: "PG_DISK_FULL", attempt: 1 },
    ]);
    render(<StartupScreen onReady={vi.fn()} api={api} pollMs={5} />);
    expect(await screen.findByText("Espace disque insuffisant")).toBeTruthy();
    expect(screen.getByText(/PG_DISK_FULL/)).toBeTruthy();
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Réessayer" }));
    expect(api.retry).toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Réparer la base" }));
    expect(api.repair).toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Copier le diagnostic" }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith("diagnostic text"));
    expect(await screen.findByText(/Diagnostic copié/)).toBeTruthy();
  });

  it("sets the base aside and restores the latest snapshot only after an explicit confirmation", async () => {
    const snapshot = {
      name: "snapshot-20261213-090000-quotidien.paiebak",
      reason: "Snapshot quotidien",
      createdAt: "2026-12-13T09:00:00Z",
      employees: 12,
      periods: 3,
      lastMonth: "2026-11",
      dir: "/data/snapshots",
      emptyDatabase: false,
    };
    const api = {
      ...fakeApi([{ phase: "erreur", percent: 80, message: "x", error: "PostgreSQL ne répond pas", attempt: 3 }]),
      restorable: vi.fn(async () => snapshot),
      rescue: vi.fn(async () => ({})),
    };
    render(<StartupScreen onReady={vi.fn()} api={api} pollMs={5} />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /Mettre la base de côté et restaurer le dernier snapshot/ }));
    expect(screen.getByText(/jamais supprimée/)).toBeTruthy();
    const start = screen.getByRole("button", { name: "Mettre de côté et restaurer" });
    expect((start as HTMLButtonElement).disabled).toBe(true);
    await user.click(start);
    expect(api.rescue).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: /J’ai compris/ }));
    await user.click(screen.getByRole("button", { name: "Mettre de côté et restaurer" }));
    await waitFor(() => expect(api.rescue).toHaveBeenCalledWith(snapshot.name));
  });

  it("offers no rescue without a verified snapshot", async () => {
    const api = {
      ...fakeApi([{ phase: "erreur", percent: 80, message: "x", error: "PostgreSQL ne répond pas", attempt: 3 }]),
      restorable: vi.fn(async () => null),
      rescue: vi.fn(async () => ({})),
    };
    render(<StartupScreen onReady={vi.fn()} api={api} pollMs={5} />);
    expect(await screen.findByText("PostgreSQL ne répond pas")).toBeTruthy();
    await waitFor(() => expect(api.restorable).toHaveBeenCalled());
    expect(screen.queryByRole("button", { name: /Mettre la base de côté/ })).toBeNull();
  });
});
