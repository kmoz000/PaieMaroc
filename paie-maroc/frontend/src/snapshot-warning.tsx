import { useEffect, useState } from "react";
import { AnswerSnapshotWarning } from "../wailsjs/go/main/App";
import { EventsOn } from "../wailsjs/runtime/runtime";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";

// A risky operation whose safety snapshot failed waits for the user's choice
// (app_snapshots.go, event "snapshot-warning"): « Continuer sans sauvegarde »
// runs it unprotected (journal + notifications), « Annuler » cancels it. Not
// answering within 10 minutes cancels too. Mounted once, outside the signed-in
// shell (the first-run wizard runs risky operations too).

export type SnapshotWarning = { id: string; reason: string; error: string; diskFull: boolean };

type Api = {
  subscribe: (handler: (warning: SnapshotWarning) => void) => () => void;
  answer: (id: string, proceed: boolean) => Promise<unknown>;
};

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const nativeApi: Api = {
  subscribe: (handler) => (isNative() ? EventsOn("snapshot-warning", handler) : () => undefined),
  answer: (id, proceed) => AnswerSnapshotWarning(id, proceed),
};

export function SnapshotWarningHost({ api = nativeApi }: { api?: Api }) {
  const [queue, setQueue] = useState<SnapshotWarning[]>([]);
  const [busy, setBusy] = useState(false);
  useEffect(() => api.subscribe((warning) => setQueue((current) => [...current, warning])), [api]);
  const current = queue[0];
  if (!current) return null;
  const reply = async (proceed: boolean) => {
    setBusy(true);
    try {
      await api.answer(current.id, proceed);
    } catch {
      // Expired (already cancelled by the backend): nothing left to answer.
    } finally {
      setBusy(false);
      setQueue((items) => items.filter((item) => item.id !== current.id));
    }
  };
  return (
    <div className="backdrop" role="alertdialog" aria-modal="true" aria-label={t("snapwarn.title")}>
      <div className="dialog compact" onMouseDown={(event) => event.stopPropagation()}>
        <div className="dialog-head">
          <h2>{t("snapwarn.title")}</h2>
        </div>
        <p>{t("snapwarn.body", { reason: current.reason, error: translateError(current.error) })}</p>
        {current.diskFull && <p className="rx-alert warning">{t("snapwarn.diskFull")}</p>}
        <p className="settings-hint">{t("snapwarn.risk")}</p>
        <div className="dialog-actions split">
          <button type="button" className="button secondary" disabled={busy} data-dialog-close onClick={() => void reply(false)}>
            {t("common.cancel")}
          </button>
          <button type="button" className="button danger" disabled={busy} onClick={() => void reply(true)}>
            {t("snapwarn.continue")}
          </button>
        </div>
      </div>
    </div>
  );
}
