// Command palette and reset-dialog strings: they live in the shared catalogs
// (src/i18n/locales/{fr,en,ar}.ts, keys "palette.*" and "reset.*"); pt() is
// kept as the palette's typed entry point. Placeholders: {name}.
import { t, type MessageKey } from "../i18n";

export type PaletteKey = Extract<MessageKey, `palette.${string}` | `reset.${string}`>;

export function pt(key: PaletteKey, params?: Record<string, string | number>): string {
  return t(key, params);
}
