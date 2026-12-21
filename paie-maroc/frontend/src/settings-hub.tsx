import { useEffect, useState } from "react";
import CompanySettingsPage from "./company-settings";
import { MatriculeSettingsPanel } from "./matricule-settings";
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
import { t, type MessageKey } from "./i18n";
import { LanguageSwitcher } from "./i18n/language-switcher";
import { focusFieldWhenReady, onNoticeTarget } from "./notifications/data-notices";
import { Select } from "./ds-select";
import { McpSettingsPanel } from "./mcp-settings";
import { ModificationsTab } from "./modifications-tab";
import { ListChangeLog } from "../wailsjs/go/main/App";
import { guardLeave } from "./unsaved-changes";

// Labels are i18n keys, resolved at render (the language can change at runtime).
const tabs = [
  ["company", "settings.tab.company"],
  ["templates", "settings.tab.templates"],
  ["system", "settings.tab.system"],
  ["data", "settings.tab.data"],
  ["sync", "settings.tab.sync"],
  ["mcp", "settings.tab.mcp"],
  ["modifications", "settings.tab.modifications"],
  ["setup", "settings.tab.setup"],
  ["privacy", "settings.tab.privacy"],
  ["diagnostic", "settings.tab.diagnostic"],
  ["help", "settings.tab.help"],
] as const satisfies readonly (readonly [string, MessageKey])[];
type Tab = (typeof tabs)[number][0];

const themeChoices: [ThemePreference, MessageKey][] = [
  ["system", "theme.system"],
  ["light", "theme.light"],
  ["dark", "theme.dark"],
];

/** Light / dark / follow the system; saved on this computer only. */
export function ThemeSwitcher() {
  const [preference, setPreference] = useState<ThemePreference>(getThemePreference);
  useEffect(() => onThemePreferenceChange(setPreference), []);
  return (
    <label className="theme-switcher">
      <span>{t("theme.label")}</span>
      <span className="control-shell switcher-select">
        <Select value={preference} onChange={(event) => setThemePreference(event.target.value as ThemePreference)}>
          {themeChoices.map(([value, label]) => (
            <option key={value} value={value}>
              {t(label)}
            </option>
          ))}
        </Select>
      </span>
    </label>
  );
}

export default function SettingsHub({ isAdmin, notify }: { isAdmin: boolean; notify: (message: string) => void }) {
  const { settingsTab: requested, settingsRequest } = useGuide();
  const [tab, setTab] = useState<Tab>(requested ?? "company");
  // Deep links from the setup checklist / help center while already here.
  useEffect(() => {
    if (requested) guardLeave(() => setTab(requested));
  }, [requested, settingsRequest]);
  // « Compléter » on the snapshots notice: the snapshots panel (Données).
  useEffect(
    () =>
      onNoticeTarget("system", () =>
        guardLeave(() => {
          setTab("data");
          focusFieldWhenReady("snapshotLimit");
        }),
      ),
    [],
  );
  // The checklist is admin only (GetSetupChecklist refuses other roles).
  const visibleTabs = tabs.filter(([id]) => (id !== "setup" && id !== "mcp" && id !== "modifications") || isAdmin);
  return (
    <div className="settings-hub settings-hub-side">
      {/* Eleven sections: a vertical list, as in the OS settings apps. A
          horizontal bar wrapped onto three rows beside Thème / Langue. */}
      <div className="settings-nav">
        <div className="settings-tabs" role="tablist" aria-orientation="vertical" aria-label={t("settings.aria")} data-tour="settings-tabs">
          {visibleTabs.map(([id, label]) => (
            <button key={id} type="button" role="tab" aria-selected={tab === id} className={tab === id ? "active" : ""} title={t(label)} onClick={() => guardLeave(() => setTab(id))}>
              {t(label)}
            </button>
          ))}
        </div>
        <div className="settings-nav-prefs">
          <ThemeSwitcher />
          <LanguageSwitcher />
        </div>
      </div>
      <div className="folder-body" role="tabpanel">
        {tab === "company" && (
          <>
            <CompanySettingsPage isAdmin={isAdmin} notify={notify} />
            <MatriculeSettingsPanel isAdmin={isAdmin} notify={notify} />
          </>
        )}
        {tab === "templates" && <TemplateEditor isAdmin={isAdmin} />}
        {tab === "system" && <SystemPermissionsPanel isAdmin={isAdmin} />}
        {tab === "sync" && (
          <>
            <p className="settings-help-line">
              {t("settings.syncHelp")} <HelpTip topic="relayToken" />
            </p>
            <RelaySyncPanel isAdmin={isAdmin} />
          </>
        )}
        {tab === "setup" && isAdmin && <SetupChecklistPanel placement="settings" />}
        {tab === "mcp" && isAdmin && <McpSettingsPanel isAdmin={isAdmin} />}
        {tab === "modifications" && isAdmin && <ModificationsTab load={ListChangeLog} />}
        {tab === "help" && <HelpCenter />}
        {tab === "privacy" && <PrivacyPanel />}
        {tab === "diagnostic" && <DiagnosticPanel isAdmin={isAdmin} />}
        {tab === "data" && (
          <div className="settings-stack">
            <UpdatesPanel />
            <DatabaseStatusPanel isAdmin={isAdmin} />
            <BackupPanel isAdmin={isAdmin} onRestored={() => window.location.reload()} />
            <DemoDataPanel isAdmin={isAdmin} onLoaded={() => notify(t("toast.demoInstalled"))} />
          </div>
        )}
      </div>
    </div>
  );
}
