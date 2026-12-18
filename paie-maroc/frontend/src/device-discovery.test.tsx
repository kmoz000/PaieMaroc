import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";

const api = vi.hoisted(() => ({ DiscoverAttendanceDevices: vi.fn() }));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import {
  DiscoverDevicesButton,
  DiscoveredDevicesList,
  discoveredDeviceForm,
  isConfiguredDevice,
  useDeviceDiscovery,
  type DiscoveredDeviceForm,
} from "./device-discovery";

const configured = [{ host: "192.168.1.201", port: 4370 }];

function Harness({ onPick, notify }: { onPick: (form: DiscoveredDeviceForm) => void; notify: (value: string) => void }) {
  const discovery = useDeviceDiscovery(notify);
  const [devices] = useState(configured);
  return (
    <section>
      <DiscoverDevicesButton busy={discovery.busy} onClick={() => void discovery.run()} />
      <DiscoveredDevicesList results={discovery.results} devices={devices} onPick={onPick} />
    </section>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go?: unknown }).go = {};
});
afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

describe("Rechercher sur le réseau (pointeuses)", () => {
  it("lists found terminals, marks configured ones and fills the form from a new one", async () => {
    let resolve: (value: unknown) => void = () => {};
    api.DiscoverAttendanceDevices.mockReturnValue(new Promise((done) => (resolve = done)));
    const onPick = vi.fn();
    render(<Harness onPick={onPick} notify={vi.fn()} />);
    const button = screen.getByRole("button", { name: "Rechercher sur le réseau" });
    await userEvent.click(button);
    // Busy: same button, disabled, label kept in the layout, « Recherche… » announced.
    expect(button).toBeDisabled();
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(within(button).getByText("Recherche…")).toBeInTheDocument();
    expect(within(button).getByText("Rechercher sur le réseau")).toBeInTheDocument();
    resolve([
      { host: "192.168.1.201", port: 4370, serialNumber: "CLQF24001234", model: "MB10-VL", locked: false },
      { host: "192.168.1.205", port: 4370, serialNumber: "BOCK20001", model: "", locked: false },
      { host: "192.168.1.210", port: 4370, serialNumber: "", model: "", locked: true },
    ]);
    await waitFor(() => expect(button).not.toBeDisabled());
    expect(api.DiscoverAttendanceDevices).toHaveBeenCalledTimes(1);
    expect(screen.getByText("Trouvées sur le réseau (3)")).toBeInTheDocument();

    const existing = screen.getByRole("button", { name: /192\.168\.1\.201:4370/ });
    expect(existing).toBeDisabled();
    expect(within(existing).getByText("Déjà ajoutée")).toBeInTheDocument();
    expect(within(existing).getByText("MB10-VL · CLQF24001234")).toBeInTheDocument();

    const locked = screen.getByRole("button", { name: /192\.168\.1\.210:4370/ });
    expect(within(locked).getByText("Clé de communication requise")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /192\.168\.1\.205:4370/ }));
    expect(onPick).toHaveBeenCalledWith({
      name: "Pointeuse 192.168.1.205",
      model: "",
      host: "192.168.1.205",
      port: 4370,
      serialNumber: "BOCK20001",
      protocol: "standalone",
      transport: "lan",
    });
  });

  it("explains what to check when nothing answers", async () => {
    api.DiscoverAttendanceDevices.mockResolvedValue([]);
    render(<Harness onPick={vi.fn()} notify={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Rechercher sur le réseau" }));
    expect(await screen.findByText("Trouvées sur le réseau (0)")).toBeInTheDocument();
    expect(screen.getByText(/même réseau que cet ordinateur.*TCP 4370/)).toBeInTheDocument();
  });

  it("reports a scan error and keeps the button usable", async () => {
    api.DiscoverAttendanceDevices.mockRejectedValue(new Error("une recherche de pointeuses est déjà en cours"));
    const notify = vi.fn();
    render(<Harness onPick={vi.fn()} notify={notify} />);
    const button = screen.getByRole("button", { name: "Rechercher sur le réseau" });
    await userEvent.click(button);
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.stringContaining("déjà en cours")));
    expect(button).not.toBeDisabled();
    expect(screen.queryByText(/Trouvées sur le réseau/)).not.toBeInTheDocument();
  });

  it("shows a demo list in the browser without calling the backend", async () => {
    delete (window as unknown as { go?: unknown }).go;
    render(<Harness onPick={vi.fn()} notify={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Rechercher sur le réseau" }));
    expect(await screen.findByText("Trouvées sur le réseau (2)")).toBeInTheDocument();
    expect(api.DiscoverAttendanceDevices).not.toHaveBeenCalled();
  });

  it("uses the model as name when the terminal gives one and matches host+port", () => {
    expect(discoveredDeviceForm({ host: "10.0.0.9", port: 4370, serialNumber: "X1", model: "SpeedFace-V5L", locked: false }))
      .toMatchObject({ name: "SpeedFace-V5L", model: "SpeedFace-V5L" });
    // No model given: the field is emptied, never left at the form default (MB10-VL).
    expect(discoveredDeviceForm({ host: "10.0.0.8", port: 4370, serialNumber: "", model: "", locked: false }).model).toBe("");
    expect(isConfiguredDevice({ host: "192.168.1.201", port: 4371, serialNumber: "", model: "", locked: false }, configured)).toBe(false);
    expect(isConfiguredDevice({ host: "192.168.1.201", port: 4370, serialNumber: "", model: "", locked: false }, configured)).toBe(true);
  });
});
