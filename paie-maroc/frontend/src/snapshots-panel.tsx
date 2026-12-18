import { useCallback, useEffect, useState } from "react";
import { GetSnapshotStatus, RestoreSnapshot, SetSnapshotLimit, TakeSnapshotNow } from "../wailsjs/go/main/App";
import "./snapshots-panel.css";
import { t } from "./i18n";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";

// Paramètres › Sauvegardes › Snapshots automatiques: one verified snapshot a
// day (15 kept) and one before every risky operation, in the user's data
// folder. Restoring one snapshots the current state first.

export type SnapshotItem = {
  name: string;
  kind: string;
  reason: string;
  createdAt: string;
  size: number;
  sha256: string;
  employees: number;
  periods: number;
  lastMonth: string;
  problem?: string;
};

export type SnapshotStatus = {
  dir: string;
  snapshots: SnapshotItem[];
  totalSize: number;
  lastAttemptAt: string;
  lastSuccessAt: string;
  lastError: string;
  lastErrorAt: string;
  failed: boolean;
  stale: boolean;
  keepDaily: number;
  keepDays: number;
  inProgress: boolean;
  integrity: string[];
  emptyWithSnapshot?: SnapshotItem | null;
  limitBytes?: number;
  defaultLimit?: number;
  minLimit?: number;
  overLimit?: boolean;
  daysKept?: number;
  lastSkippedAt?: string;
  lastSkippedReason?: string;
  lastSkippedError?: string;
};

const GB = 1024 * 1024 * 1024;

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} o`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} Ko`;
  if (bytes < GB) return `${(bytes / (1024 * 1024)).toFixed(1).replace(".", ",")} Mo`;
  return `${(bytes / GB).toFixed(2).replace(/\.?0+$/, "").replace(".", ",")} Go`;
}

/** Date and time in the Moroccan format (JJ/MM/AAAA HH:MM). */
export function formatWhen(iso: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${pad(date.getDate())}/${pad(date.getMonth() + 1)}/${date.getFullYear()} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function SnapshotsPanel({ isAdmin, onRestored }: { isAdmin: boolean; onRestored?: () => void }) {
  const [status, setStatus] = useState<SnapshotStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [confirm, setConfirm] = useState<SnapshotItem | null>(null);
  const [limitGB, setLimitGB] = useState("");
  const { sort, onSort } = useSort();
  const sortedSnapshots = useSortedRows(status?.snapshots ?? [], sort, {
    date: (s) => s.createdAt,
    reason: (s) => s.reason || s.name,
    size: (s) => s.size,
  });

  const load = useCallback(async () => {
    if (!isNative() || !isAdmin) return;
    try {
      const next = (await GetSnapshotStatus()) as unknown as SnapshotStatus;
      setStatus(next);
      if (next.limitBytes) setLimitGB(String(Math.round((next.limitBytes / GB) * 100) / 100).replace(".", ","));
    } catch (reason) {
      setMessage(errorText(reason));
    }
  }, [isAdmin]);

  async function saveLimit() {
    const minLimit = status?.minLimit ?? 500 * 1024 * 1024;
    const bytes = Math.round(Number(limitGB.replace(",", ".")) * GB);
    if (!Number.isFinite(bytes) || bytes < minLimit) {
      setMessage(t("snap.limitTooSmall", { min: formatSize(minLimit) }));
      return;
    }
    await run(async () => {
      const next = (await SetSnapshotLimit(bytes)) as unknown as SnapshotStatus;
      setMessage(t("snap.limitSaved", { limit: formatSize(next.limitBytes ?? bytes) }));
    });
  }
  useEffect(() => {
    void load();
  }, [load]);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setMessage("");
    try {
      await action();
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
      void load();
    }
  }

  if (!isAdmin) return null;
  const latest = status?.snapshots.find((item) => !item.problem);
  return (
    <div className="snapshots-panel" aria-labelledby="snapshots-title">
      <h4 id="snapshots-title">{t("snap.snapshotsAutomatiques")}</h4>
      <p className="settings-hint">
        Une copie vérifiée de la base et de la configuration est prise chaque jour (les {status?.keepDaily ?? 15} derniers jours
        sont conservés) et avant chaque opération risquée : restauration, clôture ou réouverture d'un mois, suppression d'un
        mois, imports CSV et navette, report de la navette dans la paie, données de démonstration. Les mises à jour gardent
        en plus leur propre sauvegarde avant migration.
      </p>
      {status?.emptyWithSnapshot && (
        <div className="rx-alert warning" role="alert">
          <strong>{t("snap.laBaseDeDonneesEst")}</strong> alors que le snapshot du {formatWhen(status.emptyWithSnapshot.createdAt)} contient{" "}
          {status.emptyWithSnapshot.employees} salarié(s). Restaurez-le si vos données ont disparu.
        </div>
      )}
      {status && status.integrity.length > 0 && (
        <div className="rx-alert" role="alert">
          <strong>{t("snap.controleDIntegriteAuDemarrage")}</strong> {status.integrity.join(" ; ")}
        </div>
      )}
      {status?.failed && (
        <div className="rx-alert" role="alert">
          <strong>{t("snap.leDernierSnapshotAEchoue")}</strong> ({formatWhen(status.lastErrorAt)}) : {status.lastError}
        </div>
      )}
      {status && !status.failed && status.stale && (
        <div className="rx-alert warning" role="alert">
          {latest
            ? t("snap.aucunSnapshotVerifieDepuisPlus", { createdAt: formatWhen(latest.createdAt) })
            : t("snap.aucunSnapshotVerifiePourL")}
        </div>
      )}
      {status?.overLimit && (
        <div className="rx-alert warning" role="alert">
          {t("snap.overLimit", { limit: formatSize(status.limitBytes ?? 0) })}
        </div>
      )}
      {status?.lastSkippedAt && (
        <div className="rx-alert warning" role="alert">
          {t("snap.skipped", { at: formatWhen(status.lastSkippedAt), reason: status.lastSkippedReason ?? "", error: status.lastSkippedError ?? "" })}
        </div>
      )}
      {status && (
        <p className="settings-hint">
          Dernier succès : {formatWhen(status.lastSuccessAt)} · {status.snapshots.length} snapshot(s) · {formatSize(status.totalSize)} ·
          dossier : <code>{status.dir}</code>
        </p>
      )}
      {status?.limitBytes ? (
        <div className="snapshots-limit">
          <p className="settings-hint">
            {t("snap.usage", { used: formatSize(status.totalSize), limit: formatSize(status.limitBytes), days: status.daysKept ?? 0 })}
          </p>
          <div className="snapshots-limit-row">
            <label className="field pm-control">
              <span className="control-label">{t("snap.limitLabel")}</span>
              <span className="control-shell">
                <input
                  name="snapshotLimit"
                  inputMode="decimal"
                  value={limitGB}
                  disabled={busy}
                  onChange={(event) => setLimitGB(event.target.value)}
                />
              </span>
            </label>
            <button type="button" className="button secondary" disabled={busy} onClick={() => void saveLimit()}>
              {t("snap.limitSave")}
            </button>
          </div>
          <p className="settings-hint">
            {t("snap.limitHint", { min: formatSize(status.minLimit ?? 0), default: formatSize(status.defaultLimit ?? 0) })}
          </p>
        </div>
      ) : null}
      <div className="settings-actions">
        <button type="button" className="button secondary" disabled={busy || status?.inProgress}
          onClick={() => void run(async () => {
            const taken = (await TakeSnapshotNow()) as unknown as SnapshotItem;
            setMessage(t("snap.snapshotVerifie", { name: taken.name, size: formatSize(taken.size) }));
          })}>
          {status?.inProgress ? t("snap.snapshotEnCours") : t("snap.prendreUnSnapshotMaintenant")}
        </button>
      </div>
      {status && status.snapshots.length > 0 && (
        <div className="table-scroll">
        <table className="snapshots-table">
          <thead>
            <tr>
              <SortableTh sortKey="date" sort={sort} onSort={onSort}>{t("app.date")}</SortableTh>
              <SortableTh sortKey="reason" sort={sort} onSort={onSort}>{t("snap.motif")}</SortableTh>
              <SortableTh sortKey="size" sort={sort} onSort={onSort}>{t("relay.taille")}</SortableTh>
              <th aria-label={t("snap.action")} />
            </tr>
          </thead>
          <tbody>
            {sortedSnapshots.map((item) => (
              <tr key={item.name} className={item.problem ? "invalid" : ""}>
                <td>{formatWhen(item.createdAt)}</td>
                <td className="snapshot-reason">
                  {item.reason || item.name}
                  {item.problem ? (
                    <span className="snapshot-problem">{item.problem}</span>
                  ) : (
                    <small>{t("snap.salarieSMois", { employees: item.employees, periods: item.periods, lastMonth: item.lastMonth ? t("snap.lastMonth", { month: item.lastMonth }) : "" })}</small>
                  )}
                </td>
                <td>{formatSize(item.size)}</td>
                <td>
                  <button type="button" className="button secondary small" aria-label={t("snap.restaurerCeSnapshot")} title={t("snap.restaurerCeSnapshot")} disabled={busy || Boolean(item.problem)} onClick={() => setConfirm(item)}>
                    {t("wizard.restore")}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
      )}
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("snap.confirmerLaRestaurationDuSnapshot")}>
          <p>
            <strong>{t("sys.remplacerLaBaseActuelle")}</strong> Le snapshot du {formatWhen(confirm.createdAt)} contient {confirm.employees}{" "}
            salarié(s) et {confirm.periods} mois. Il est vérifié avant la restauration, et un snapshot de l'état actuel est pris
            d'abord ; vous devrez vous reconnecter.
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" disabled={busy} onClick={() => setConfirm(null)}>
              {t("common.cancel")}
            </button>
            <button type="button" className="button danger" disabled={busy}
              onClick={() => void run(async () => {
                const safety = (await RestoreSnapshot(confirm.name)) as unknown as SnapshotItem;
                setConfirm(null);
                setMessage(t("snap.baseRestauree", { name: safety?.name ? t("snap.previousKept", { name: safety.name }) : "" }));
                onRestored?.();
              })}>
              {t("wizard.restore")}
            </button>
          </div>
        </div>
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
    </div>
  );
}
