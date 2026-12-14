// Shared display formatters. French (default): "12 345,67 MAD"; English and
// Arabic follow the interface language (Latin digits; LTR-isolated in Arabic),
// see i18n/index.ts. Generated documents and exports do not use these.
import { formatCompact, formatCurrency, formatInteger, formatNumber, getLocale, intlLocale, isolateLTR } from "./i18n";

/** Formats centimes as "12 345,67 MAD". */
export function formatMAD(centimes: number): string {
  return formatCurrency(centimes);
}

/** Short axis label for centimes: "1,2 M", "345 k", "820". */
export function formatMADShort(centimes: number): string {
  const dirhams = (centimes || 0) / 100;
  const abs = Math.abs(dirhams);
  if (abs >= 1_000_000) return `${formatCompact(dirhams / 1_000_000)} M`;
  if (abs >= 1_000) return `${formatCompact(dirhams / 1_000)} k`;
  return formatInteger(dirhams);
}

export function formatInt(value: number): string {
  return formatInteger(value || 0);
}

export function formatPercent(value: number, digits = 1): string {
  if (!Number.isFinite(value)) return "—";
  return isolateLTR(`${formatNumber(value, { maximumFractionDigits: digits, minimumFractionDigits: 0 })} %`);
}

const monthNames = ["janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."];

/** "2026-03" → "mars 26". */
export function formatPeriodShort(period: string): string {
  const [year, month] = period.split("-").map(Number);
  if (!year || !month) return period;
  if (getLocale() === "fr") return `${monthNames[month - 1]} ${String(year).slice(2)}`;
  const name = new Intl.DateTimeFormat(intlLocale(), { month: "short" }).format(new Date(year, month - 1, 1));
  return `${name} ${String(year).slice(2)}`;
}

/** Parses a user-typed amount in dirhams ("12 345,50") into centimes; NaN when invalid. */
export function parseDirhamsToCentimes(input: string): number {
  const cleaned = input.replace(/[\s  ]/g, "").replace(",", ".");
  if (cleaned === "") return 0;
  if (!/^-?\d+(\.\d{0,2})?$/.test(cleaned)) return Number.NaN;
  return Math.round(Number(cleaned) * 100);
}
