import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  GetDatabaseStatus: vi.fn(),
  RemoveLegacyDatabaseServices: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { DatabaseStatusPanel } from "./system-settings";

const base = {
  engine: "PostgreSQL 17.12",
  supervisor: "processus en arrière-plan",
  port: 54329,
  dataDir: "C:\\Users\\argon\\AppData\\Local\\RadexPaieRH\\postgres\\pgdata",
  legacyServices: [],
  legacyFile: "",
  health: { state: "ok", message: "PostgreSQL répond.", restarts: 0 },
};

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go?: unknown }).go = {};
});

afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

describe("Paramètres › Base de données outside the desktop app", () => {
  it("renders in the browser demo without calling the (missing) Wails binding", () => {
    delete (window as unknown as { go?: unknown }).go;
    api.GetDatabaseStatus.mockImplementation(() => {
      throw new TypeError("Cannot read properties of undefined (reading 'main')");
    });
    render(<DatabaseStatusPanel isAdmin />);
    expect(screen.getByText("Base de données")).toBeVisible();
    expect(api.GetDatabaseStatus).not.toHaveBeenCalled();
  });
});

describe("Paramètres › Base de données", () => {
  it("never offers to install a Windows service: each account runs its own private database", async () => {
    api.GetDatabaseStatus.mockResolvedValue(base);
    render(<DatabaseStatusPanel isAdmin />);
    expect(await screen.findByText("PostgreSQL répond.")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Installer le service Windows/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Retirer l’ancien service/ })).toBeNull();
    expect(screen.getByText(/chaque compte a sa propre base privée/)).toBeVisible();
  });

  it("offers a one-time removal of the old Windows service, elevated only on click", async () => {
    api.GetDatabaseStatus.mockResolvedValue({ ...base, legacyServices: ["RadexPaieRHDB"] });
    api.RemoveLegacyDatabaseServices.mockResolvedValue({ ...base, legacyServices: [] });
    render(<DatabaseStatusPanel isAdmin />);
    const button = await screen.findByRole("button", { name: "Retirer l’ancien service Windows (administrateur)" });
    expect(api.RemoveLegacyDatabaseServices).not.toHaveBeenCalled();
    fireEvent.click(button);
    await waitFor(() => expect(api.RemoveLegacyDatabaseServices).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(/Ancien service Windows retiré/)).toBeVisible();
    expect(screen.queryByRole("button", { name: /Retirer l’ancien service/ })).toBeNull();
  });

  it("shows the French error when the elevation is refused or times out", async () => {
    api.GetDatabaseStatus.mockResolvedValue({ ...base, legacyServices: ["PaieMarocDB"] });
    api.RemoveLegacyDatabaseServices.mockRejectedValue("ancien service Windows: demande d'autorisation administrateur sans réponse après 90 s : ancien service conservé");
    render(<DatabaseStatusPanel isAdmin />);
    fireEvent.click(await screen.findByRole("button", { name: "Retirer l’ancien service Windows (administrateur)" }));
    expect(await screen.findByText(/sans réponse après 90 s/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Retirer l’ancien service Windows (administrateur)" })).toBeEnabled();
  });

  it("explains that the machine's data belongs to another Windows account", async () => {
    api.GetDatabaseStatus.mockResolvedValue({
      ...base,
      notice: { kind: "autre-compte", title: "Les données existantes appartiennent à un autre compte Windows", message: "Une base vide et privée a été créée pour votre compte." },
    });
    render(<DatabaseStatusPanel isAdmin />);
    expect(await screen.findByText("Les données existantes appartiennent à un autre compte Windows")).toBeVisible();
    expect(screen.getByText(/base vide et privée/)).toBeVisible();
  });
});
