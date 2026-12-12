import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

// SitesPage only calls the backend in the desktop app (window.go present when
// App.tsx is evaluated).
vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
});

const refusal = "Ce site a encore 2 salarié(s) : déplacez-les ou supprimez-les d'abord.";
const deleteSite = vi.hoisted(() => vi.fn());

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  DeleteSite: deleteSite,
}));

const { SitesPage } = await import("./App");

const site = {
  id: "SITE-02",
  name: "Agadir",
  address: "",
  cnssAffiliate: "",
  rib: "",
  isLocal: false,
  syncEndpoint: "",
  syncToken: "",
  useWireGuard: false,
  enabled: true,
  lastSyncAt: "",
  lastSyncStatus: "never",
};

describe("site deletion", () => {
  it("shows the backend refusal when the site still has employees", async () => {
    deleteSite.mockRejectedValueOnce(refusal);
    const notify = vi.fn();
    const reload = vi.fn(async () => {});
    render(<SitesPage sites={[site]} reload={reload} notify={notify} />);
    await userEvent.click(screen.getByRole("button", { name: "Supprimer Agadir" }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith(refusal));
    expect(deleteSite).toHaveBeenCalledWith("SITE-02");
    expect(reload).not.toHaveBeenCalled();
    expect(notify).not.toHaveBeenCalledWith("Site SITE-02 supprimé.");
  });
});
