import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({
  RelayDeviceInfo: vi.fn(),
  RelayDeviceRequest: vi.fn(),
  RelayDeviceCheck: vi.fn(),
  RelayLookupDevice: vi.fn(),
  RelayNearbyDevices: vi.fn(),
  RelayAuthorizeDevice: vi.fn(),
  RelayRevokeDevice: vi.fn(),
  RelayAuthorizedDevices: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...api,
}));

const { DEVICE_POLL_MS, RelayAuthorizeDeviceSection, RelayDeviceJoinSection, keyFingerprint, normalizeDeviceId, validDeviceId } = await import("./relay-device");
import type { RelayStatusInfo } from "./relay-sync";

const device = { deviceId: "7KME-VY23-YD02", os: "Windows", label: "PC-COMPTA", fingerprint: "534 584 120", status: "", kind: "", role: "", sites: "" };
const record = { deviceId: "7KME-VY23-YD02", label: "PC compta Agadir", os: "Windows", firstSeen: Date.UTC(2026, 11, 20, 9), lastSeen: Date.UTC(2026, 11, 22, 9),
  newKeys: false, fingerprint: "534 584 120", status: "", role: "", sites: "", kind: "", authorizedAt: 0 };
const ownerStatus = { configured: true, role: "owner", isOwner: true, protocol: 2, sites: "*", state: "online" } as unknown as RelayStatusInfo;
const run = vi.fn(async (_name: string, action: () => Promise<string | void>) => { await action(); });

const native = window as unknown as { go?: unknown };

beforeEach(() => {
  native.go = {}; // the desktop app: the (mocked) Go bindings
  for (const fn of Object.values(api)) fn.mockReset();
  api.RelayDeviceInfo.mockResolvedValue(device);
  api.RelayDeviceCheck.mockResolvedValue({ ...device, status: "" });
  api.RelayAuthorizedDevices.mockResolvedValue([]);
});

afterEach(() => {
  delete native.go;
});

describe("device IDs", () => {
  it("checks the same check character as the backend (golden vectors of internal/deviceid)", () => {
    expect(validDeviceId("7KMEVY23YD02")).toBe(true);
    expect(validDeviceId("6ga6-rys7-ja3c")).toBe(true);
    expect(validDeviceId("7KMEVY23YD03")).toBe(false); // one wrong character
    expect(validDeviceId("K7MEVY23YD02")).toBe(false); // two swapped
    expect(validDeviceId("7KME")).toBe(false);
    expect(normalizeDeviceId("7kme-vy23-yd0l")).toBe("7KMEVY23YD01");
  });

  it("derives the key code like the backend (shared vectors of internal/deviceid)", () => {
    // vitest runs from frontend/.
    const vectors = JSON.parse(readFileSync(resolve("../internal/deviceid/testdata/fingerprint_vectors.json"), "utf8")) as
      { name: string; keysHash: string; fingerprint: string }[];
    expect(vectors.length).toBeGreaterThanOrEqual(5);
    for (const vector of vectors) expect([vector.name, keyFingerprint(vector.keysHash)]).toEqual([vector.name, vector.fingerprint]);
  });
});

describe("joining poste", () => {
  it("shows its ID, asks once, then checks every 30 s while waiting and stops on leave", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      api.RelayDeviceRequest.mockResolvedValue({ ...device, status: "waiting" });
      // Not asked yet when the section opens; waiting once asked.
      api.RelayDeviceCheck.mockResolvedValueOnce({ ...device, status: "" }).mockResolvedValue({ ...device, status: "waiting" });
      const view = render(<RelayDeviceJoinSection busy="" run={run} />);
      expect(await screen.findByTestId("device-id")).toHaveTextContent("7KME-VY23-YD02");
      expect(screen.getByTestId("device-fingerprint")).toHaveTextContent("534 584 120");
      expect(screen.queryByLabelText(/jeton/i)).toBeNull(); // no token field
      await waitFor(() => expect(api.RelayDeviceCheck).toHaveBeenCalledTimes(1)); // resume on open
      fireEvent.click(screen.getByRole("button", { name: "Rejoindre mon groupe" }));
      await waitFor(() => expect(api.RelayDeviceRequest).toHaveBeenCalledTimes(1));
      expect(await screen.findByRole("status")).toHaveTextContent("7KME-VY23-YD02");
      await vi.advanceTimersByTimeAsync(DEVICE_POLL_MS);
      expect(api.RelayDeviceCheck).toHaveBeenCalledTimes(2);
      expect(api.RelayDeviceRequest).toHaveBeenCalledTimes(1); // no new claim while polling
      view.unmount();
      await vi.advanceTimersByTimeAsync(DEVICE_POLL_MS * 2);
      expect(api.RelayDeviceCheck).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("asks migrate or replace when authorised with local data", async () => {
    api.RelayDeviceRequest.mockResolvedValue({ ...device, status: "authorized", preview: {
      employees: 3, periods: 1, payrollEntries: 3, navette: 0, leaves: 0, punches: 0, talents: 0, hasData: true, needsChoice: true,
      kind: "clone", relayHost: "paie-relay.radex.ma", sites: [{ id: "SITE-01", name: "Siège", employees: 3 }],
    } });
    render(<RelayDeviceJoinSection busy="" run={run} />);
    await screen.findByTestId("device-id");
    fireEvent.click(screen.getByRole("button", { name: "Rejoindre mon groupe" }));
    await screen.findByText("Ce poste contient déjà des données", undefined, { timeout: 3000 }); // slow under a loaded machine
    const confirm = screen.getByRole("button", { name: "Rejoindre le groupe" });
    expect(confirm).toBeDisabled();
    fireEvent.click(screen.getByLabelText(/Repartir des données du groupe/));
    api.RelayDeviceCheck.mockResolvedValue({ ...device, status: "joined" });
    fireEvent.click(confirm);
    await waitFor(() => expect(api.RelayDeviceCheck).toHaveBeenLastCalledWith(expect.objectContaining({ mode: "replace" })));
  });

  it("says plainly when the authorisation was withdrawn", async () => {
    api.RelayDeviceCheck.mockResolvedValue({ ...device, status: "revoked" });
    render(<RelayDeviceJoinSection busy="" run={run} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("retirée");
  });
});

describe("main site: authorise a poste", () => {
  it("refuses a mistyped ID inline without calling the relay", async () => {
    render(<RelayAuthorizeDeviceSection status={ownerStatus} />);
    fireEvent.change(screen.getByLabelText("Identifiant du poste"), { target: { value: "7KME-VY23-YD03" } });
    fireEvent.click(screen.getByRole("button", { name: "Rechercher" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Identifiant invalide");
    expect(api.RelayLookupDevice).not.toHaveBeenCalled();
  });

  it("shows label, OS and first-seen, then authorises a branch on its site", async () => {
    api.RelayLookupDevice.mockResolvedValue(record);
    api.RelayAuthorizeDevice.mockResolvedValue({ ...record, status: "authorized", role: "admin", kind: "branch", sites: "SITE-02" });
    render(<RelayAuthorizeDeviceSection status={ownerStatus} siteIds={["SITE-01", "SITE-02"]} />);
    fireEvent.change(screen.getByLabelText("Identifiant du poste"), { target: { value: "7kme vy23 yd02" } });
    fireEvent.click(screen.getByRole("button", { name: "Rechercher" }));
    expect(await screen.findByText("PC compta Agadir")).toBeInTheDocument();
    expect(screen.getByTestId("record-fingerprint")).toHaveTextContent("534 584 120");
    expect(screen.getByRole("note")).toHaveTextContent("Vérifiez que ce code s’affiche aussi sur le poste à autoriser");
    expect(screen.getByText("Windows")).toBeInTheDocument();
    expect(screen.getByText("Première demande").nextElementSibling?.textContent).not.toBe("");
    fireEvent.click(screen.getByRole("tab", { name: /succursale/i }));
    const authorize = screen.getByRole("button", { name: "Autoriser" });
    expect(authorize).toBeDisabled(); // a branch needs its site
    fireEvent.change(screen.getByLabelText("Site de la succursale"), { target: { value: "site-02" } });
    fireEvent.change(screen.getByLabelText("Rôle"), { target: { value: "admin" } });
    fireEvent.click(authorize);
    await waitFor(() => expect(api.RelayAuthorizeDevice).toHaveBeenCalledWith({
      deviceId: "7KME-VY23-YD02", role: "admin", kind: "branch", sites: "SITE-02", confirmNewKeys: false,
    }));
    expect(await screen.findByText(/7KME-VY23-YD02 autorisé/)).toBeInTheDocument();
  });

  it("new keys need the « nouvelle installation » confirmation", async () => {
    api.RelayLookupDevice.mockResolvedValue({ ...record, newKeys: true });
    api.RelayAuthorizeDevice.mockResolvedValue({ ...record, status: "authorized", role: "paie", kind: "clone", sites: "*" });
    render(<RelayAuthorizeDeviceSection status={ownerStatus} />);
    fireEvent.change(screen.getByLabelText("Identifiant du poste"), { target: { value: "7KMEVY23YD02" } });
    fireEvent.click(screen.getByRole("button", { name: "Rechercher" }));
    await screen.findByText(/nouvelles clés/);
    const authorize = screen.getByRole("button", { name: "Autoriser" });
    expect(authorize).toBeDisabled();
    fireEvent.click(screen.getByLabelText("Nouvelle installation de ce poste"));
    fireEvent.click(authorize);
    await waitFor(() => expect(api.RelayAuthorizeDevice).toHaveBeenCalledWith(expect.objectContaining({ kind: "clone", sites: "*", confirmNewKeys: true })));
  });

  it("keys that do not match their ID cannot be authorised", async () => {
    api.RelayLookupDevice.mockResolvedValue({ ...record, fingerprint: "" });
    render(<RelayAuthorizeDeviceSection status={ownerStatus} />);
    fireEvent.change(screen.getByLabelText("Identifiant du poste"), { target: { value: "7KMEVY23YD02" } });
    fireEvent.click(screen.getByRole("button", { name: "Rechercher" }));
    expect(await screen.findByText(/Clés du poste incohérentes/)).toBeInTheDocument();
    expect(screen.queryByRole("note")).toBeNull();
    expect(screen.getByRole("button", { name: "Autoriser" })).toBeDisabled();
  });

  it("lists authorised postes and withdraws one", async () => {
    api.RelayAuthorizedDevices.mockResolvedValue([{ deviceId: "7KME-VY23-YD02", label: "PC compta", role: "paie", sites: "*", kind: "clone", os: "Windows", status: "authorized", at: 1, kid: "66687aadf862bd776c8fc18b8e9f8e20", by: "o" }]);
    render(<RelayAuthorizeDeviceSection status={ownerStatus} />);
    fireEvent.click(await screen.findByRole("button", { name: "Retirer l’autorisation" }));
    await waitFor(() => expect(api.RelayRevokeDevice).toHaveBeenCalledWith("7KME-VY23-YD02"));
  });
});

describe("browser preview (no Go backend)", () => {
  it("shows sample postes and never calls the bindings", async () => {
    delete native.go;
    render(<RelayAuthorizeDeviceSection status={ownerStatus} />);
    expect(await screen.findByText("PC-RH-SIEGE")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Postes qui demandent à rejoindre" }));
    fireEvent.click(await screen.findByRole("button", { name: "PC-COMPTA-AGADIR" }));
    expect(screen.getByTestId("record-fingerprint")).toHaveTextContent("847 481 241");
    for (const fn of Object.values(api)) expect(fn).not.toHaveBeenCalled();
  });
});
