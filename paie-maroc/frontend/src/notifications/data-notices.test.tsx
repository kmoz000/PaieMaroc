import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
  return { GetDataNotices: vi.fn(), ResolveSyncConflict: vi.fn() };
});

vi.mock("../../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { NotificationBell, BlockingNoticesBanner, onNoticeTarget, sendNoticeTarget } = await import("./data-notices");

const company = {
  id: "company:company", scope: "company", entityId: "company", siteId: "", label: "Entreprise", severity: "blocking",
  fields: [{ field: "ice", label: "ICE", message: "ICE manquant(e).", severity: "blocking" }],
};
const employee = (id: string, severity = "todo") => ({
  id: `employee:${id}`, scope: "employee", entityId: id, siteId: "CASA", label: `Amine (${id})`, severity,
  fields: [
    { field: "rib", label: "RIB", message: "Clé RIB invalide.", severity: "blocking" },
    { field: "birthDate", label: "Date de naissance", message: "Date de naissance manquante.", severity: "todo" },
  ].filter((field) => severity === "blocking" || field.severity === "todo"),
});
const page = (overrides = {}) => ({
  blocking: 2, todo: 1, nextCursor: "", employeeMatches: 2,
  sites: [{ siteId: "CASA", name: "Casa", blocking: 1, todo: 1 }, { siteId: "RABAT", name: "Rabat", blocking: 0, todo: 0 }],
  general: [company], employees: [employee("EMP-1", "blocking"), employee("EMP-2")],
  ...overrides,
});

beforeEach(() => {
  mocks.GetDataNotices.mockReset();
  mocks.GetDataNotices.mockResolvedValue(page());
});

describe("NotificationBell", () => {
  it("counts the notices, groups them by severity and opens the exact field", async () => {
    const onComplete = vi.fn();
    render(<NotificationBell activeSiteId="ALL" onComplete={onComplete} />);
    const bell = await screen.findByRole("button", { name: /3 élément\(s\) à traiter, dont 2 bloquant/ });
    expect(bell).toHaveTextContent("3");
    await userEvent.click(bell);
    expect(screen.getByText("Bloquant pour la paie / les exports")).toBeInTheDocument();
    expect(screen.getByText("À compléter")).toBeInTheDocument();
    const buttons = screen.getAllByRole("button", { name: "Compléter" });
    // Order: blocking (company, EMP-1) then to complete (EMP-2).
    await userEvent.click(buttons[1]);
    expect(onComplete).toHaveBeenCalledWith({ scope: "employee", entityId: "EMP-1", field: "rib" });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("asks the server with the active site and keeps one request in flight (throttled)", async () => {
    render(<NotificationBell activeSiteId="CASA" onComplete={() => undefined} />);
    await waitFor(() => expect(mocks.GetDataNotices).toHaveBeenCalledTimes(1));
    expect(mocks.GetDataNotices).toHaveBeenCalledWith("CASA", "", 30, false);
    act(() => {
      window.dispatchEvent(new Event("focus"));
      window.dispatchEvent(new Event("focus"));
    });
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(mocks.GetDataNotices).toHaveBeenCalledTimes(1);
  });

  it("loads the next page of employees with the cursor", async () => {
    mocks.GetDataNotices.mockResolvedValueOnce(page({ nextCursor: "EMP-2", employeeMatches: 3 }));
    mocks.GetDataNotices.mockResolvedValueOnce(page({ nextCursor: "EMP-2", employeeMatches: 3 }));
    render(<NotificationBell activeSiteId="ALL" onComplete={() => undefined} />);
    await userEvent.click(await screen.findByRole("button", { name: /Notifications/ }));
    mocks.GetDataNotices.mockResolvedValueOnce(page({ general: [], employees: [employee("EMP-3")], nextCursor: "" }));
    await userEvent.click(await screen.findByRole("button", { name: /Afficher plus de salariés \(2 sur 3\)/ }));
    expect(await screen.findByText("Amine (EMP-3)")).toBeInTheDocument();
    expect(mocks.GetDataNotices).toHaveBeenLastCalledWith("", "EMP-2", 30, false);
  });

  it("says when everything is complete", async () => {
    mocks.GetDataNotices.mockResolvedValue(page({ blocking: 0, todo: 0, general: [], employees: [], employeeMatches: 0 }));
    render(<NotificationBell activeSiteId="ALL" onComplete={() => undefined} />);
    await userEvent.click(await screen.findByRole("button", { name: /aucune donnée manquante/ }));
    expect(screen.getByText(/tout est complet/)).toBeInTheDocument();
  });
});

describe("relay conflicts", () => {
  it("shows a refused matricule with « Marquer comme traité » instead of « Compléter »", async () => {
    const conflict = {
      id: "sync:7", scope: "sync", entityId: "7", siteId: "CASA", label: "Synchronisation : matricule EMP-1", severity: "blocking",
      fields: [{ field: "id", label: "Matricule", message: "Le matricule EMP-1 reçu de « Agence » désigne une autre personne…", severity: "blocking" }],
    };
    mocks.GetDataNotices.mockResolvedValue(page({ general: [conflict], employees: [], blocking: 1, todo: 0, employeeMatches: 0 }));
    mocks.ResolveSyncConflict.mockResolvedValue(undefined);
    render(<NotificationBell activeSiteId="ALL" onComplete={() => undefined} />);
    await userEvent.click(await screen.findByRole("button", { name: /1 élément\(s\) à traiter/ }));
    expect(screen.getByText(/désigne une autre personne/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Compléter" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Marquer comme traité" }));
    expect(mocks.ResolveSyncConflict).toHaveBeenCalledWith(7);
    await waitFor(() => expect(mocks.GetDataNotices.mock.calls.length).toBeGreaterThan(1));
  });
});

describe("BlockingNoticesBanner", () => {
  it("lists the blocking items before an export", async () => {
    mocks.GetDataNotices.mockResolvedValue(page({ employees: [employee("EMP-1", "blocking")], employeeMatches: 1 }));
    render(<BlockingNoticesBanner siteId="ALL" action="les exports" />);
    expect(await screen.findByText("2 élément(s) bloquant(s) avant les exports")).toBeInTheDocument();
    expect(mocks.GetDataNotices).toHaveBeenCalledWith("", "", 30, true);
  });

  it("renders nothing when no item blocks", async () => {
    mocks.GetDataNotices.mockResolvedValue(page({ general: [], employees: [], employeeMatches: 0 }));
    const { container } = render(<BlockingNoticesBanner siteId="ALL" action="le calcul de la paie" />);
    await waitFor(() => expect(mocks.GetDataNotices).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});

describe("deep links", () => {
  it("hands a target to the page that mounts later, once", () => {
    sendNoticeTarget({ scope: "site", entityId: "CASA", field: "rib" });
    const handler = vi.fn();
    const stop = onNoticeTarget("site", handler);
    expect(handler).toHaveBeenCalledWith({ scope: "site", entityId: "CASA", field: "rib" });
    sendNoticeTarget({ scope: "company", entityId: "company", field: "ice" });
    expect(handler).toHaveBeenCalledTimes(1);
    stop();
  });
});
