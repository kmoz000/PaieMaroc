import { useEffect, useState } from "react";
import { GetRestorableSnapshot, RestoreSnapshot } from "../wailsjs/go/main/App";
import { formatWhen } from "./snapshots-panel";
import { t } from "./i18n";
import { BusyButton } from "./form-controls";

// The latest verified snapshot, offered instead of starting empty:
//   - the database opened empty although a snapshot holds data (first-run
//     wizard): « Restaurer ce snapshot »;
//   - the database cannot start (start-up error screen): where it is, so it
//     can be restored once the base is repaired.

export type RestorableSnapshot = {
  name: string;
  reason: string;
  createdAt: string;
  employees: number;
  periods: number;
  lastMonth: string;
  dir: string;
  emptyDatabase: boolean;
};

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

export function useRestorableSnapshot(load: () => Promise<RestorableSnapshot | null> = defaultLoad) {
  const [snapshot, setSnapshot] = useState<RestorableSnapshot | null>(null);
  useEffect(() => {
    let live = true;
    load()
      .then((found) => live && setSnapshot(found || null))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [load]);
  return snapshot;
}

async function defaultLoad(): Promise<RestorableSnapshot | null> {
  if (!isNative()) return null;
  return (await GetRestorableSnapshot()) as unknown as RestorableSnapshot | null;
}

/** First-run wizard on an empty base that has a snapshot with data. */
export function EmptyBaseSnapshotOffer({
  onRestored,
  load = defaultLoad,
  restore = (name: string) => RestoreSnapshot(name) as unknown as Promise<unknown>,
}: {
  onRestored: () => void;
  load?: () => Promise<RestorableSnapshot | null>;
  restore?: (name: string) => Promise<unknown>;
}) {
  const snapshot = useRestorableSnapshot(load);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!snapshot || !snapshot.emptyDatabase) return null;
  return (
    <div className="rx-alert warning" role="alert">
      <p>
        <strong>{t("snap.laBaseDeDonneesEst")}</strong>, mais un snapshot vérifié du {formatWhen(snapshot.createdAt)} contient{" "}
        {snapshot.employees} salarié(s) et {snapshot.periods} mois{snapshot.lastMonth ? ` (dernier : ${snapshot.lastMonth})` : ""}.
        Si vos données ont disparu, restaurez-le au lieu de repartir de zéro.
      </p>
      {error && <p>{error}</p>}
      <div className="rx-wizard-actions">
        <BusyButton busy={busy} busyText={t("wizard.restoring")}
          type="button"
          className="button primary"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            setError("");
            try {
              await restore(snapshot.name);
              onRestored();
            } catch (reason) {
              setError(reason instanceof Error ? reason.message : String(reason));
              setBusy(false);
            }
          }}
        >
          {t("snap.restaurerCeSnapshot")}
        </BusyButton>
      </div>
    </div>
  );
}

/** Start-up error screen: the latest verified snapshot and its folder. */
export function StartupSnapshotHint({ load = defaultLoad }: { load?: () => Promise<RestorableSnapshot | null> }) {
  const snapshot = useRestorableSnapshot(load);
  if (!snapshot) return null;
  return (
    <p className="startup-hint">
      Vos données sont protégées : dernier snapshot vérifié du {formatWhen(snapshot.createdAt)} ({snapshot.employees} salarié(s)),
      dans <code>{snapshot.dir}</code>. Une fois la base réparée, il se restaure depuis Paramètres › Sauvegardes.
    </p>
  );
}
