import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  LoginRemember: vi.fn(),
  ListRememberedSessions: vi.fn(),
  RevokeRememberedSession: vi.fn(),
  GetUpdateStatus: vi.fn(),
}));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { LoginScreen, LAST_USERNAME_KEY, classifyLoginError, parseLockWait, formatLockWait } = await import("./login-screen");
const { RememberedSessionsPanel } = await import("./remembered-sessions");

beforeEach(() => {
  window.localStorage.clear();
  mocks.LoginRemember.mockReset();
  mocks.ListRememberedSessions.mockReset();
  mocks.RevokeRememberedSession.mockReset();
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

  it("says why the session ended when the user signed in on another poste", () => {
    render(<LoginScreen onSuccess={vi.fn()} notice="Session ouverte sur un autre poste" />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Session ouverte sur un autre poste");
    expect(alert).toHaveAttribute("data-kind", "session");
  });

  it("focuses the username when none is remembered", () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    expect(screen.getByLabelText("Identifiant")).toHaveFocus();
  });

  it("logs in on Enter, remembers the username and never stores the password", async () => {
    const state = { setupRequired: false, authenticated: true, user: { id: 1 } };
    let resolve!: (value: unknown) => void;
    mocks.LoginRemember.mockReturnValue(new Promise((r) => (resolve = r)));
    const onSuccess = vi.fn();
    render(<LoginScreen onSuccess={onSuccess} />);
    await userEvent.type(screen.getByLabelText("Identifiant"), " Admin.Paie ");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026{Enter}");
    expect(mocks.LoginRemember).toHaveBeenCalledWith("admin.paie", "Secret-Paie-2026", false);
    expect(screen.getByRole("button", { name: "Connexion…" })).toBeDisabled();
    resolve(state);
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(state));
    expect(window.localStorage.getItem(LAST_USERNAME_KEY)).toBe("admin.paie");
    const stored = Object.keys(window.localStorage).map((key) => window.localStorage.getItem(key)).join("|");
    expect(stored).not.toContain("Secret-Paie-2026");
  });

  it("does not remember the username after a failed login", async () => {
    mocks.LoginRemember.mockRejectedValue("identifiant ou mot de passe incorrect");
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

describe("Rester connecté", () => {
  it("is unchecked by default, has a visible label and is sent with the login", async () => {
    const state = { setupRequired: false, authenticated: true, user: { id: 1 } };
    mocks.LoginRemember.mockResolvedValue(state);
    const onSuccess = vi.fn();
    render(<LoginScreen onSuccess={onSuccess} />);
    const box = screen.getByRole("checkbox", { name: "Rester connecté" });
    expect(box).not.toBeChecked();
    await userEvent.click(box);
    expect(box).toBeChecked();
    await userEvent.type(screen.getByLabelText("Identifiant"), "admin.paie");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026{Enter}");
    expect(mocks.LoginRemember).toHaveBeenCalledWith("admin.paie", "Secret-Paie-2026", true);
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(state));
    // Nothing of the session reaches the web storage.
    expect(Object.keys(window.localStorage)).toEqual([LAST_USERNAME_KEY]);
  });

  it("lists remembered sessions and revokes one", async () => {
    const row = {
      id: 7, userId: 2, userDisplayName: "Salma RH", username: "salma.rh", deviceName: "Poste RH",
      createdAt: "2026-12-01T08:00:00Z", lastUsedAt: "2026-12-18T08:00:00Z", expiresAt: "2027-01-17T08:00:00Z",
    };
    mocks.ListRememberedSessions.mockResolvedValueOnce([row]).mockResolvedValueOnce([]);
    mocks.RevokeRememberedSession.mockResolvedValue(undefined);
    const notify = vi.fn();
    render(<RememberedSessionsPanel native notify={notify} />);
    expect(await screen.findByText("Salma RH · Poste RH")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Révoquer" }));
    expect(mocks.RevokeRememberedSession).toHaveBeenCalledWith(7);
    expect(await screen.findByText("Aucune session mémorisée.")).toBeInTheDocument();
    expect(notify).toHaveBeenCalledWith("Session de Salma RH révoquée");
  });
});

describe("login security and stable layout", () => {
  function fill(username: string, password: string) {
    fireEvent.change(screen.getByLabelText("Identifiant"), { target: { value: username } });
    fireEvent.change(screen.getByLabelText("Mot de passe"), { target: { value: password } });
  }
  /** Class sequence of the form's rows: equal before and after = nothing was added or removed. */
  function rows(container: HTMLElement) {
    return [...container.querySelector("form")!.children].map((el) => el.className.replace(/\binvalid\b/, "").trim());
  }

  it("shows the error in the lead's reserved slot: no row is added, fields stay in place", async () => {
    mocks.LoginRemember.mockRejectedValue("identifiant ou mot de passe incorrect");
    const { container } = render(<LoginScreen onSuccess={vi.fn()} />);
    const slot = container.querySelector(".rx-login-message")!;
    expect(slot).toHaveTextContent("Utilisez le compte créé par votre administrateur.");
    const before = rows(container);
    fill("admin.paie", "mauvais-mot");
    fireEvent.submit(container.querySelector("form")!);
    const alert = await screen.findByRole("alert");
    expect(slot).toContainElement(alert);
    expect(rows(container)).toEqual(before);
    expect(screen.getByLabelText("Identifiant")).toHaveAttribute("aria-describedby", slot.id);
  });

  it("shows Caps Lock as a tag inside the field, without a new row", () => {
    const { container } = render(<LoginScreen onSuccess={vi.fn()} />);
    const field = screen.getByLabelText("Mot de passe").closest(".rx-field")!;
    const count = field.children.length;
    fireEvent.keyDown(screen.getByLabelText("Mot de passe"), { key: "A", modifierCapsLock: true });
    const tag = container.querySelector(".rx-password .rx-caps-tag");
    expect(tag).not.toBeNull();
    expect(tag).toHaveTextContent("Verr. Maj");
    expect(field.children.length).toBe(count);
    expect(screen.getByLabelText("Mot de passe")).toHaveAttribute("aria-describedby", tag!.id);
  });

  it("show/hide is an icon button with a label and a tooltip", async () => {
    render(<LoginScreen onSuccess={vi.fn()} />);
    const toggle = screen.getByRole("button", { name: "Afficher le mot de passe" });
    expect(toggle).toHaveAttribute("title", "Afficher le mot de passe");
    expect(toggle.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(toggle.textContent).toBe("");
  });

  it("keeps the button label box while busy, locks the inputs and clears the password after success", async () => {
    let resolve!: (value: unknown) => void;
    mocks.LoginRemember.mockReturnValue(new Promise((r) => (resolve = r)));
    const onSuccess = vi.fn();
    const { container } = render(<LoginScreen onSuccess={onSuccess} />);
    fill("admin.paie", "Secret-Paie-2026");
    fireEvent.submit(container.querySelector("form")!);
    const button = screen.getByRole("button", { name: "Connexion…" });
    expect(button).toBeDisabled();
    expect(button.querySelector(".busy-content")).toHaveTextContent("Continuer");
    expect(screen.getByLabelText("Identifiant")).toHaveAttribute("readonly");
    expect(screen.getByLabelText("Mot de passe")).toHaveAttribute("readonly");
    resolve({ setupRequired: false, authenticated: true });
    await waitFor(() => expect(onSuccess).toHaveBeenCalled());
    expect(screen.getByLabelText("Mot de passe")).toHaveValue("");
  });

  it("clears the password after any error, not only wrong credentials", async () => {
    mocks.LoginRemember.mockRejectedValue("Base de données indisponible — réessayez dans quelques secondes.");
    const { container } = render(<LoginScreen onSuccess={vi.fn()} />);
    fill("admin.paie", "Secret-Paie-2026");
    fireEvent.submit(container.querySelector("form")!);
    expect(await screen.findByRole("alert")).toHaveAttribute("data-kind", "unavailable");
    expect(screen.getByLabelText("Mot de passe")).toHaveValue("");
  });

  it("explains a lockout in French with a live countdown", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
    try {
      mocks.LoginRemember.mockRejectedValue(new Error("trop de tentatives de connexion : réessayez dans 2 min 05 s"));
      const { container } = render(<LoginScreen onSuccess={vi.fn()} />);
      fill("admin.paie", "x");
      fireEvent.submit(container.querySelector("form")!);
      const alert = await screen.findByRole("alert");
      expect(alert).toHaveAttribute("data-kind", "locked");
      expect(alert.textContent?.replace(/[\u2068\u2069]/g, "")).toBe("Trop de tentatives de connexion. Par sécurité, réessayez dans 2 min 05 s.");
      act(() => vi.advanceTimersByTime(3000));
      expect(alert).toHaveTextContent("2 min 02 s");
      act(() => vi.advanceTimersByTime(125000));
      expect(screen.getByRole("alert")).toHaveTextContent("Vous pouvez réessayer de vous connecter.");
    } finally {
      vi.useRealTimers();
    }
  });

  it("parses and formats the server wait", () => {
    expect(parseLockWait("trop de tentatives de connexion : réessayez dans 45 s")).toBe(45);
    expect(parseLockWait("… réessayez dans 2 min 05 s")).toBe(125);
    expect(parseLockWait("… réessayez dans 15 min")).toBe(900);
    expect(formatLockWait(125)).toBe("\u20682 min 05 s\u2069");
    expect(formatLockWait(900)).toBe("\u206815 min\u2069");
    expect(classifyLoginError("trop de tentatives de connexion : réessayez dans 30 s")).toMatchObject({ kind: "locked", waitSeconds: 30 });
  });
});
