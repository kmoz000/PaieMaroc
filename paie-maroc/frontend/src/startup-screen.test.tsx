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
});
