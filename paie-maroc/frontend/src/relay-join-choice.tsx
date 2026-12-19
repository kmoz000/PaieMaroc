import { t, type MessageKey } from "./i18n";
import "./relay-join-choice.css";

// Joining a group from a poste that already holds data (app_relay_join.go):
// the counts and local sites are shown and the user picks « Migrer » or
// « Repartir ». No choice is preselected; the parent keeps the confirm button
// disabled until one is made. Both choices take a verified snapshot first.

export type JoinMode = "" | "migrate" | "replace";

export type RelayJoinSiteCount = { id: string; name: string; employees: number };

export type RelayJoinPreviewInfo = {
  employees: number;
  periods: number;
  payrollEntries: number;
  navette: number;
  leaves: number;
  punches: number;
  talents: number;
  sites: RelayJoinSiteCount[] | null;
  hasData: boolean;
  kind: string;
  relayHost: string;
  needsChoice: boolean;
};

export type RelayJoinChoiceValue = { mode: JoinMode; targetSiteId: string; targetSiteName: string };

export const emptyJoinChoice: RelayJoinChoiceValue = { mode: "", targetSiteId: "", targetSiteName: "" };

const COUNTS: [keyof RelayJoinPreviewInfo, MessageKey][] = [
  ["employees", "relay.join.employees"],
  ["periods", "relay.join.periods"],
  ["navette", "relay.join.navette"],
  ["leaves", "relay.join.leaves"],
  ["punches", "relay.join.punches"],
  ["talents", "relay.join.talents"],
];

export function RelayJoinChoice({ preview, value, onChange, disabled = false }: {
  preview: RelayJoinPreviewInfo;
  value: RelayJoinChoiceValue;
  onChange: (next: RelayJoinChoiceValue) => void;
  disabled?: boolean;
}) {
  const branch = preview.kind === "branch";
  const migrate = value.mode === "migrate";
  const sites = preview.sites ?? [];
  return (
    <div className="relay-join-choice" aria-labelledby="relay-join-data-title">
      <h4 id="relay-join-data-title">{t("relay.join.hasData")}</h4>
      <dl className="relay-join-counts">
        {COUNTS.map(([key, label]) => (
          <div key={key}>
            <dt>{t(label)}</dt>
            <dd>{String(preview[key] ?? 0)}</dd>
          </div>
        ))}
      </dl>
      <p className="muted">
        {t("relay.join.localSites")} : {sites.map((site) => t("relay.join.siteCount", { id: site.id, name: site.name, count: site.employees })).join(" · ")}
      </p>
      <fieldset className="rx-choices" disabled={disabled}>
        <legend>{t("relay.join.hasDataHint")}</legend>
        {(
          [
            ["migrate", t("relay.join.migrate"), t("relay.join.migrateHint")],
            ["replace", t("relay.join.replace"), t("relay.join.replaceHint")],
          ] as const
        ).map(([mode, title, text]) => (
          <label key={mode} className={`rx-choice ${value.mode === mode ? "selected" : ""}`}>
            <input type="radio" name="relay-join-mode" value={mode} checked={value.mode === mode}
              onChange={() => onChange({ ...value, mode })} />
            <span>
              <strong>{title}</strong>
              <small>{text}</small>
            </span>
          </label>
        ))}
      </fieldset>
      {/* Always rendered (no layout shift); usable for « Migrer » only. */}
      <div className="settings-grid">
        <label className="field pm-control">
          <span className="control-label">{t("relay.join.targetId")}</span>
          <span className="control-shell">
            <input value={value.targetSiteId} maxLength={32} placeholder="SITE-04" disabled={disabled || !migrate || branch}
              onChange={(e) => onChange({ ...value, targetSiteId: e.target.value.toUpperCase() })} />
          </span>
        </label>
        <label className="field pm-control">
          <span className="control-label">{t("relay.join.targetName")}</span>
          <span className="control-shell">
            <input value={value.targetSiteName} maxLength={80} disabled={disabled || !migrate}
              onChange={(e) => onChange({ ...value, targetSiteName: e.target.value })} />
          </span>
        </label>
      </div>
      <p className="muted">{branch ? t("relay.join.branchSite") : t("relay.join.targetHint")}</p>
      <p className="muted">{t("relay.join.snapshotNote")}</p>
    </div>
  );
}

export type RelayJoinCollision = { kind: string; id: string; name: string; field?: string; with?: string };
export type RelayJoinReport = {
  sites: { from: string; to: string; name: string; existing: boolean }[] | null;
  counts: Record<string, number> | null;
  collisions: RelayJoinCollision[] | null;
  employees: string[] | null;
  monthsKept?: string[] | null;
};
export type RelayJoinCleared = { droppedOutbox: number; pausedUsers: string[] | null; revokedKeys: string[] | null };
export type RelayJoinInfo = {
  mode: string;
  phase: string;
  safetySnapshot: string;
  parkedSnapshot: string;
  report: RelayJoinReport | null;
  cleared?: RelayJoinCleared | null;
  unpublished: number;
  error: string;
};

/** Join progress and outcome in the Synchronisation tab. */
export function RelayJoinProgress({ join, lastSeq, headSeq }: { join: RelayJoinInfo; lastSeq: number; headSeq: number }) {
  const report = join.report;
  const collisions = report?.collisions ?? [];
  // The most recent copy of the data as it was before (taken once admitted).
  const snapshot = join.parkedSnapshot || join.safetySnapshot;
  let line: string;
  switch (join.phase) {
    case "waiting":
      line = t("relay.join.waiting");
      break;
    case "clearing":
    case "cleared":
      line = t("relay.join.receiving", { seq: lastSeq, head: Math.max(headSeq, lastSeq) });
      break;
    case "merged":
      line = t("relay.join.publishing");
      break;
    case "done":
      line = join.mode === "migrate"
        ? t("relay.join.doneMigrate", { count: report?.employees?.length ?? 0 })
        : t("relay.join.doneReplace");
      break;
    default:
      line = "";
  }
  return (
    <div className="relay-join-progress" role="status" aria-live="polite">
      <h4>{t("relay.join.title")}</h4>
      {line && <p>{line}</p>}
      {(report?.sites ?? []).length > 0 && (
        <p className="muted">
          {(report?.sites ?? []).map((site) => t("relay.join.siteMap", { from: site.from, to: site.to })).join(" · ")}
        </p>
      )}
      {collisions.length > 0 && (
        <div className="rx-alert unavailable">
          <p>{t("relay.join.collisions")}</p>
          <ul>
            {collisions.map((item) => (
              <li key={`${item.kind}-${item.id}`}>
                {item.id} · {item.name}
                {item.field && item.field !== "id" && item.with ? ` (${t("relay.join.sameAs", { field: item.field.toUpperCase(), with: item.with })})` : ""}
              </li>
            ))}
          </ul>
        </div>
      )}
      {(report?.monthsKept ?? []).length > 0 && (
        <p className="muted">{t("relay.join.monthsKept", { months: (report?.monthsKept ?? []).join(", ") })}</p>
      )}
      {(join.cleared?.pausedUsers ?? []).length > 0 && (
        <p className="settings-alert">{t("relay.join.pausedUsers", { names: (join.cleared?.pausedUsers ?? []).join(", ") })}</p>
      )}
      {(join.cleared?.revokedKeys ?? []).length > 0 && (
        <p className="settings-alert">{t("relay.join.revokedKeys", { names: (join.cleared?.revokedKeys ?? []).join(", ") })}</p>
      )}
      {join.unpublished > 0 && <p className="muted">{t("relay.join.unpublished", { count: join.unpublished })}</p>}
      {snapshot && <p className="muted">{t("relay.join.snapshotNamed", { name: snapshot })}</p>}
      {join.error && <p className="form-error" role="alert">{join.error}</p>}
    </div>
  );
}
