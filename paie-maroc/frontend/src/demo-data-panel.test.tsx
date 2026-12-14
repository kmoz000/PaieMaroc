import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ListEmployees: vi.fn(),
  LoadDemoData: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { DemoDataPanel } from "./system-settings";

beforeEach(() => vi.clearAllMocks());

describe("Paramètres › Données de démonstration", () => {
  it("is disabled once at least one collaborateur exists", async () => {
    api.ListEmployees.mockResolvedValue({ items: [{ id: "E001" }], nextCursor: "", total: 1 });
    render(<DemoDataPanel isAdmin />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Installer les données" })).toBeDisabled());
    expect(screen.getByText(/des collaborateurs existent déjà/)).toBeVisible();
    expect(api.ListEmployees).toHaveBeenCalledWith("", "", 1);
  });

  it("stays available on an empty base", async () => {
    api.ListEmployees.mockResolvedValue({ items: [], nextCursor: "", total: 0 });
    render(<DemoDataPanel isAdmin />);
    await waitFor(() => expect(api.ListEmployees).toHaveBeenCalled());
    expect(screen.getByRole("button", { name: "Installer les données" })).toBeEnabled();
    expect(screen.queryByText(/des collaborateurs existent déjà/)).toBeNull();
  });
});
