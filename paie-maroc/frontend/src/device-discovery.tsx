import { useRef, useState } from "react";
import { DiscoverAttendanceDevices } from "../wailsjs/go/main/App";
import { BusyButton } from "./form-controls";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import "./device-discovery.css";

/** A ZKTeco terminal that answered the handshake on the local network. */
export type DiscoveredDevice = {
  host: string;
  port: number;
  serialNumber: string;
  model: string;
  /** The terminal asks for a communication key. */
  locked: boolean;
};

/** Fields of the « Nouvelle pointeuse » form filled from a found terminal. */
export type DiscoveredDeviceForm = {
  name: string;
  model: string;
  host: string;
  port: number;
  serialNumber: string;
  protocol: "standalone";
  transport: "lan";
};

/** Browser (non-native) mode: two sample terminals, the first one already configured in the demo list. */
export const demoDiscoveredDevices: DiscoveredDevice[] = [
  { host: "192.168.1.201", port: 4370, serialNumber: "CLQF24001234", model: "MB10-VL", locked: false },
  { host: "192.168.1.202", port: 4370, serialNumber: "", model: "", locked: true },
];

const isNativeApp = () => Boolean((window as unknown as { go?: unknown }).go);

export function isConfiguredDevice(found: DiscoveredDevice, devices: { host: string; port: number }[]): boolean {
  const host = found.host.trim().toLowerCase();
  return devices.some((device) => device.host.trim().toLowerCase() === host && Number(device.port) === found.port);
}

export function discoveredDeviceForm(found: DiscoveredDevice): DiscoveredDeviceForm {
  const model = found.model.trim();
  return {
    name: model || t("app.discoverDefaultName", { host: found.host }),
    // Always set: a terminal that gives no model must not keep the form's default.
    model,
    host: found.host,
    port: found.port,
    serialNumber: found.serialNumber,
    protocol: "standalone",
    transport: "lan",
  };
}

/** One network scan at a time; results stay null until the first scan ends. */
export function useDeviceDiscovery(notify: (value: string) => void) {
  const [busy, setBusy] = useState(false),
    [results, setResults] = useState<DiscoveredDevice[] | null>(null);
  const running = useRef(false);
  async function run() {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    try {
      const found = isNativeApp()
        ? ((await DiscoverAttendanceDevices()) as DiscoveredDevice[])
        : demoDiscoveredDevices;
      setResults(found || []);
    } catch (error) {
      notify(translateError(error));
    } finally {
      running.current = false;
      setBusy(false);
    }
  }
  return { busy, results, run };
}

export function DiscoverDevicesButton({ busy, onClick }: { busy: boolean; onClick: () => void }) {
  return (
    <BusyButton
      type="button"
      busy={busy}
      busyText={t("app.discoverSearching")}
      className="button secondary"
      onClick={onClick}
    >
      {t("app.discoverSearch")}
    </BusyButton>
  );
}

export function DiscoveredDevicesList({
  results,
  devices,
  onPick,
}: {
  results: DiscoveredDevice[] | null;
  devices: { host: string; port: number }[];
  onPick: (form: DiscoveredDeviceForm) => void;
}) {
  if (results === null) return null;
  return (
    <div className="discovered-devices" role="group" aria-label={t("app.discoverFound", { count: results.length })}>
      <p className="discovered-devices-title">{t("app.discoverFound", { count: results.length })}</p>
      {results.length === 0 && <p className="discovered-devices-empty">{t("app.discoverNone")}</p>}
      {results.map((found) => {
        const configured = isConfiguredDevice(found, devices);
        const address = `${found.host}:${found.port}`;
        const detail = found.locked
          ? t("app.discoverLocked")
          : [found.model.trim() || t("app.discoverUnknownModel"), found.serialNumber || t("app.discoverNoSerial")].join(" · ");
        return (
          <button
            key={address}
            type="button"
            disabled={configured}
            onClick={() => onPick(discoveredDeviceForm(found))}
          >
            <span>
              <strong>{address}</strong>
              <small>{detail}</small>
            </span>
            <em className={`badge ${configured ? "neutral" : "success"}`}>
              {configured ? t("app.discoverAlready") : t("app.discoverToAdd")}
            </em>
          </button>
        );
      })}
    </div>
  );
}
