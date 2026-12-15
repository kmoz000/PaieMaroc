import { LOCALES, LOCALE_NAMES, setLocale, t, useLocale, type Locale } from "./index";
import { Select } from "../ds-select";

/** Language choice (Paramètres, login screen, first-run wizard). Saved for the
 * signed-in user in the database; before sign-in, as this computer's default. */
export function LanguageSwitcher({ compact = false }: { compact?: boolean }) {
  const locale = useLocale();
  return (
    <label className={`language-switcher${compact ? " compact" : ""}`}>
      <span>{t("lang.label")}</span>
      <span className="control-shell switcher-select">
        <Select value={locale} onChange={(event) => setLocale(event.target.value as Locale)}>
          {LOCALES.map((value) => (
            <option key={value} value={value} lang={value}>
              {LOCALE_NAMES[value]}
            </option>
          ))}
        </Select>
      </span>
    </label>
  );
}
