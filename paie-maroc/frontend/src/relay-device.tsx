import { useCallback, useEffect, useRef, useState } from "react";
import * as bindings from "../wailsjs/go/main/App";
import { intlLocale, t } from "./i18n";
import { relayErrorText, relayRoleLabel, type RelayStatusInfo } from "./relay-sync";
import { RelayJoinChoice, emptyJoinChoice, type RelayJoinChoiceValue, type RelayJoinPreviewInfo } from "./relay-join-choice";
import { Select } from "./ds-select";
import { BusyButton } from "./form-controls";
import "./relay-device.css";

// Joining a sync group by device ID (no invitation token): the joining poste
// shows its ID and asks; the main site types that ID and authorises it.

export type RelayDeviceView = {
  deviceId: string;
  os: string;
  label: string;
  fingerprint: string;
  status: "" | "waiting" | "authorized" | "revoked" | "reconfirm" | "joined";
  kind: string;
  role: string;
  sites: string;
  preview?: RelayJoinPreviewInfo;
};

export type RelayDeviceRecord = {
  deviceId: string;
  label: string;
  os: string;
  firstSeen: number;
  lastSeen: number;
  newKeys: boolean;
  fingerprint: string;
  status: string;
  role: string;
  sites: string;
  kind: string;
  authorizedAt: number;
};

export type RelayAuthorizedDevice = {
  deviceId: string;
  kid: string;
  role: string;
  sites: string;
  kind: string;
  label: string;
  os: string;
  status: string;
  at: number;
};

/** Device IDs: 12 characters, Crockford base32, shown as XXXX-XXXX-XXXX. */
export function normalizeDeviceId(text: string): string {
  return text.toUpperCase().replace(/[\s.-]/g, "").replace(/[IL]/g, "1").replace(/O/g, "0");
}

const ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";

/** Same check character as internal/deviceid (Luhn mod 32). */
export function validDeviceId(text: string): boolean {
  const id = normalizeDeviceId(text);
  if (!/^[0-9A-HJKMNP-TV-Z]{12}$/.test(id)) return false;
  let sum = 0;
  let factor = 2;
  for (let i = 10; i >= 0; i--) {
    const addend = factor * ALPHABET.indexOf(id[i]);
    sum += Math.floor(addend / 32) + (addend % 32);
    factor = factor === 2 ? 1 : 2;
  }
  return ALPHABET[(32 - (sum % 32)) % 32] === id[11];
}

/**
 * Short code of a device's three public keys (keysHash = KeysHash(sig, X25519,
 * ML-KEM), hex): its first 48 bits (12 hex characters, an exact integer in
 * JavaScript) modulo 10^9, as « 123 456 789 ». Same derivation as
 * internal/deviceid.KeyFingerprint; shared vectors in
 * internal/deviceid/testdata/fingerprint_vectors.json. "" when not hex.
 */
export function keyFingerprint(keysHash: string): string {
  const head = keysHash.slice(0, 12);
  if (!/^[0-9a-fA-F]{12}$/.test(head)) return "";
  const code = parseInt(head, 16) % 1_000_000_000;
  const group = (value: number) => String(value).padStart(3, "0");
  return `${group(Math.floor(code / 1_000_000))} ${group(Math.floor(code / 1000) % 1000)} ${group(code % 1000)}`;
}

function formatDate(ms: number): string {
  if (!ms) return "";
  return new Date(ms).toLocaleString(intlLocale(), { dateStyle: "medium", timeStyle: "short" });
}

/** Interval between two checks while waiting for the authorisation. */
export const DEVICE_POLL_MS = 30_000;

type Run = (name: string, action: () => Promise<string | void>) => Promise<void>;

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

// Browser preview (no Go backend): sample postes instead of raw errors. The
// sample keys hash is one of the shared vectors.
const demoKeysHash = "41b93cf58f99add0db25a4eb3a74e9eea9367bab62a795b74cf64b9c0317cb41";
const demoDay = 86_400_000;
const demoRecord = (deviceId: string): RelayDeviceRecord => ({
  deviceId, label: "PC-COMPTA-AGADIR", os: "Windows", firstSeen: Date.now() - 2 * demoDay, lastSeen: Date.now() - 600_000,
  newKeys: false, fingerprint: keyFingerprint(demoKeysHash), status: "", role: "", sites: "", kind: "", authorizedAt: 0,
});
let demoAuthorized: RelayAuthorizedDevice[] = [
  { deviceId: "6GA6-RYS7-JA3C", kid: "630dcd2966c4336691125448bbb25b4f", role: "paie", sites: "*", kind: "clone", label: "PC-RH-SIEGE",
    os: "macOS", status: "authorized", at: Date.now() - 30 * demoDay },
  { deviceId: "8C1D-0A2F-QY7H", kid: "-", role: "lecteur", sites: "SITE-02", kind: "branch", label: "PORTABLE-DG",
    os: "Windows", status: "revoked", at: Date.now() - 9 * demoDay },
];
let demoAsked = false;
const formatId = (id: string) => normalizeDeviceId(id).replace(/(.{4})(?=.)/g, "$1-");
const demoView = (): RelayDeviceView => ({ deviceId: "7KME-VY23-YD02", os: "Windows", label: "PC-COMPTA-AGADIR",
  fingerprint: keyFingerprint(demoKeysHash), status: demoAsked ? "waiting" : "", kind: "", role: "", sites: "" });
const demoApi = {
  RelayDeviceInfo: async () => demoView(),
  RelayDeviceCheck: async () => demoView(),
  RelayDeviceRequest: async () => {
    demoAsked = true;
    return demoView();
  },
  RelayLookupDevice: async (id: string) => demoRecord(formatId(id)),
  RelayNearbyDevices: async () => [demoRecord("7KME-VY23-YD02")],
  RelayAuthorizeDevice: async (input: { deviceId: string; role: string; kind: string; sites: string }) => {
    const saved = { ...demoRecord(input.deviceId), status: "authorized", role: input.role, kind: input.kind, sites: input.sites, authorizedAt: Date.now() };
    demoAuthorized = [{ deviceId: saved.deviceId, kid: "", role: saved.role, sites: saved.sites, kind: saved.kind, label: saved.label, os: saved.os,
      status: "authorized", at: saved.authorizedAt }, ...demoAuthorized.filter((device) => device.deviceId !== saved.deviceId)];
    return saved;
  },
  RelayRevokeDevice: async (id: string) => {
    demoAuthorized = demoAuthorized.map((device) => (device.deviceId === id ? { ...device, status: "revoked", at: Date.now() } : device));
  },
  RelayAuthorizedDevices: async () => demoAuthorized,
};
/** The Go bindings, or the sample postes of the browser preview. */
const api = new Proxy(demoApi, {
  get: (demo, name: keyof typeof demoApi) => (isNative() ? (bindings[name] as unknown) : demo[name]),
}) as unknown as typeof bindings;

/** The joining poste: its device ID and « Rejoindre mon groupe ». */
export function RelayDeviceJoinSection({ busy, run }: { busy: string; run: Run }) {
  const [info, setInfo] = useState<RelayDeviceView | null>(null);
  const [label, setLabel] = useState("");
  const [view, setView] = useState<RelayDeviceView | null>(null);
  const [choice, setChoice] = useState<RelayJoinChoiceValue>(emptyJoinChoice);
  const [error, setError] = useState("");
  const inFlight = useRef(false);

  useEffect(() => {
    let live = true;
    api.RelayDeviceInfo()
      .then((value) => {
        if (!live) return;
        const device = value as unknown as RelayDeviceView;
        setInfo(device);
        setLabel((current) => current || device.label);
        // A request sent earlier (wizard, previous visit): resume it.
        return api.RelayDeviceCheck({ token: "", instanceLabel: device.label, ...emptyJoinChoice } as never).then((value) => {
          const next = value as unknown as RelayDeviceView;
          if (live && next.status) setView(next);
        });
      })
      .catch((reason) => live && setError(relayErrorText(reason)));
    return () => {
      live = false;
    };
  }, []);

  const check = useCallback(async (claim: boolean, picked: RelayJoinChoiceValue) => {
    if (inFlight.current) return;
    inFlight.current = true;
    try {
      const input = { token: "", instanceLabel: label, ...picked };
      const next = (claim ? await api.RelayDeviceRequest(input as never) : await api.RelayDeviceCheck(input as never)) as unknown as RelayDeviceView;
      setView(next);
      setError("");
      return next;
    } finally {
      inFlight.current = false;
    }
  }, [label]);

  // Waiting: one check every 30 s, one request in flight, stopped on leave.
  const waiting = view?.status === "waiting";
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(() => {
      check(false, emptyJoinChoice).catch((reason) => setError(relayErrorText(reason)));
    }, DEVICE_POLL_MS);
    return () => window.clearInterval(timer);
  }, [waiting, check]);

  const ask = (picked: RelayJoinChoiceValue) =>
    run("device-join", async () => {
      setError("");
      try {
        const next = await check(view === null || view.status === "", picked);
        if (next?.status === "joined") return t("relay.device.joined");
      } catch (reason) {
        setError(relayErrorText(reason));
      }
    });

  const status = view?.status ?? "";
  return (
    <section className="panel settings-section" aria-labelledby="relay-device-join-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-device-join-title">{t("wizard.path.join")}</h3>
          <p>{t("relay.device.joinHelp")}</p>
        </div>
      </header>
      <dl className="relay-device-id">
        <div>
          <dt>{t("relay.device.idLabel")}</dt>
          <dd><code data-testid="device-id">{info?.deviceId ?? "…"}</code>{info?.os ? <span className="muted"> · {info.os}</span> : null}</dd>
        </div>
        <div>
          <dt>{t("relay.device.fingerprintLabel")}</dt>
          <dd><code data-testid="device-fingerprint">{info?.fingerprint || "…"}</code></dd>
        </div>
      </dl>
      <p className="muted relay-device-hint">{t("relay.device.fingerprintHelp")}</p>
      <div className="settings-actions settings-inline">
        <label className="field pm-control">
          <span className="control-label">{t("wizard.instanceName")}</span>
          <span className="control-shell"><input value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} /></span>
        </label>
        <BusyButton busy={busy === "device-join" && !view?.preview} busyText={t("relay.device.asking")} type="button" className="button primary"
          disabled={busy !== "" || !info || Boolean(view?.preview)} onClick={() => void ask(emptyJoinChoice)}>
          {t("relay.device.joinButton")}
        </BusyButton>
      </div>
      {status === "waiting" && <p className="muted" role="status">{t("relay.device.waiting", { id: info?.deviceId ?? "" })}</p>}
      {status === "revoked" && <p className="form-error" role="alert">{t("relay.device.revoked")}</p>}
      {status === "reconfirm" && <p className="rx-alert warning" role="status">{t("relay.device.reconfirm")}</p>}
      {view?.preview && (
        <>
          <RelayJoinChoice preview={view.preview} value={choice} onChange={setChoice} disabled={busy !== ""} />
          <div className="settings-actions">
            <button type="button" className="button secondary" disabled={busy !== ""}
              onClick={() => { setView(null); setChoice(emptyJoinChoice); }}>{t("common.cancel")}</button>
            <BusyButton busy={busy === "device-join"} busyText={t("auth.signingIn")} type="button" className="button primary"
              disabled={busy !== "" || choice.mode === ""} onClick={() => void ask(choice)}>
              {t("relay.join.confirm")}
            </BusyButton>
          </div>
        </>
      )}
      {error && <p className="form-error" role="alert">{error}</p>}
    </section>
  );
}

/** Main site: « Autoriser un poste » by the exact ID shown on it. */
export function RelayAuthorizeDeviceSection({ status, siteIds = [] }: { status: RelayStatusInfo; siteIds?: string[] }) {
  const canBranch = status.isOwner;
  const [deviceId, setDeviceId] = useState("");
  const [idError, setIdError] = useState("");
  const [record, setRecord] = useState<RelayDeviceRecord | null>(null);
  const [nearby, setNearby] = useState<RelayDeviceRecord[] | null>(null);
  const [kind, setKind] = useState<"clone" | "branch">("clone");
  const [site, setSite] = useState("");
  const [cloneSite, setCloneSite] = useState("*");
  const [role, setRole] = useState("paie");
  const [confirmNewKeys, setConfirmNewKeys] = useState(false);
  const [list, setList] = useState<RelayAuthorizedDevice[]>([]);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const branch = canBranch && kind === "branch";
  const branchChoices = siteIds.filter((id) => id !== "SITE-01");

  const reload = useCallback(() => {
    api.RelayAuthorizedDevices()
      .then((value) => setList((value ?? []) as unknown as RelayAuthorizedDevice[]))
      .catch(() => undefined);
  }, []);
  useEffect(reload, [reload]);

  const act = async (name: string, action: () => Promise<void>) => {
    setBusy(name);
    setError("");
    setDone("");
    try {
      await action();
    } catch (reason) {
      setError(relayErrorText(reason));
    } finally {
      setBusy("");
    }
  };

  const lookup = (id: string) => {
    if (!validDeviceId(id)) {
      setIdError(t("relay.device.idInvalid"));
      return;
    }
    setIdError("");
    void act("lookup", async () => {
      const found = (await api.RelayLookupDevice(id)) as unknown as RelayDeviceRecord;
      setRecord(found);
      setConfirmNewKeys(false);
    });
  };

  return (
    <section className="panel settings-section settings-wide" aria-labelledby="relay-device-authorize-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-device-authorize-title">{t("relay.device.authorizeTitle")}</h3>
          <p>{t("relay.device.authorizeHelp")}</p>
        </div>
      </header>
      <div className="settings-actions settings-inline">
        <label className="field pm-control">
          <span className="control-label">{t("relay.device.idLabel")}</span>
          <span className="control-shell">
            <input value={deviceId} maxLength={20} spellCheck={false} autoComplete="off" aria-invalid={idError ? true : undefined}
              onChange={(e) => { setDeviceId(e.target.value); setIdError(""); setRecord(null); }} />
          </span>
        </label>
        <BusyButton busy={busy === "lookup"} busyText={t("relay.device.looking")} type="button" className="button secondary"
          disabled={busy !== "" || !deviceId.trim()} onClick={() => lookup(deviceId)}>
          {t("relay.device.lookup")}
        </BusyButton>
        <BusyButton busy={busy === "nearby"} busyText={t("relay.device.looking")} type="button" className="button secondary"
          disabled={busy !== ""} onClick={() => void act("nearby", async () => {
            setNearby(((await api.RelayNearbyDevices()) ?? []) as unknown as RelayDeviceRecord[]);
          })}>
          {t("relay.device.nearby")}
        </BusyButton>
      </div>
      {idError && <p className="form-error" role="alert">{idError}</p>}
      {nearby && (
        nearby.length === 0
          ? <p className="muted">{t("relay.device.nearbyNone")}</p>
          : (
            <ul className="relay-device-nearby" aria-label={t("relay.device.nearby")}>
              {nearby.map((device) => (
                <li key={device.deviceId}>
                  <button type="button" className="button secondary" disabled={busy !== ""}
                    onClick={() => { setDeviceId(device.deviceId); setRecord(device); setNearby(null); setConfirmNewKeys(false); }}>
                    {device.label || device.deviceId}
                  </button>
                  <span className="muted"> {device.deviceId} · {device.os} · {t("relay.device.firstSeen", { date: formatDate(device.firstSeen) })}</span>
                </li>
              ))}
            </ul>
          )
      )}
      {record && (
        <>
          <dl className="relay-device-record">
            <dt>{t("relay.device.fingerprintLabel")}</dt>
            <dd>
              {record.fingerprint
                ? <code className="relay-device-fingerprint" data-testid="record-fingerprint">{record.fingerprint}</code>
                : <span className="form-error">{t("relay.device.fingerprintMissing")}</span>}
            </dd>
            <dt>{t("relay.device.posteLabel")}</dt><dd>{record.label || "—"}</dd>
            <dt>{t("relay.device.os")}</dt><dd>{record.os || "—"}</dd>
            <dt>{t("relay.device.firstSeenLabel")}</dt><dd>{formatDate(record.firstSeen)}</dd>
            <dt>{t("relay.device.lastSeenLabel")}</dt><dd>{formatDate(record.lastSeen)}</dd>
            {record.status && (
              <>
                <dt>{t("relay.device.current")}</dt>
                <dd>{record.status === "revoked" ? t("relay.device.statusRevoked") : t("relay.device.statusAuthorized", { role: relayRoleLabel[record.role] ?? record.role })}</dd>
              </>
            )}
          </dl>
          {record.fingerprint && <p className="rx-alert relay-device-check" role="note">{t("relay.device.fingerprintCheck")}</p>}
          {record.newKeys && (
            <>
              <p className="rx-alert warning" role="status">{t("relay.device.newKeysWarning")}</p>
              <label className="pm-check">
                <input type="checkbox" checked={confirmNewKeys} onChange={(e) => setConfirmNewKeys(e.target.checked)} />
                <span>{t("relay.device.newKeysConfirm")}</span>
              </label>
            </>
          )}
          <div className="folder-tabs" role="tablist" aria-label={t("relay.v2.kindLabel")}>
            <button type="button" role="tab" aria-selected={!branch} className={!branch ? "active" : ""} onClick={() => setKind("clone")}>
              {t("relay.v2.kind.clone")}
            </button>
            {canBranch && (
              <button type="button" role="tab" aria-selected={branch} className={branch ? "active" : ""} onClick={() => setKind("branch")}>
                {t("relay.v2.kind.branch")}
              </button>
            )}
          </div>
          <p className="muted">{branch ? t("relay.v2.kind.branchHelp") : t("relay.v2.kind.cloneHelp")}</p>
          <div className="settings-actions settings-inline">
            {branch && (
              <label className="field pm-control">
                <span className="control-label">{t("relay.device.site")}</span>
                <span className="control-shell">
                  <input list="relay-device-sites" value={site} maxLength={40} onChange={(e) => setSite(e.target.value.toUpperCase())} />
                  <datalist id="relay-device-sites">
                    {branchChoices.map((id) => <option key={id} value={id} />)}
                  </datalist>
                </span>
              </label>
            )}
            {!branch && (
              <label className="field pm-control">
                <span className="control-label">{t("relay.device.cloneSites")}</span>
                <span className="control-shell">
                  <Select value={cloneSite} onChange={(e) => setCloneSite(e.target.value)}>
                    <option value="*">{t("relay.device.allSites")}</option>
                    {siteIds.map((id) => <option key={id} value={id}>{id}</option>)}
                  </Select>
                </span>
              </label>
            )}
            <label className="field pm-control">
              <span className="control-label">{t("app.role")}</span>
              <span className="control-shell">
                <Select value={role} onChange={(e) => setRole(e.target.value)}>
                  {status.role === "owner" && <option value="admin">{relayRoleLabel.admin}</option>}
                  <option value="paie">{relayRoleLabel.paie}</option>
                  <option value="lecteur">{relayRoleLabel.lecteur}</option>
                </Select>
              </span>
            </label>
            <BusyButton busy={busy === "authorize"} busyText={t("relay.device.authorizing")} type="button" className="button primary"
              disabled={busy !== "" || !record.fingerprint || (branch && !site.trim()) || (record.newKeys && !confirmNewKeys)}
              onClick={() => void act("authorize", async () => {
                const saved = (await api.RelayAuthorizeDevice({
                  deviceId: record.deviceId, role, kind: branch ? "branch" : "clone", sites: branch ? site.trim() : cloneSite, confirmNewKeys,
                } as never)) as unknown as RelayDeviceRecord;
                setRecord(saved);
                setDone(t("relay.device.authorized", { id: saved.deviceId }));
                reload();
              })}>
              {t("relay.device.authorize")}
            </BusyButton>
          </div>
        </>
      )}
      {done && <p className="muted" role="status">{done}</p>}
      {error && <p className="form-error" role="alert">{error}</p>}
      {list.length > 0 && (
        <div className="relay-device-list">
        <h4 id="relay-device-list-title" className="control-label">{t("relay.device.listTitle")}</h4>
        <div className="table-scroll">
        <table className="data-table" aria-labelledby="relay-device-list-title">
          <thead>
            <tr>
              <th scope="col">{t("relay.device.posteLabel")}</th>
              <th scope="col">{t("relay.device.idLabel")}</th>
              <th scope="col">{t("app.role")}</th>
              <th scope="col">{t("relay.device.current")}</th>
              <th scope="col"><span className="visually-hidden">{t("relay.device.revoke")}</span></th>
            </tr>
          </thead>
          <tbody>
            {list.map((device) => (
              <tr key={device.deviceId}>
                <td>{device.label || "—"}</td>
                <td><code>{device.deviceId}</code></td>
                <td>{relayRoleLabel[device.role] ?? device.role}</td>
                <td>{device.status === "revoked" ? t("relay.device.statusRevoked") : formatDate(device.at)}</td>
                <td>
                  {device.status !== "revoked" && (
                    <div className="row-actions">
                    <button type="button" className="button secondary" disabled={busy !== ""}
                      onClick={() => void act("revoke", async () => {
                        await api.RelayRevokeDevice(device.deviceId);
                        reload();
                      })}>
                      {t("relay.device.revoke")}
                    </button>
                    </div>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
        </div>
      )}
    </section>
  );
}

const previewOwner = { configured: true, enabled: true, connected: true, state: "online", role: "owner", sites: "*", isOwner: true, protocol: 2 } as RelayStatusInfo;

/**
 * Browser preview (no Go backend): the two sides of a join by device ID with
 * sample postes, one at a time like in the desktop app.
 */
export function RelayDevicePreview() {
  const [side, setSide] = useState<"join" | "authorize">("authorize");
  const [busy, setBusy] = useState("");
  const run: Run = async (name, action) => {
    setBusy(name);
    try {
      await action();
    } finally {
      setBusy("");
    }
  };
  return (
    <div className="settings-stack">
      <section className="panel settings-section">
        <p className="muted">{t("relay.disponibleDansLApplicationDe")}</p>
        <div className="folder-tabs relay-device-preview-tabs" role="tablist" aria-label={t("settings.tab.sync")}>
          <button type="button" role="tab" data-side="authorize" aria-selected={side === "authorize"} className={side === "authorize" ? "active" : ""}
            onClick={() => setSide("authorize")}>
            {t("relay.device.authorizeTitle")}
          </button>
          <button type="button" role="tab" data-side="join" aria-selected={side === "join"} className={side === "join" ? "active" : ""}
            onClick={() => setSide("join")}>
            {t("wizard.path.join")}
          </button>
        </div>
      </section>
      {side === "join"
        ? <RelayDeviceJoinSection busy={busy} run={run} />
        : <RelayAuthorizeDeviceSection status={previewOwner} siteIds={["SITE-01", "SITE-02", "SITE-03"]} />}
    </div>
  );
}
