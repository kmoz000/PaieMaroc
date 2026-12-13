import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  Login: vi.fn(),
  GetUpdateStatus: vi.fn(),
}));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { LoginScreen, LAST_USERNAME_KEY, classifyLoginError } = await import("./login-screen");

beforeEach(() => {
  window.localStorage.clear();
  mocks.Login.mockReset();
  mocks.GetUpdateStatus.mockReset().mockResolvedValue({ currentVersion: "1.4.2" });
});

describe("LoginScreen", () => {
  it("prefills the remembered username and focuses the password", async () => {
    window.localStorage.setItem(LAST_USERNAME_KEY, "admin.paie");
    render(<LoginScreen onSuccess={vi.fn()} />);
    expect(screen.getByLabelText("Identifiant")).toHaveValue("admin.paie");
    expect(screen.getByLabelText("Mot de passe")).toHaveFocus();
    expect(await screen.findByText("Version 1.4.2")).toBeInTheDocument();
    expect(screen.getByText("© Radex")).toBeInTheDocument();
  });

  it("focuses the username when none is remembered", () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    expect(screen.getByLabelText("Identifiant")).toHaveFocus();
  });

  it("logs in on Enter, remembers the username and never stores the password", async () => {
    const state = { setupRequired: false, authenticated: true, user: { id: 1 } };
    let resolve!: (value: unknown) => void;
    mocks.Login.mockReturnValue(new Promise((r) => (resolve = r)));
    const onSuccess = vi.fn();
    render(<LoginScreen onSuccess={onSuccess} />);
    await userEvent.type(screen.getByLabelText("Identifiant"), " Admin.Paie ");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026{Enter}");
    expect(mocks.Login).toHaveBeenCalledWith("admin.paie", "Secret-Paie-2026");
    expect(screen.getByRole("button", { name: "Connexion…" })).toBeDisabled();
    resolve(state);
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(state));
    expect(window.localStorage.getItem(LAST_USERNAME_KEY)).toBe("admin.paie");
    const stored = Object.keys(window.localStorage).map((key) => window.localStorage.getItem(key)).join("|");
    expect(stored).not.toContain("Secret-Paie-2026");
  });

  it("does not remember the username after a failed login", async () => {
    mocks.Login.mockRejectedValue("identifiant ou mot de passe incorrect");
    render(<LoginScreen onSuccess={vi.fn()} />);
    await userEvent.type(screen.getByLabelText("Identifiant"), "inconnu");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "mauvais-mot{Enter}");
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveAttribute("data-kind", "credentials");
    expect(alert).toHaveTextContent(/Identifiant ou mot de passe incorrect/);
    expect(screen.getByLabelText("Mot de passe")).toHaveValue("");
    expect(window.localStorage.getItem(LAST_USERNAME_KEY)).toBeNull();
  });

  it("toggles password visibility with aria-pressed", async () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    const input = screen.getByLabelText("Mot de passe");
    const toggle = screen.getByRole("button", { name: "Afficher le mot de passe" });
    expect(input).toHaveAttribute("type", "password");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    await userEvent.click(toggle);
    expect(input).toHaveAttribute("type", "text");
    expect(toggle).toHaveAttribute("aria-pressed", "true");
  });

  it("warns when Caps Lock is on", () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    const input = screen.getByLabelText("Mot de passe");
    fireEvent.keyDown(input, { key: "A", modifierCapsLock: true });
    expect(screen.getByText(/Verr\. Maj est activé/)).toBeInTheDocument();
    fireEvent.keyUp(input, { key: "a", modifierCapsLock: false });
    expect(screen.queryByText(/Verr\. Maj est activé/)).toBeNull();
  });

  it("explains how to recover a forgotten password", async () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    const button = screen.getByRole("button", { name: "Mot de passe oublié ?" });
    expect(button).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(button);
    expect(screen.getByText(/Accès & utilisateurs/)).toBeInTheDocument();
  });
});

describe("classifyLoginError", () => {
  it("distinguishes credentials, paused accounts and an unavailable database", () => {
    expect(classifyLoginError(new Error("identifiant ou mot de passe incorrect")).kind).toBe("credentials");
    expect(classifyLoginError("compte mis en pause par l’administrateur").kind).toBe("paused");
    expect(
      classifyLoginError("Base de données indisponible — nouvel essai en cours, réessayez dans quelques secondes.").kind,
    ).toBe("unavailable");
    expect(classifyLoginError("la base locale n'est pas prête").kind).toBe("unavailable");
    expect(classifyLoginError("autre chose")).toEqual({ kind: "other", message: "autre chose" });
  });
});
