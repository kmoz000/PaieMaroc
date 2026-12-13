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
const saveSite = vi.hoisted(() => vi.fn(async (site: unknown) => site));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  DeleteSite: deleteSite,
  SaveSite: saveSite,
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
  color: "#1E5AA8",
  tokenCheckedAt: "",
  tokenCheckStatus: "",
  hasSyncToken: false,
};
const main = { ...site, id: "SITE-01", name: "Siège", isLocal: true, color: "#02522A" };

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

describe("site colours", () => {
  it("frames each site card with its colour", () => {
    const { container } = render(<SitesPage sites={[main, site]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    const rows = container.querySelectorAll<HTMLElement>(".site-row");
    expect(rows).toHaveLength(2);
    expect(rows[1].style.getPropertyValue("--site-color")).toBe("#1E5AA8");
  });

  it("pre-selects the first free palette colour for a new site and sends it", async () => {
    saveSite.mockClear();
    render(<SitesPage sites={[main, site]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    // Green and blue are taken: orange is next, as the server would assign.
    expect(screen.getByRole("radio", { name: "Orange" })).toBeChecked();
    expect(screen.getByRole("radio", { name: /Bleu \(déjà utilisée par Agadir\)/ })).not.toBeChecked();
    await userEvent.type(screen.getByLabelText("Code site"), "site-03");
    await userEvent.type(screen.getByLabelText("Nom du site"), "Fès");
    await userEvent.click(screen.getByRole("radio", { name: "Violet" }));
    await userEvent.click(screen.getByRole("button", { name: "Enregistrer le site" }));
    await waitFor(() => expect(saveSite).toHaveBeenCalled());
    expect(saveSite.mock.calls[0][0]).toMatchObject({ id: "SITE-03", name: "Fès", color: "#5B3FA6" });
  });

  it("« Modifier » loads the site with its colour and never its token", async () => {
    saveSite.mockClear();
    render(<SitesPage sites={[main, { ...site, syncToken: "secret" }]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Modifier Agadir" }));
    expect(screen.getByLabelText("Nom du site")).toHaveValue("Agadir");
    expect(screen.getByRole("radio", { name: "Bleu" })).toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Enregistrer le site" }));
    await waitFor(() => expect(saveSite).toHaveBeenCalled());
    expect(saveSite.mock.calls[0][0]).toMatchObject({ id: "SITE-02", color: "#1E5AA8", syncToken: "" });
  });
});
