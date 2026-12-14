import { LOCALES, LOCALE_NAMES, setLocale, t, useLocale } from "./index";

/** Language choice (Paramètres, login screen, first-run wizard). Saved for the
 * signed-in user in the database; before sign-in, as this computer's default. */
export function LanguageSwitcher({ compact = false }: { compact?: boolean }) {
  const locale = useLocale();
  return (
    <div className={`language-switcher${compact ? " compact" : ""}`}>
      <span id="language-switcher-label">{t("lang.label")}</span>
      <div className="segmented" role="radiogroup" aria-labelledby="language-switcher-label">
        {LOCALES.map((value) => (
          <button
            key={value}
            type="button"
            role="radio"
            lang={value}
            dir={value === "ar" ? "rtl" : "ltr"}
            aria-checked={locale === value}
            className={locale === value ? "active" : ""}
            onClick={() => setLocale(value)}
          >
            {LOCALE_NAMES[value]}
          </button>
        ))}
      </div>
    </div>
  );
}
