import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const api = vi.hoisted(() => ({
  RelayUserDirectory: vi.fn(),
  RelayUserCommand: vi.fn(),
  ChangeOwnPassword: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));
const dialogs = vi.hoisted(() => ({ confirmDialog: vi.fn() }));
vi.mock("./ui-dialogs", async (importOriginal) => ({ ...(await importOriginal<object>()), ...dialogs }));

import { ChangePasswordScreen, RemoteUsersPanel, auditStatusLabel, parseList, siteRoleLabel } from "./remote-users";

const view = {
  isMain: true,
  sites: [
    {
      kid: "kid-casa", label: "Agence Casa", role: "admin", sites: "SITE-02", status: "active", published: true,
      publishedAt: "2026-12-14T10:00:00Z",
      users: [{ username: "paie.casa", displayName: "Paie Casa", role: "manager", enabled: true, paused: false,
        allowedModules: ["*"], siteIds: ["SITE-02"], managedByMain: true, mustChangePassword: false, lastLoginAt: "" }],
    },
  ],
  audit: [{ commandId: "c1", origin: "issued", targetLabel: "Agence Casa", authorLabel: "Admin", op: "upsert",
    username: "paie.casa", status: "sent", detail: "", createdAt: "2026-12-14 10:00:00" }],
};

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go?: unknown }).go = {};
});
afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

describe("Comptes des autres sites", () => {
  it("is hidden outside the main instance", async () => {
    api.RelayUserDirectory.mockResolvedValue({ isMain: false, reason: "réservé", sites: [], audit: [] });
    const { container } = render(<RemoteUsersPanel notify={vi.fn()} />);
    await waitFor(() => expect(api.RelayUserDirectory).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("is hidden when no other site is listed (this installation and its clones excluded)", async () => {
    api.RelayUserDirectory.mockResolvedValue({ isMain: true, sites: [], audit: [] });
    const { container } = render(<RemoteUsersPanel notify={vi.fn()} />);
    await waitFor(() => expect(api.RelayUserDirectory).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("shows « Tous les sites » for a site scoped to all sites, never « * » nor arrows on buttons", async () => {
    api.RelayUserDirectory.mockResolvedValue({ ...view, sites: [{ ...view.sites[0], sites: "*" }] });
    render(<RemoteUsersPanel notify={vi.fn()} />);
    const header = (await screen.findByText("Agence Casa")).closest("header")!;
    expect(header.textContent).toContain("Tous les sites");
    expect(header.textContent).not.toMatch(/\*/);
    for (const button of screen.getAllByRole("button")) expect(button.textContent).not.toMatch(/[→←]/);
  });

  it("translates the site role and deletes through the in-app confirmation", async () => {
    api.RelayUserDirectory.mockResolvedValue({ ...view, sites: [{ ...view.sites[0], role: "paie" }] });
    api.RelayUserCommand.mockResolvedValue({ commandId: "c3" });
    dialogs.confirmDialog.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const user = userEvent.setup();
    render(<RemoteUsersPanel notify={vi.fn()} />);
    const row = (await screen.findByText("Paie Casa")).closest("li")!;
    expect(screen.getByText(/gestionnaire de paie/)).toBeInTheDocument();
    expect(screen.queryByText(/· paie/)).toBeNull();
    await user.click(within(row).getByRole("button", { name: "Supprimer" }));
    expect(dialogs.confirmDialog).toHaveBeenCalledWith(expect.objectContaining({ danger: true, message: expect.stringContaining("paie.casa") }));
    expect(api.RelayUserCommand).not.toHaveBeenCalled();
    await user.click(within(row).getByRole("button", { name: "Supprimer" }));
    expect(api.RelayUserCommand).toHaveBeenCalledWith(expect.objectContaining({ targetKid: "kid-casa", op: "delete", username: "paie.casa" }));
    expect(siteRoleLabel("member")).toBe("membre");
    expect(siteRoleLabel("owner")).toBe("principal");
  });

  it("resets a password: shows the temporary password once, never sends it", async () => {
    api.RelayUserDirectory.mockResolvedValue(view);
    api.RelayUserCommand.mockResolvedValue({ commandId: "c2", temporaryPassword: "abcd-efgh-jkmn-pqrs" });
    dialogs.confirmDialog.mockResolvedValue(true);
    const user = userEvent.setup();
    render(<RemoteUsersPanel notify={vi.fn()} />);
    const row = (await screen.findByText("Paie Casa")).closest("li")!;
    expect(within(row).getByText(/géré par vous/)).toBeVisible();
    await user.click(within(row).getByRole("button", { name: "Mot de passe" }));
    expect(api.RelayUserCommand).toHaveBeenCalledWith(expect.objectContaining({ targetKid: "kid-casa", op: "reset", username: "paie.casa" }));
    expect(JSON.stringify(api.RelayUserCommand.mock.calls[0][0])).not.toMatch(/password/i);
    expect(await screen.findByText("abcd-efgh-jkmn-pqrs")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "J’ai noté" }));
    expect(screen.queryByText("abcd-efgh-jkmn-pqrs")).toBeNull();
    expect(screen.getByText(/En attente de synchronisation/)).toBeInTheDocument();
  });

  it("creates an account with modules and sites", async () => {
    api.RelayUserDirectory.mockResolvedValue(view);
    api.RelayUserCommand.mockResolvedValue({ commandId: "c3", temporaryPassword: "zzzz-zzzz-zzzz-zzzz" });
    const user = userEvent.setup();
    render(<RemoteUsersPanel notify={vi.fn()} />);
    await user.click(await screen.findByRole("button", { name: "Nouveau compte" }));
    const form = screen.getByRole("form", { name: /Compte sur Agence Casa/ });
    await user.type(within(form).getByLabelText("Identifiant"), "rh.casa");
    await user.type(within(form).getByLabelText("Nom affiché"), "RH Casa");
    await user.clear(within(form).getByLabelText(/Modules/));
    await user.type(within(form).getByLabelText(/Modules/), "employees, payroll");
    await user.click(within(form).getByRole("button", { name: "Envoyer au site" }));
    expect(api.RelayUserCommand).toHaveBeenCalledWith(expect.objectContaining({
      op: "create", username: "rh.casa", displayName: "RH Casa", allowedModules: ["employees", "payroll"], siteIds: ["*"],
    }));
  });
});

describe("temporary password screen", () => {
  it("checks the confirmation, then changes the password", async () => {
    api.ChangeOwnPassword.mockResolvedValue({ authenticated: true, user: { mustChangePassword: false } });
    const onChanged = vi.fn();
    const user = userEvent.setup();
    render(<ChangePasswordScreen displayName="Paie Casa" onChanged={onChanged} onLogout={vi.fn()} />);
    await user.type(screen.getByLabelText("Mot de passe temporaire"), "abcd-efgh-jkmn-pqrs");
    await user.type(screen.getByLabelText(/^Nouveau mot de passe/), "mon nouveau secret");
    await user.type(screen.getByLabelText(/^Confirmer/), "autre chose encore");
    await user.click(screen.getByRole("button", { name: /Enregistrer et continuer/ }));
    expect(screen.getByRole("alert")).toHaveTextContent("différents");
    expect(api.ChangeOwnPassword).not.toHaveBeenCalled();
    await user.clear(screen.getByLabelText(/^Confirmer/));
    await user.type(screen.getByLabelText(/^Confirmer/), "mon nouveau secret");
    await user.click(screen.getByRole("button", { name: /Enregistrer et continuer/ }));
    expect(api.ChangeOwnPassword).toHaveBeenCalledWith("abcd-efgh-jkmn-pqrs", "mon nouveau secret");
    expect(onChanged).toHaveBeenCalled();
  });
});

describe("helpers", () => {
  it("parses lists and labels statuses", () => {
    expect(parseList("employees, payroll")).toEqual(["employees", "payroll"]);
    expect(parseList(" ")).toEqual(["*"]);
    expect(auditStatusLabel({ status: "applied", origin: "issued" })).toBe("Appliqué sur le site");
    expect(auditStatusLabel({ status: "refused", origin: "applied" })).toBe("Refusé");
  });
});
