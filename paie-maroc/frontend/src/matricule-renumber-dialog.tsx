// « Réordonner les matricules » (Paramètres › Numérotation des matricules,
// administrators only): the preview of every old → new matricule per site and
// prefix, the employees left as they are, then one confirmation. The backend
// computes the plan again and refuses if it changed (fingerprint), takes a
// snapshot first and keeps closed months as issued.
import { useEffect, useState } from "react";
import { PreviewMatriculeRenumber, RenumberMatricules } from "../wailsjs/go/main/App";
import { BusyButton } from "./form-controls";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import "./matricule-renumber-dialog.css";

export type RenumberChange = { oldId: string; newId: string; firstName: string; lastName: string; hireDate: string; exited: boolean; siteId?: string };
/** One series (prefix); a scheme without site segment shares it between sites. */
export type RenumberGroup = { siteId: string; sites?: string[]; prefix: string; size: number; changes: RenumberChange[] };
export type RenumberSkip = { id: string; firstName: string; lastName: string; siteId: string; reason: string };
export type RenumberPreview = {
  groups: RenumberGroup[];
  skipped: RenumberSkip[];
  changes: number;
  fingerprint: string;
  blocked?: string[];
};

const fullName = (first: string, last: string) => [last, first].filter(Boolean).join(" ");

export default function MatriculeRenumberDialog({ onClose, onDone }: { onClose: () => void; onDone: (changes: number) => void }) {
  const [preview, setPreview] = useState<RenumberPreview | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    PreviewMatriculeRenumber()
      .then((value) => live && setPreview(value as unknown as RenumberPreview))
      .catch((caught) => live && setError(translateError(caught)));
    return () => {
      live = false;
    };
  }, []);

  const blocked = preview?.blocked ?? [];
  const ready = Boolean(preview && preview.changes > 0 && blocked.length === 0);

  function close() {
    if (!busy) onClose();
  }

  async function confirm() {
    if (!preview || !ready || busy) return;
    setBusy(true);
    setError("");
    try {
      const result = await RenumberMatricules(preview.fingerprint);
      onDone(result.changes);
    } catch (caught) {
      setError(translateError(caught));
      setBusy(false);
    }
  }

  return (
    <div className="backdrop" onMouseDown={close}>
      <div
        className="dialog renumber-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="renumber-dialog-title"
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="dialog-head">
          <div>
            <h2 id="renumber-dialog-title">{t("mat.renumberTitle")}</h2>
          </div>
          <button type="button" onClick={close} disabled={busy} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <div className="renumber-body">
          {!preview && !error && <p role="status">{t("mat.renumberLoading")}</p>}
          {preview && (
            <>
              <p className="renumber-summary" role="status" data-testid="renumber-summary">
                {preview.changes > 0 ? t("mat.renumberCount", { count: preview.changes }) : t("mat.renumberNothing")}
              </p>
              {preview.changes > 0 && <p className="renumber-note">{t("mat.renumberNote")}</p>}
              {blocked.length > 0 && (
                <div className="form-error" role="alert">
                  {t("mat.renumberBlocked", { postes: blocked.join(", ") })}
                </div>
              )}
              {preview.groups.map((group) => (
                <section key={`${group.siteId}|${group.prefix}`} className="renumber-group" aria-label={`${group.siteId} ${group.prefix}`}>
                  <h3>
                    {t("mat.renumberGroup", { site: group.siteId, prefix: group.prefix || "—", count: group.changes.length })}
                  </h3>
                  <div className="renumber-table-wrap">
                    <table className="renumber-table">
                      <thead>
                        <tr>
                          <th scope="col">{t("mat.renumberOld")}</th>
                          <th scope="col">{t("mat.renumberNew")}</th>
                          <th scope="col">{t("mat.renumberName")}</th>
                          <th scope="col">{t("mat.renumberHire")}</th>
                          {(group.sites?.length ?? 0) > 1 && <th scope="col">{t("mat.renumberSite")}</th>}
                        </tr>
                      </thead>
                      <tbody>
                        {group.changes.map((change) => (
                          <tr key={change.oldId}>
                            <td className="mono">{change.oldId}</td>
                            <td className="mono">{change.newId}</td>
                            <td>
                              {fullName(change.firstName, change.lastName)}
                              {change.exited && <span className="renumber-exited"> · {t("mat.renumberExited")}</span>}
                            </td>
                            <td className="mono">{change.hireDate || "—"}</td>
                            {(group.sites?.length ?? 0) > 1 && <td className="mono">{change.siteId}</td>}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </section>
              ))}
              {preview.skipped.length > 0 && (
                <section className="renumber-group" aria-label={t("mat.renumberSkipped", { count: preview.skipped.length })}>
                  <h3>{t("mat.renumberSkipped", { count: preview.skipped.length })}</h3>
                  <ul className="renumber-skipped">
                    {preview.skipped.map((skip) => (
                      <li key={skip.id}>
                        <span className="mono">{skip.id}</span> {fullName(skip.firstName, skip.lastName)} · {skip.reason}
                      </li>
                    ))}
                  </ul>
                </section>
              )}
            </>
          )}
        </div>
        {error && <div className="form-error dialog-error">{error}</div>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close} disabled={busy}>
            {t("common.cancel")}
          </button>
          <BusyButton type="button" className="button primary" busy={busy} busyText={t("mat.renumberBusy")} disabled={!ready} onClick={confirm}>
            {preview && preview.changes > 0 ? t("mat.renumberConfirm", { count: preview.changes }) : t("mat.renumberAction")}
          </BusyButton>
        </div>
      </div>
    </div>
  );
}
