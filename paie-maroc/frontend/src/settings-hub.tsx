import { useEffect, useState } from "react";
import CompanySettingsPage from "./company-settings";
import { BackupPanel, DatabaseStatusPanel, DemoDataPanel, SystemPermissionsPanel } from "./system-settings";
import { RelaySyncPanel } from "./relay-sync";
import TemplateEditor from "./template-editor";
import { UpdatesPanel } from "./updates";
import { getThemePreference, onThemePreferenceChange, setThemePreference, type ThemePreference } from "./theme";
import { useGuide } from "./guide/guide-context";
import { HelpCenter } from "./guide/help-center";
import { HelpTip } from "./guide/help-tip";
import { SetupChecklistPanel } from "./guide/setup-checklist";
import { DiagnosticPanel, PrivacyPanel } from "./privacy-settings";

const tabs = [
  ["company", "Société & comptabilité"],
  ["templates", "Modèles de documents"],
  ["system", "Autorisations système"],
  ["data", "Sauvegarde & données"],
  ["sync", "Synchronisation"],
  ["setup", "Configuration de l’entreprise"],
  ["privacy", "Confidentialité"],
  ["diagnostic", "Diagnostic"],
  ["help", "Aide"],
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
  const { settingsTab: requested, settingsRequest } = useGuide();
  const [tab, setTab] = useState<Tab>(requested ?? "company");
  // Deep links from the setup checklist / help center while already here.
  useEffect(() => {
    if (requested) setTab(requested);
  }, [requested, settingsRequest]);
  // The checklist is admin only (GetSetupChecklist refuses other roles).
  const visibleTabs = tabs.filter(([id]) => id !== "setup" || isAdmin);
  return (
    <div className="settings-hub">
      <div className="settings-hub-bar">
        <div className="segmented settings-tabs" role="tablist" aria-label="Paramètres" data-tour="settings-tabs">
          {visibleTabs.map(([id, label]) => (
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
        {tab === "sync" && (
          <>
            <p className="settings-help-line">
              Jetons de synchronisation et relais <HelpTip topic="relayToken" />
            </p>
            <RelaySyncPanel isAdmin={isAdmin} />
          </>
        )}
        {tab === "setup" && isAdmin && <SetupChecklistPanel placement="settings" />}
        {tab === "help" && <HelpCenter />}
        {tab === "privacy" && <PrivacyPanel />}
        {tab === "diagnostic" && <DiagnosticPanel isAdmin={isAdmin} />}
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
