import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  GetDatabaseStatus: vi.fn(),
  InstallDatabaseService: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { DatabaseStatusPanel } from "./system-settings";

const base = {
  engine: "PostgreSQL 17.12",
  supervisor: "processus en arrière-plan",
  port: 54329,
  dataDir: "C:\\ProgramData\\RadexPaieRH\\postgres\\pgdata",
  legacyFile: "",
  health: { state: "ok", message: "PostgreSQL répond.", restarts: 0 },
};

beforeEach(() => {
  vi.clearAllMocks();
});

describe("Paramètres › Base de données", () => {
  it("offers the Windows service to install when PostgreSQL runs as the user's process", async () => {
    api.GetDatabaseStatus.mockResolvedValue({ ...base, serviceInstallable: true });
    api.InstallDatabaseService.mockResolvedValue({ ...base, supervisor: "service Windows RadexPaieRHDB", serviceInstallable: false });
    render(<DatabaseStatusPanel isAdmin />);
    const button = await screen.findByRole("button", { name: "Installer le service Windows (administrateur)" });
    expect(screen.getByText("PostgreSQL répond.")).toBeVisible();
    fireEvent.click(button);
    await waitFor(() => expect(api.InstallDatabaseService).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(/Service Windows installé/)).toBeVisible();
    expect(screen.queryByRole("button", { name: /Installer le service Windows/ })).toBeNull();
    expect(screen.getByText("service Windows RadexPaieRHDB")).toBeVisible();
  });

  it("shows the French error when the elevation is refused or times out", async () => {
    api.GetDatabaseStatus.mockResolvedValue({ ...base, serviceInstallable: true });
    api.InstallDatabaseService.mockRejectedValue("installation du service Windows: demande d'autorisation administrateur sans réponse après 90 s");
    render(<DatabaseStatusPanel isAdmin />);
    fireEvent.click(await screen.findByRole("button", { name: "Installer le service Windows (administrateur)" }));
    expect(await screen.findByText(/sans réponse après 90 s/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Installer le service Windows (administrateur)" })).toBeEnabled();
  });

  it("hides the button when the service already runs the cluster", async () => {
    api.GetDatabaseStatus.mockResolvedValue({ ...base, supervisor: "service Windows RadexPaieRHDB", serviceInstallable: false });
    render(<DatabaseStatusPanel isAdmin />);
    expect(await screen.findByText("service Windows RadexPaieRHDB")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Installer le service Windows/ })).toBeNull();
  });
});
