import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

// Bindings are only called in the desktop app (window.go present when App.tsx
// is evaluated), so the « not called » assertions below are not vacuous.
vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
});

const deletePunch = vi.hoisted(() => vi.fn(async () => undefined));
const savePunch = vi.hoisted(() => vi.fn(async () => undefined));
const confirm = vi.hoisted(() => vi.fn(async () => true));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  DeleteAttendancePunch: deletePunch,
  SaveAttendancePunch: savePunch,
  ListAttendancePunchChanges: vi.fn(async () => []),
}));
vi.mock("./ui-dialogs", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  confirmDialog: confirm,
}));
vi.mock("./remembered-sessions", () => ({ RememberedSessionsPanel: () => null }));

const { AttendancePunchDialog } = await import("./App");

const employees = [{ id: "E1", firstName: "Amine", lastName: "Idrissi" }];
const manual = { id: 7, employeeId: "E1", deviceId: 0, occurredAt: "2026-12-10T09:00:00Z", direction: "entry", verification: "manual", source: "manual", note: "" };

describe("punch dialog: delete", () => {
  const props = { devices: [], close: vi.fn(), notify: vi.fn() };
  beforeEach(() => {
    deletePunch.mockClear();
    savePunch.mockClear();
    confirm.mockClear();
    confirm.mockResolvedValue(true);
  });

  it("requires the reason, asks for confirmation, then deletes with the reason", async () => {
    const saved = vi.fn(async () => {});
    render(<AttendancePunchDialog value={manual as never} employees={employees as never} saved={saved} {...props} />);
    const remove = screen.getByRole("button", { name: "Supprimer le pointage" });
    await userEvent.click(remove);
    expect(screen.getByText("Champ obligatoire.")).toBeInTheDocument();
    expect(confirm).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText(/Motif obligatoire/), "abc");
    await userEvent.click(remove);
    expect(confirm).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText(/Motif obligatoire/), " doublon");
    confirm.mockResolvedValueOnce(false);
    await userEvent.click(remove);
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(deletePunch).not.toHaveBeenCalled();
    await userEvent.click(remove);
    await waitFor(() => expect(deletePunch).toHaveBeenCalledTimes(1));
    expect(deletePunch).toHaveBeenCalledWith(7, "abc doublon");
    expect(saved).toHaveBeenCalledTimes(1);
    expect(savePunch).not.toHaveBeenCalled();
  });

  it("is offered for a time-clock punch too, not for a new punch", () => {
    const { unmount } = render(<AttendancePunchDialog value={{ ...manual, source: "device", verification: "fingerprint" } as never} employees={employees as never} saved={vi.fn(async () => {})} {...props} />);
    expect(screen.getByRole("button", { name: "Supprimer le pointage" })).toBeInTheDocument();
    unmount();
    render(<AttendancePunchDialog value={null} employees={employees as never} saved={vi.fn(async () => {})} {...props} />);
    expect(screen.queryByRole("button", { name: "Supprimer le pointage" })).toBeNull();
  });

  it("explains a closed month: reopen the month first", async () => {
    deletePunch.mockRejectedValueOnce(new Error("mois clôturé : rouvrez le mois d'abord pour ajouter, corriger ou supprimer ce pointage (2026-11)") as never);
    const saved = vi.fn(async () => {});
    render(<AttendancePunchDialog value={manual as never} employees={employees as never} saved={saved} {...props} />);
    await userEvent.type(screen.getByLabelText(/Motif obligatoire/), "Doublon de saisie");
    await userEvent.click(screen.getByRole("button", { name: "Supprimer le pointage" }));
    expect(await screen.findByText(/rouvrez le mois d'abord/)).toBeInTheDocument();
    expect(saved).not.toHaveBeenCalled();
  });
});
