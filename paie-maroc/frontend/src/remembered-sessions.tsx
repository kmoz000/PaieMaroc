// « Sessions mémorisées » (Accès & droits, administrators): the devices that
// stay signed in (« Rester connecté »), with « Révoquer ». Never a token: the
// server lists user, device and dates only.
import { useEffect, useState } from "react";
import { ListRememberedSessions, RevokeRememberedSession } from "../wailsjs/go/main/App";
import { friendlyError } from "./document-output";
import { formatDateTime, t } from "./i18n";

export type RememberedSession = {
  id: number;
  userId: number;
  userDisplayName: string;
  username: string;
  deviceName: string;
  createdAt: string;
  lastUsedAt: string;
  expiresAt: string;
};

export function RememberedSessionsPanel({ native, notify }: { native: boolean; notify: (value: string) => void }) {
  const [sessions, setSessions] = useState<RememberedSession[]>([]);
  const [busy, setBusy] = useState<number | null>(null);
  const load = () =>
    native ? ListRememberedSessions().then((value) => setSessions((value ?? []) as RememberedSession[])) : Promise.resolve();
  useEffect(() => {
    load().catch((error) => notify(friendlyError(error)));
  }, []);
  async function revoke(session: RememberedSession) {
    if (busy !== null) return;
    setBusy(session.id);
    try {
      await RevokeRememberedSession(session.id);
      await load();
      notify(t("remember.revoked", { displayName: session.userDisplayName }));
    } catch (error) {
      notify(friendlyError(error));
    } finally {
      setBusy(null);
    }
  }
  return (
    <section className="panel users-panel remembered-sessions" aria-labelledby="remembered-sessions-title">
      <div className="panel-head">
        <div>
          <h2 id="remembered-sessions-title">{t("remember.title")}</h2>
          <p>{t("remember.lead")}</p>
        </div>
      </div>
      {sessions.length === 0 ? (
        <p className="remembered-sessions-empty">{t("remember.empty")}</p>
      ) : (
        sessions.map((session) => (
          <div className="user-row" key={session.id}>
            <span>
              <strong>
                {session.userDisplayName} · {session.deviceName || "—"}
              </strong>
              <small>
                @{session.username} ·{" "}
                {t("remember.detail", {
                  lastUsed: formatDateTime(session.lastUsedAt),
                  expires: formatDateTime(session.expiresAt),
                })}
              </small>
            </span>
            <div className="pm-row-actions">
              <button
                type="button"
                className="button secondary small"
                disabled={busy !== null}
                onClick={() => revoke(session)}
              >
                {t("remember.revoke")}
              </button>
            </div>
          </div>
        ))
      )}
    </section>
  );
}
