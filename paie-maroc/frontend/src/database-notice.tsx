import { useEffect, useState } from "react";
import { DismissDatabaseNotice, GetDatabaseNotice } from "../wailsjs/go/main/App";

/** Where this Windows account's database comes from (moved into the profile, belongs to another account…). */
export type DatabaseNotice = { kind: string; title: string; message: string; source?: string };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

export function DatabaseNoticeView({ notice, onClose }: { notice: DatabaseNotice; onClose?: () => void }) {
  const warning = notice.kind === "autre-compte" || notice.kind === "deja-deplacee" || notice.kind === "deplacement-impossible";
  return (
    <div className={`banner update-banner${warning ? " warning" : ""}`} role="status">
      <div>
        <strong>{notice.title}</strong>
        <small>{notice.message}</small>
      </div>
      {onClose && (
        <div className="update-banner-actions">
          <button type="button" className="button secondary" onClick={onClose}>Fermer</button>
        </div>
      )}
    </div>
  );
}

/** One-time banner until « Fermer ». */
export function DatabaseNoticeBanner() {
  const [notice, setNotice] = useState<DatabaseNotice | null>(null);
  useEffect(() => {
    if (!isNative()) return;
    let active = true;
    GetDatabaseNotice()
      .then((value) => active && value && setNotice(value as DatabaseNotice))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);
  if (!notice) return null;
  return (
    <DatabaseNoticeView
      notice={notice}
      onClose={() => {
        setNotice(null);
        void DismissDatabaseNotice().catch(() => undefined);
      }}
    />
  );
}
