import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

// Bindings are only called in the desktop app (window.go present when App.tsx
// is evaluated), so the « not called » assertions below are not vacuous.
vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
});

const createUser = vi.hoisted(() => vi.fn(async () => undefined));
const listUsers = vi.hoisted(() => vi.fn(async () => []));
const savePunch = vi.hoisted(() => vi.fn(async () => undefined));
const listPunchChanges = vi.hoisted(() => vi.fn(async () => []));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  CreateUser: createUser,
  ListUsers: listUsers,
  SaveAttendancePunch: savePunch,
  ListAttendancePunchChanges: listPunchChanges,
}));
vi.mock("./remembered-sessions", () => ({ RememberedSessionsPanel: () => null }));

const { AccessPage, AttendancePunchDialog } = await import("./App");

const admin = { id: 1, username: "admin", displayName: "Admin", role: "admin", enabled: true, createdAt: "", lastLoginAt: "" };

beforeEach(() => {
  createUser.mockClear();
  savePunch.mockClear();
});

describe("add user form", () => {
  it("shows French errors in the app, not browser bubbles, and does not create the account", async () => {
    const { container } = render(<AccessPage current={admin as never} sites={[]} notify={vi.fn()} />);
    const form = screen.getByRole("button", { name: "Créer le compte" }).closest("form")!;
    expect(form.noValidate).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Créer le compte" }));
    expect(screen.getAllByText("Champ obligatoire.")).toHaveLength(3);
    expect(screen.getByLabelText(/^Nom complet/)).toHaveFocus();
    expect(createUser).not.toHaveBeenCalled();
    expect(container.querySelectorAll(".field-error")).toHaveLength(3);
  });

  it("creates the account once the required fields are filled", async () => {
    render(<AccessPage current={admin as never} sites={[]} notify={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Créer le compte" }));
    await userEvent.type(screen.getByLabelText(/^Nom complet/), "Salma RH");
    await userEvent.type(screen.getByLabelText(/^Identifiant/), "salma.rh");
    await userEvent.type(screen.getByLabelText(/Mot de passe temporaire/), "motdepasse-long-1");
    expect(screen.queryByText("Champ obligatoire.")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Créer le compte" }));
    await waitFor(() => expect(createUser).toHaveBeenCalledTimes(1));
    expect(createUser.mock.calls[0]).toEqual([expect.objectContaining({ displayName: "Salma RH", username: "salma.rh" })]);
  });
});

describe("punch dialog", () => {
  const props = { employees: [], devices: [], close: vi.fn(), saved: vi.fn(async () => {}), notify: vi.fn() };

  it("asks for the employee in French and does not save", async () => {
    render(<AttendancePunchDialog value={null} {...props} />);
    const submit = screen.getByRole("button", { name: "Ajouter au journal" });
    expect(submit.closest("form")!.noValidate).toBe(true);
    await userEvent.click(submit);
    expect(screen.getByText("Choisissez une valeur dans la liste.")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: /Salarié/ })).toHaveFocus();
    expect(savePunch).not.toHaveBeenCalled();
  });

  it("requires a correction reason of at least 5 characters, then saves", async () => {
    const punch = { id: 7, employeeId: "E1", deviceId: 0, occurredAt: "2026-12-01T08:00:00Z", direction: "entry", verification: "manual", note: "" };
    render(<AttendancePunchDialog value={punch as never} {...props} employees={[{ id: "E1", firstName: "Amine", lastName: "Idrissi" }] as never} />);
    const submit = screen.getByRole("button", { name: "Enregistrer la correction" });
    await userEvent.click(submit);
    expect(screen.getByText("Champ obligatoire.")).toBeInTheDocument();
    expect(savePunch).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText(/Motif obligatoire/), "abc");
    expect(screen.getByText("Au moins 5 caractères.")).toBeInTheDocument();
    await userEvent.click(submit);
    expect(savePunch).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText(/Motif obligatoire/), "de oubli");
    await userEvent.click(submit);
    await waitFor(() => expect(savePunch).toHaveBeenCalledTimes(1));
  });
});
