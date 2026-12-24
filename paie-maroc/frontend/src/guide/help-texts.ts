// Contextual help texts (« ? » popovers) without legal figures, as catalog
// keys (fr / en / ar). Rules and figures applied by the engine live in
// rules/legal-catalog.ts (LegalTip).
import type { MessageKey } from "../i18n";

export type HelpTopic = "navette" | "relaySync";

export const HELP_TEXTS: Record<HelpTopic, { title: MessageKey; body: MessageKey[] }> = {
  navette: { title: "help.navette.title", body: ["help.navette.body1", "help.navette.body2"] },
  relaySync: { title: "help.relaySync.title", body: ["help.relaySync.body1", "help.relaySync.body2"] },
};
