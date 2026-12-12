import { useEffect, useState } from "react";
import CompanySettingsPage from "./company-settings";
import { BackupPanel, DatabaseStatusPanel, DemoDataPanel, SystemPermissionsPanel } from "./system-settings";
import { RelaySyncPanel } from "./relay-sync";
import TemplateEditor from "./template-editor";
import { UpdatesPanel } from "./updates";
import { getThemePreference, onThemePreferenceChange, setThemePreference, type ThemePreference } from "./theme";

const tabs = [
  ["company", "Société & comptabilité"],
  ["templates", "Modèles de documents"],
  ["system", "Autorisations système"],
  ["data", "Sauvegarde & données"],
  ["sync", "Synchronisation"],
] as const;
type Tab = (typeof tabs)[number][0];

const themeChoices: [ThemePreference, string][] = [
  ["system", "Système"],
  ["light", "Clair"],
  ["dark", "Sombre"],
];

/** Light / dark / follow the system; saved on this computer only. */
export function ThemeSwitcher() {
  const [preference, setPreference] = useState<ThemePreference>(getThemePreference);
  useEffect(() => onThemePreferenceChange(setPreference), []);
  return (
    <div className="theme-switcher">
      <span id="theme-switcher-label">Thème</span>
      <div className="segmented" role="radiogroup" aria-labelledby="theme-switcher-label">
        {themeChoices.map(([value, label]) => (
          <button
            key={value}
            type="button"
            role="radio"
            aria-checked={preference === value}
            className={preference === value ? "active" : ""}
            onClick={() => setThemePreference(value)}
          >
            {label}
          </button>
        ))}
      </div>
    </div>
  );
}

export default function SettingsHub({ isAdmin, notify }: { isAdmin: boolean; notify: (message: string) => void }) {
  const [tab, setTab] = useState<Tab>("company");
  return (
    <div className="settings-hub">
      <div className="settings-hub-bar">
        <div className="segmented settings-tabs" role="tablist" aria-label="Paramètres">
          {tabs.map(([id, label]) => (
            <button key={id} type="button" role="tab" aria-selected={tab === id} className={tab === id ? "active" : ""} onClick={() => setTab(id)}>
              {label}
            </button>
          ))}
        </div>
        <ThemeSwitcher />
      </div>
      <div role="tabpanel">
        {tab === "company" && <CompanySettingsPage isAdmin={isAdmin} notify={notify} />}
        {tab === "templates" && <TemplateEditor isAdmin={isAdmin} />}
        {tab === "system" && <SystemPermissionsPanel isAdmin={isAdmin} />}
        {tab === "sync" && <RelaySyncPanel isAdmin={isAdmin} />}
        {tab === "data" && (
          <div className="settings-stack">
            <UpdatesPanel />
            <DatabaseStatusPanel isAdmin={isAdmin} />
            <BackupPanel isAdmin={isAdmin} onRestored={() => window.location.reload()} />
            <DemoDataPanel isAdmin={isAdmin} onLoaded={() => notify("Données de démonstration installées.")} />
          </div>
        )}
      </div>
    </div>
  );
}
