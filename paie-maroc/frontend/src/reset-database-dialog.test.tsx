import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ ResetDatabaseToZero: vi.fn() }));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { CommandPaletteHost } from "./command-palette/palette-host";
import type { PaletteHostProps } from "./command-palette/types";
import { isResetSecret } from "./command-palette/secret-phrase";
import ResetDatabaseDialog, { RESET_CONFIRM_PHRASE } from "./reset-database-dialog";

function hostProps(isAdmin: boolean): PaletteHostProps {
  return {
    username: "admin.paie",
    siteId: "ALL",
    isAdmin,
    pages: [{ route: "employees", label: "Collaborateurs" }],
    periods: [],
    activePeriod: "2026-10",
    sites: [],
    searchEmployees: vi.fn(async () => ({ items: [], nextCursor: "" })),
    openEmployee: vi.fn(),
    newEmployee: vi.fn(),
    newPeriod: vi.fn(),
    selectPeriod: vi.fn(),
    selectSite: vi.fn(),
    goTo: vi.fn(),
  };
}

async function typeInPalette(isAdmin: boolean, text: string) {
  const user = userEvent.setup();
  const props = hostProps(isAdmin);
  render(<CommandPaletteHost {...props} />);
  await user.keyboard("{Control>}k{/Control}");
  const input = await screen.findByRole("combobox");
  await user.type(input, text);
  await user.keyboard("{Enter}");
  return props;
}

describe("secret phrase in the global search", () => {
  it("normalises case, accents and spaces", () => {
    expect(isResetSecret("  Radex   REMISE à zéro ")).toBe(true);
    expect(isResetSecret("radex remise a")).toBe(false);
    expect(isResetSecret("radex remise a zero x")).toBe(false);
  });

  it("opens the reset dialog for an administrator and closes the palette", async () => {
    await typeInPalette(true, "Radex remise à zéro");
    expect(await screen.findByRole("dialog", { name: "Remettre la base à zéro" })).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Recherche globale" })).toBeNull();
    expect(screen.getByRole("alert")).toHaveTextContent("Toutes les données de ce poste seront effacées");
  });

  it("is never listed as a result", async () => {
    const user = userEvent.setup();
    render(<CommandPaletteHost {...hostProps(true)} />);
    await user.keyboard("{Control>}k{/Control}");
    await user.type(await screen.findByRole("combobox"), "remise a zero");
    expect(screen.queryByRole("option", { name: /zéro|zero/i })).toBeNull();
  });

  it("does nothing for a non-administrator", async () => {
    const props = await typeInPalette(false, "radex remise a zero");
    // No result to open: the palette simply stays open.
    expect(screen.getByRole("dialog", { name: "Recherche globale" })).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Remettre la base à zéro" })).toBeNull();
    expect(props.goTo).not.toHaveBeenCalled();
  });

  it("does nothing for a partial phrase", async () => {
    await typeInPalette(true, "radex remise");
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole("dialog", { name: "Remettre la base à zéro" })).toBeNull();
  });
});

describe("reset dialog", () => {
  beforeEach(() => {
    api.ResetDatabaseToZero.mockReset();
  });

  it("enables « Effacer définitivement » only with a password and the exact phrase, then calls the backend", async () => {
    api.ResetDatabaseToZero.mockResolvedValue({ snapshot: "s.snap", dir: "/tmp" });
    const onDone = vi.fn();
    const user = userEvent.setup();
    render(<ResetDatabaseDialog onClose={vi.fn()} onDone={onDone} />);
    const submit = screen.getByRole("button", { name: "Effacer définitivement" });
    expect(submit).toBeDisabled();
    await user.type(screen.getByLabelText("Mot de passe administrateur"), "secret");
    expect(submit).toBeDisabled();
    const phrase = screen.getByLabelText(`Tapez « ${RESET_CONFIRM_PHRASE} »`);
    await user.type(phrase, "effacer toutes les données");
    expect(submit).toBeDisabled();
    await user.clear(phrase);
    await user.type(phrase, RESET_CONFIRM_PHRASE);
    expect(submit).toBeEnabled();
    await user.click(submit);
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.ResetDatabaseToZero).toHaveBeenCalledWith("secret", RESET_CONFIRM_PHRASE);
  });

  it("shows the backend error inline and keeps the danger banner", async () => {
    api.ResetDatabaseToZero.mockImplementation(() => Promise.reject("mot de passe administrateur incorrect")); // Wails rejects with the text
    const onDone = vi.fn();
    const user = userEvent.setup();
    render(<ResetDatabaseDialog onClose={vi.fn()} onDone={onDone} />);
    await user.type(screen.getByLabelText("Mot de passe administrateur"), "faux");
    await user.type(screen.getByLabelText(`Tapez « ${RESET_CONFIRM_PHRASE} »`), RESET_CONFIRM_PHRASE);
    await user.click(screen.getByRole("button", { name: "Effacer définitivement" }));
    expect(await screen.findByText(/mot de passe administrateur incorrect/i)).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(api.ResetDatabaseToZero).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Effacer définitivement" })).toBeEnabled();
  });
});
