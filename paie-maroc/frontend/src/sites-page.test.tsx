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
const saveSiteEdit = vi.hoisted(() => vi.fn(async (_base: unknown, site: unknown) => site));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  DeleteSite: deleteSite,
  SaveSite: saveSite,
  SaveSiteEdit: saveSiteEdit,
}));

const { SitesPage } = await import("./App");
const { firstSite, firstSiteDefaults } = await import("./site-ui");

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

  it("« Modifier » loads the site with its colour and never its token; the loaded site goes as the base", async () => {
    saveSiteEdit.mockClear();
    render(<SitesPage sites={[main, { ...site, syncToken: "secret" }]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Modifier Agadir" }));
    expect(screen.getByLabelText("Nom du site")).toHaveValue("Agadir");
    expect(screen.getByRole("radio", { name: "Bleu" })).toBeChecked();
    // The legacy per-site token is no longer shown or edited (the stored one is kept).
    expect(screen.queryByLabelText(/jeton/i)).toBeNull();
    expect(document.querySelector('input[type="password"]')).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Enregistrer le site" }));
    await waitFor(() => expect(saveSiteEdit).toHaveBeenCalled());
    expect(saveSiteEdit.mock.calls[0][1]).toMatchObject({ id: "SITE-02", color: "#1E5AA8", syncToken: "" });
    expect(saveSiteEdit.mock.calls[0][0]).toMatchObject({ id: "SITE-02", name: "Agadir", syncToken: "" });
  });
});

describe("« Reprendre les données du premier site »", () => {
  const first = { ...main, address: "45, bd Mohammed V, Casablanca", cnssAffiliate: "6389408", rib: "007780000123456789012396" };

  it("pre-fills a new site with the first site's address, CNSS and RIB, still editable", async () => {
    saveSite.mockClear();
    render(<SitesPage sites={[first, site]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    expect(screen.getByText(/de « Siège »/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Reprendre les données du premier site" }));
    expect(screen.getByLabelText("Adresse")).toHaveValue("45, bd Mohammed V, Casablanca");
    expect(screen.getByLabelText("N° Affilié CNSS")).toHaveValue("6389408");
    expect(screen.getByLabelText("RIB du site")).toHaveValue("007780000123456789012396");
    await userEvent.clear(screen.getByLabelText("Adresse"));
    await userEvent.type(screen.getByLabelText("Adresse"), "Zone franche, Tanger");
    await userEvent.type(screen.getByLabelText("Code site"), "site-04");
    await userEvent.type(screen.getByLabelText("Nom du site"), "Tanger");
    await userEvent.click(screen.getByRole("button", { name: "Enregistrer le site" }));
    await waitFor(() => expect(saveSite).toHaveBeenCalled());
    expect(saveSite.mock.calls[0][0]).toMatchObject({
      id: "SITE-04", address: "Zone franche, Tanger", cnssAffiliate: "6389408", rib: "007780000123456789012396",
    });
  });

  it("is not offered when the first site has nothing to copy", () => {
    render(<SitesPage sites={[main, site]} reload={vi.fn(async () => {})} notify={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Reprendre les données du premier site" })).toBeNull();
  });
});

describe("firstSiteDefaults", () => {
  const sites = [
    { ...site, id: "SITE-02", name: "Agadir", address: "Agadir", cnssAffiliate: "1111111" },
    { ...main, address: "", cnssAffiliate: "6389408", rib: "" },
  ];

  it("takes SITE-01 first, and the company for the fields it leaves empty", () => {
    expect(firstSiteDefaults(sites, { address: "45, bd Mohammed V", city: "Casablanca", affiliateCnss: "9999999", rib: "007780000123456789012396" })).toEqual({
      address: "45, bd Mohammed V, Casablanca", cnssAffiliate: "6389408", rib: "007780000123456789012396", from: "Siège",
    });
  });

  it("never copies a site onto itself and returns null when there is nothing", () => {
    expect(firstSite(sites, "SITE-01")?.id).toBe("SITE-02");
    expect(firstSiteDefaults([{ ...main }], null)).toBeNull();
    expect(firstSiteDefaults([], { city: "Rabat" })).toEqual({ address: "Rabat", cnssAffiliate: "", rib: "", from: "la société" });
  });
});
