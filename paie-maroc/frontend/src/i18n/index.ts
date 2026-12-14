// Interface language (French source, English, Arabic) without dependencies.
//
//   t("nav.employees")                       → "Collaborateurs"
//   t("toast.periodCreated", { period })     → "Paie 2026-10 créée"
//   t("common.employeeCount", { count: 3 })  → plural via Intl.PluralRules
//
// The language is kept per user in the database (users.language, saved through
// setUserLanguageSaver, applied at sign-in) plus a device default in
// localStorage ("radex.locale") used only before anyone is signed in (login
// screen, first-run wizard). It is applied to <html lang dir> before the first
// render (see main.tsx), like the theme. A choice made by an earlier version
// ("radex.locale.user.<login>") is moved to the database at the next sign-in.
//
// Generated legal documents (payslips, attestations, livre de paie, exports)
// stay French: they never call t(); their containers are pinned with
// dir="ltr" lang="fr" (see .legal-document in App.css).
import { useSyncExternalStore } from "react";
import { fr, type MessageKey, type Message } from "./locales/fr";
import { en } from "./locales/en";
import { ar } from "./locales/ar";

export type Locale = "fr" | "en" | "ar";
export type { MessageKey };
export type Params = Record<string, string | number | null | undefined>;

export const LOCALES: readonly Locale[] = ["fr", "en", "ar"];
/** Native names: a language is always offered in its own language. */
export const LOCALE_NAMES: Record<Locale, string> = { fr: "Français", en: "English", ar: "العربية" };

export const catalogs: Record<Locale, Record<MessageKey, Message>> = { fr, en, ar };

const DEVICE_KEY = "radex.locale";
const USER_KEY_PREFIX = "radex.locale.user.";

let current: Locale = "fr";
let currentUser = "";
const listeners = new Set<() => void>();

export function isLocale(value: unknown): value is Locale {
  return value === "fr" || value === "en" || value === "ar";
}

function storageGet(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function storageSet(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Private mode / quota: the choice just lasts for this session.
  }
}

export function getLocale(): Locale {
  return current;
}

export function isRTL(locale: Locale = current): boolean {
  return locale === "ar";
}

/** Sets <html lang dir> so the whole UI flips (CSS uses logical properties). */
export function applyDocumentLocale(locale: Locale = current) {
  if (typeof document === "undefined") return;
  document.documentElement.lang = locale;
  document.documentElement.dir = isRTL(locale) ? "rtl" : "ltr";
}

function emit(locale: Locale) {
  if (locale === current) return;
  current = locale;
  resetFormatters();
  applyDocumentLocale(locale);
  listeners.forEach((listener) => listener());
}

/** Device default, read before the first render (main.tsx). Defaults to French. */
export function initLocale(): Locale {
  current = deviceLocale();
  resetFormatters();
  applyDocumentLocale(current);
  return current;
}

function deviceLocale(): Locale {
  const saved = storageGet(DEVICE_KEY);
  return isLocale(saved) ? saved : "fr";
}

type LanguageSaver = (locale: Locale) => Promise<unknown>;
let saveUserLanguage: LanguageSaver | null = null;

/** Saves the signed-in user's choice in the database (SetMyLanguage); null in
 * the browser preview and tests. */
export function setUserLanguageSaver(saver: LanguageSaver | null) {
  saveUserLanguage = saver;
}

function storageRemove(key: string) {
  try {
    window.localStorage.removeItem(key);
  } catch {
    // Nothing to clean up.
  }
}

/** At sign-in: the language saved for this user in the database
 * (userLanguage), else the one an earlier version kept on this computer (moved
 * to the database), else the device default (the one shown on the login
 * screen). Signed out (""): back to the device default. */
export function applyUserLocale(username: string, userLanguage?: string | null) {
  currentUser = username;
  if (!username) return emit(deviceLocale());
  if (isLocale(userLanguage)) return emit(userLanguage);
  const legacy = storageGet(USER_KEY_PREFIX + username);
  if (isLocale(legacy) && saveUserLanguage) {
    saveUserLanguage(legacy).then(
      () => storageRemove(USER_KEY_PREFIX + username),
      () => undefined,
    );
  }
  emit(isLocale(legacy) ? legacy : deviceLocale());
}

/** Signed in: saved for this user in the database. Signed out (login screen,
 * first-run wizard): saved as this computer's default. */
export function setLocale(locale: Locale) {
  if (!isLocale(locale)) return;
  if (currentUser) void saveUserLanguage?.(locale).catch(() => undefined);
  else storageSet(DEVICE_KEY, locale);
  emit(locale);
}

export function onLocaleChange(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Re-renders the caller when the language changes. */
export function useLocale(): Locale {
  return useSyncExternalStore(onLocaleChange, getLocale, getLocale);
}

/** Test helper: back to French without touching storage. */
export function resetLocaleForTests(locale: Locale = "fr") {
  currentUser = "";
  emit(locale);
  current = locale;
  applyDocumentLocale(locale);
}

const pluralRules = new Map<Locale, Intl.PluralRules>();

function interpolate(text: string, params?: Params): string {
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (match, name: string) =>
    name in params ? String(params[name]) : match,
  );
}

export function translate(locale: Locale, key: MessageKey, params?: Params): string {
  const message: Message | undefined = catalogs[locale][key] ?? fr[key];
  if (message === undefined) return key;
  if (typeof message === "string") return interpolate(message, params);
  const count = Number(params?.count ?? 0);
  let rules = pluralRules.get(locale);
  if (!rules) {
    rules = new Intl.PluralRules(locale);
    pluralRules.set(locale, rules);
  }
  const category = count === 0 && message.zero !== undefined ? "zero" : rules.select(count);
  const text = (message as Record<string, string | undefined>)[category] ?? message.other;
  return interpolate(text, params);
}

/** Translates a key in the current language (falls back to French, then the key). */
export function t(key: MessageKey, params?: Params): string {
  return translate(current, key, params);
}

// --- Formatting (Intl; Latin digits in every language) ---------------------

/** BCP 47 tag used by Intl: Arabic keeps Latin digits (Moroccan usage). */
export function intlLocale(locale: Locale = current): string {
  return locale === "ar" ? "ar-MA-u-nu-latn" : locale === "en" ? "en-GB" : "fr-FR";
}

let amountFormat: Intl.NumberFormat;
let integerFormat: Intl.NumberFormat;
let compactFormat: Intl.NumberFormat;
let dateFormat: Intl.DateTimeFormat;
let dateTimeFormat: Intl.DateTimeFormat;
let monthFormat: Intl.DateTimeFormat;

// Amounts keep the Moroccan style "12 345,67" in every language: it is what
// users type (parseDirhamsToCentimes reads the comma as decimal separator) and
// what payslips, exports and Sage files use. Only words (month names) change.
const NUMBER_LOCALE = "fr-FR";

function resetFormatters() {
  const tag = intlLocale(current);
  amountFormat = new Intl.NumberFormat(NUMBER_LOCALE, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  integerFormat = new Intl.NumberFormat(NUMBER_LOCALE, { maximumFractionDigits: 0 });
  compactFormat = new Intl.NumberFormat(NUMBER_LOCALE, { maximumFractionDigits: 1 });
  dateFormat = new Intl.DateTimeFormat(tag, { day: "2-digit", month: "2-digit", year: "numeric" });
  dateTimeFormat = new Intl.DateTimeFormat(tag, { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });
  monthFormat = new Intl.DateTimeFormat(tag, { month: "long", year: "numeric" });
}
resetFormatters();

/** Unicode isolate so numbers / IDs keep their LTR order inside Arabic text. */
export function isolateLTR(text: string): string {
  return isRTL() ? `⁦${text}⁩` : text;
}

export function formatAmount(dirhams: number): string {
  return amountFormat.format(dirhams || 0);
}

/** Centimes → "12 345,67 MAD" in every language (LTR-isolated in Arabic). */
export function formatCurrency(centimes: number): string {
  return isolateLTR(`${amountFormat.format((centimes || 0) / 100)} MAD`);
}

export function formatInteger(value: number): string {
  return integerFormat.format(value || 0);
}

export function formatCompact(value: number): string {
  return compactFormat.format(value || 0);
}

export function formatNumber(value: number, options?: Intl.NumberFormatOptions): string {
  return new Intl.NumberFormat(NUMBER_LOCALE, options).format(value);
}

function toDate(value: string | Date): Date | null {
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  if (!value) return null;
  const iso = /^\d{4}-\d{2}-\d{2}$/.test(value) ? `${value}T00:00:00` : value;
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? null : date;
}

/** Arabic Intl output carries RLM marks; dates are shown LTR-isolated instead. */
const stripMarks = (text: string) => text.replace(/[\u200e\u200f\u061c]/g, "");

/** "2026-03-14" → "14/03/2026" (Latin digits, LTR-isolated in Arabic). */
export function formatDate(value: string | Date): string {
  const date = toDate(value);
  return date ? isolateLTR(stripMarks(dateFormat.format(date))) : String(value ?? "");
}

export function formatDateTime(value: string | Date): string {
  const date = toDate(value);
  return date ? isolateLTR(stripMarks(dateTimeFormat.format(date))) : String(value ?? "");
}

/** "2026-03" → "mars 2026" / "March 2026" / "مارس 2026". */
export function formatMonth(period: string): string {
  const [year, month] = period.split("-").map(Number);
  if (!year || !month) return period;
  return monthFormat.format(new Date(year, month - 1, 1));
}
