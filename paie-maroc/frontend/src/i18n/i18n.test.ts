import { afterEach, describe, expect, it } from "vitest";
import { fr } from "./locales/fr";
import { en } from "./locales/en";
import { ar } from "./locales/ar";
import {
  applyUserLocale,
  formatCurrency,
  formatDate,
  formatInteger,
  getLocale,
  initLocale,
  resetLocaleForTests,
  setLocale,
  setUserLanguageSaver,
  t,
} from "./index";
import { errorCode, translateError } from "./errors";

type Catalog = Record<string, string | Record<string, string | undefined>>;
const catalogs: Record<string, Catalog> = { en, ar };

const placeholders = (message: string | Record<string, string | undefined>) => {
  const texts = typeof message === "string" ? [message] : Object.values(message).filter(Boolean) as string[];
  return new Set(texts.flatMap((text) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1])));
};

afterEach(() => {
  window.localStorage.clear();
  setUserLanguageSaver(null);
  resetLocaleForTests("fr");
});

describe("translation catalogs", () => {
  const frKeys = Object.keys(fr).sort();

  for (const [name, catalog] of Object.entries(catalogs)) {
    it(`${name} has exactly the French keys (no missing, no extra)`, () => {
      const keys = Object.keys(catalog).sort();
      expect(keys.filter((key) => !(key in fr))).toEqual([]);
      expect(frKeys.filter((key) => !(key in catalog))).toEqual([]);
    });

    it(`${name} keeps the placeholders and plural shape of French`, () => {
      for (const key of frKeys) {
        const source = fr[key as keyof typeof fr] as string | Record<string, string>;
        const target = catalog[key];
        expect(typeof target === "string", key).toBe(typeof source === "string");
        if (typeof target !== "string") expect(target.other, key).toBeTruthy();
        // Plurals may drop {count} in a category (Arabic "أجير واحد"), never add one.
        const expected = placeholders(source);
        const actual = placeholders(target);
        for (const p of actual) expect(expected.has(p), `${key}: unknown {${p}}`).toBe(true);
        if (typeof source === "string") expect([...actual].sort(), key).toEqual([...expected].sort());
      }
    });

    it(`${name} has no empty or untranslated-looking values`, () => {
      for (const [key, value] of Object.entries(catalog)) {
        const texts = typeof value === "string" ? [value] : (Object.values(value).filter(Boolean) as string[]);
        for (const text of texts) expect(text.trim(), key).not.toBe("");
      }
    });
  }

  it("Arabic messages are actually Arabic (except acronyms / brand names)", () => {
    const latinOnly = Object.entries(ar).filter(
      ([, value]) => typeof value === "string" && !/[؀-ۿ]/.test(value),
    );
    // Allowed: technical values identical in every language (acronyms, formats,
    // product names, keyboard shortcuts) — never untranslated French sentences.
    for (const [key, value] of latinOnly) {
      expect(value as string, key).not.toMatch(/[éèêàâùçôîœ’]/);
      expect(value, key).toBe(en[key as keyof typeof en]);
    }
  });
});

describe("t()", () => {
  it("defaults to French and interpolates", () => {
    expect(getLocale()).toBe("fr");
    expect(t("toast.periodCreated", { period: "2026-10" })).toBe("Paie 2026-10 créée");
  });

  it("switches language, sets <html dir/lang> and saves a signed-in choice in the database", () => {
    const saved: string[] = [];
    setUserLanguageSaver(async (locale) => saved.push(locale));
    applyUserLocale("karim", "");
    setLocale("ar");
    expect(document.documentElement.dir).toBe("rtl");
    expect(document.documentElement.lang).toBe("ar");
    expect(t("nav.employees")).toBe("الأجراء");
    expect(saved).toEqual(["ar"]);
    // Signed in: nothing on this computer (neither per user nor the default).
    expect(window.localStorage.getItem("radex.locale.user.karim")).toBeNull();
    expect(window.localStorage.getItem("radex.locale")).toBeNull();
    setLocale("en");
    expect(document.documentElement.dir).toBe("ltr");
    expect(t("nav.employees")).toBe("Employees");
    expect(saved).toEqual(["ar", "en"]);
  });

  it("restores the device default before sign-in and the user's saved language after", () => {
    const saved: string[] = [];
    setUserLanguageSaver(async (locale) => saved.push(locale));
    window.localStorage.setItem("radex.locale", "en");
    expect(initLocale()).toBe("en");
    applyUserLocale("salma", "ar");
    expect(getLocale()).toBe("ar");
    applyUserLocale("");
    expect(getLocale()).toBe("en");
    // Signed out: the choice is this computer's default.
    setLocale("fr");
    expect(window.localStorage.getItem("radex.locale")).toBe("fr");
    // A user who never chose gets the computer's default.
    applyUserLocale("nobody", "");
    expect(getLocale()).toBe("fr");
    expect(saved).toEqual([]);
  });

  it("moves a choice kept by an earlier version to the database at sign-in", async () => {
    const saved: string[] = [];
    setUserLanguageSaver(async (locale) => saved.push(locale));
    window.localStorage.setItem("radex.locale.user.salma", "ar");
    applyUserLocale("salma", "");
    expect(getLocale()).toBe("ar");
    expect(saved).toEqual(["ar"]);
    await Promise.resolve();
    await Promise.resolve();
    expect(window.localStorage.getItem("radex.locale.user.salma")).toBeNull();
    // The database wins once set.
    applyUserLocale("salma", "en");
    expect(getLocale()).toBe("en");
  });

  it("uses plural rules (French, English, Arabic)", () => {
    expect(t("common.employees", { count: 1 })).toBe("1 salarié");
    expect(t("common.employees", { count: 3 })).toBe("3 salariés");
    setLocale("en");
    expect(t("common.employees", { count: 1 })).toBe("1 employee");
    setLocale("ar");
    expect(t("common.employees", { count: 2 })).toBe("أجيران");
    expect(t("common.employees", { count: 5 })).toBe("5 أجراء");
    expect(t("common.employees", { count: 11 })).toBe("11 أجيرًا");
  });
});

describe("formatting", () => {
  it("formats MAD amounts with Latin digits in every language", () => {
    expect(formatCurrency(1234567)).toMatch(/^12\s345,67 MAD$/);
    setLocale("en");
    // Same Moroccan amount style in every language (matches the input parser).
    expect(formatCurrency(1234567)).toMatch(/^12\s345,67 MAD$/);
    setLocale("ar");
    const arabic = formatCurrency(1234567);
    expect(arabic).not.toMatch(/[٠-٩]/);
    expect(arabic.startsWith("⁦")).toBe(true);
    expect(formatInteger(1500)).not.toMatch(/[٠-٩]/);
    expect(formatDate("2026-03-14")).toContain("14/03/2026");
  });
});

describe("backend errors", () => {
  it("maps known French server messages to stable codes", () => {
    expect(errorCode("Error: identifiant ou mot de passe incorrect")?.code).toBe("err.badCredentials");
    expect(errorCode("accès restreint au module payroll")).toEqual({ code: "err.moduleRestricted", params: { module: "payroll" } });
    expect(errorCode("message inconnu")).toBeNull();
  });

  it("keeps French unchanged and translates usererr-wrapped causes", () => {
    const raw = "sauvegarde: disque plein : libérez de l'espace ou choisissez un autre emplacement (/Volumes/X/a.paiebak)";
    expect(translateError(new Error(raw))).toBe(raw);
    setLocale("en");
    expect(translateError(raw)).toBe("sauvegarde: disk full: free some space or choose another location (/Volumes/X/a.paiebak)");
    setLocale("ar");
    expect(translateError("export annulé")).toBe("تم إلغاء التصدير");
    expect(translateError("quelque chose d'inconnu")).toBe("quelque chose d'inconnu");
  });
});

describe("validation messages", () => {
  it("shows mirrored validation hints in the interface language", async () => {
    const { translateKnown } = await import("./errors");
    const { maMessages } = await import("../ma-validation");
    expect(translateKnown(maMessages.ribKey)).toBe(maMessages.ribKey);
    setLocale("en");
    expect(translateKnown(maMessages.ribKey)).toBe("The RIB key (last 2 digits) is wrong: the bank would reject the transfer.");
    expect(translateKnown("40 caractères maximum.")).toBe("40 characters maximum.");
    setLocale("ar");
    expect(translateKnown(maMessages.cin)).toMatch(/[؀-ۿ]/);
  });
});
