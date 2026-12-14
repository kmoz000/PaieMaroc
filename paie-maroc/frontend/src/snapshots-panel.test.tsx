import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
  return { GetSnapshotStatus: vi.fn(), RestoreSnapshot: vi.fn(), TakeSnapshotNow: vi.fn() };
});

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { SnapshotsPanel, formatSize, formatWhen } = await import("./snapshots-panel");
const { EmptyBaseSnapshotOffer } = await import("./snapshot-recovery");

const snapshot = (name: string, extra = {}) => ({
  name, kind: "daily", reason: "Snapshot quotidien", createdAt: "2026-12-13T08:00:00Z", size: 2_500_000,
  sha256: "x", employees: 42, periods: 3, lastMonth: "2026-11", ...extra,
});
const status = (extra = {}) => ({
  dir: "/data/snapshots", snapshots: [snapshot("snapshot-20261213-090000-quotidien.paiebak")], totalSize: 2_500_000,
  lastAttemptAt: "", lastSuccessAt: "2026-12-13T08:00:00Z", lastError: "", lastErrorAt: "", failed: false, stale: false,
  keepDaily: 15, keepDays: 15, inProgress: false, integrity: [], emptyWithSnapshot: null, ...extra,
});

beforeEach(() => {
  for (const fn of Object.values(mocks)) fn.mockReset();
  mocks.GetSnapshotStatus.mockResolvedValue(status());
});

describe("SnapshotsPanel", () => {
  it("lists the snapshots and restores one only after confirmation", async () => {
    mocks.RestoreSnapshot.mockResolvedValue(snapshot("snapshot-20261214-100000-restauration.paiebak"));
    const onRestored = vi.fn();
    render(<SnapshotsPanel isAdmin onRestored={onRestored} />);
    expect(await screen.findByText("42 salarié(s), 3 mois (dernier : 2026-11)")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Restaurer ce snapshot" }));
    expect(mocks.RestoreSnapshot).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Restaurer" }));
    expect(mocks.RestoreSnapshot).toHaveBeenCalledWith("snapshot-20261213-090000-quotidien.paiebak");
    expect(onRestored).toHaveBeenCalled();
    expect(await screen.findByText(/État précédent conservé : snapshot-20261214-100000-restauration/)).toBeInTheDocument();
  });

  it("warns when the last snapshot failed", async () => {
    mocks.GetSnapshotStatus.mockResolvedValue(status({ failed: true, lastError: "disque plein", lastErrorAt: "2026-12-14T07:00:00Z" }));
    render(<SnapshotsPanel isAdmin />);
    expect(await screen.findByText(/Le dernier snapshot a échoué/)).toBeInTheDocument();
    expect(screen.getByText(/disque plein/)).toBeInTheDocument();
  });

  it("warns when no snapshot is younger than 36 h, and blocks restoring a damaged one", async () => {
    mocks.GetSnapshotStatus.mockResolvedValue(status({
      stale: true,
      snapshots: [snapshot("snapshot-20261201-090000-quotidien.paiebak", { problem: "taille différente du manifeste : snapshot endommagé" })],
    }));
    render(<SnapshotsPanel isAdmin />);
    expect(await screen.findByText("Aucun snapshot vérifié pour l'instant.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restaurer ce snapshot" })).toBeDisabled();
  });

  it("is hidden from non-administrators", () => {
    const { container } = render(<SnapshotsPanel isAdmin={false} />);
    expect(container).toBeEmptyDOMElement();
    expect(mocks.GetSnapshotStatus).not.toHaveBeenCalled();
  });

  it("formats sizes and dates the Moroccan way", () => {
    expect(formatSize(2_500_000)).toBe("2,4 Mo");
    expect(formatWhen("")).toBe("—");
    expect(formatWhen("2026-12-13T08:05:00")).toBe("13/12/2026 08:05");
  });
});

describe("EmptyBaseSnapshotOffer", () => {
  const offered = async () => ({ ...snapshot("snapshot-20261213-090000-quotidien.paiebak"), dir: "/d", emptyDatabase: true });
  it("offers the latest snapshot instead of starting empty", async () => {
    const restore = vi.fn().mockResolvedValue({});
    const onRestored = vi.fn();
    render(<EmptyBaseSnapshotOffer load={offered} restore={restore} onRestored={onRestored} />);
    await userEvent.click(await screen.findByRole("button", { name: "Restaurer ce snapshot" }));
    expect(restore).toHaveBeenCalledWith("snapshot-20261213-090000-quotidien.paiebak");
    expect(onRestored).toHaveBeenCalled();
  });

  it("shows nothing when the base is not empty", async () => {
    const notEmpty = async () => ({ ...(await offered()), emptyDatabase: false });
    const { container } = render(<EmptyBaseSnapshotOffer load={notEmpty} onRestored={() => undefined} />);
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(container).toBeEmptyDOMElement();
  });
});
