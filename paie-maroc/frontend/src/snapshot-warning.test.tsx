import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SnapshotWarningHost, type SnapshotWarning } from "./snapshot-warning";

function fakeApi() {
  let handler: ((warning: SnapshotWarning) => void) | null = null;
  return {
    send: (warning: SnapshotWarning) => act(() => handler?.(warning)),
    subscribe: vi.fn((next: (warning: SnapshotWarning) => void) => {
      handler = next;
      return () => {
        handler = null;
      };
    }),
    answer: vi.fn(async () => undefined),
  };
}

const warning: SnapshotWarning = {
  id: "snapshot-1",
  reason: "Avant clôture de 2026-11",
  error: "disque plein : libérez de l'espace ou choisissez un autre emplacement",
  diskFull: true,
};

describe("SnapshotWarningHost", () => {
  it("explains why the safety snapshot failed and lets the user continue", async () => {
    const api = fakeApi();
    render(<SnapshotWarningHost api={api} />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    api.send(warning);
    expect(await screen.findByRole("alertdialog", { name: "Le snapshot de sécurité a échoué" })).toBeTruthy();
    expect(screen.getByText(/Avant clôture de 2026-11/)).toBeTruthy();
    expect(screen.getByText(/Le disque est plein/)).toBeTruthy();
    await userEvent.setup().click(screen.getByRole("button", { name: "Continuer sans sauvegarde" }));
    await waitFor(() => expect(api.answer).toHaveBeenCalledWith("snapshot-1", true));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  });

  it("cancels the operation with « Annuler »", async () => {
    const api = fakeApi();
    render(<SnapshotWarningHost api={api} />);
    api.send({ ...warning, id: "snapshot-2", diskFull: false });
    await userEvent.setup().click(await screen.findByRole("button", { name: "Annuler" }));
    await waitFor(() => expect(api.answer).toHaveBeenCalledWith("snapshot-2", false));
    expect(screen.queryByText(/Le disque est plein/)).toBeNull();
  });
});
