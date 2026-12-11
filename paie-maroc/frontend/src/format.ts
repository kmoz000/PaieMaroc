// Shared display formatters (fr-MA conventions: "12 345,67 MAD").

const amountFormat = new Intl.NumberFormat("fr-FR", {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});
const compactFormat = new Intl.NumberFormat("fr-FR", {
  maximumFractionDigits: 1,
});
const integerFormat = new Intl.NumberFormat("fr-FR", { maximumFractionDigits: 0 });

/** Formats centimes as "12 345,67 MAD". */
export function formatMAD(centimes: number): string {
  return `${amountFormat.format((centimes || 0) / 100)} MAD`;
}

/** Short axis label for centimes: "1,2 M", "345 k", "820". */
export function formatMADShort(centimes: number): string {
  const dirhams = (centimes || 0) / 100;
  const abs = Math.abs(dirhams);
  if (abs >= 1_000_000) return `${compactFormat.format(dirhams / 1_000_000)} M`;
  if (abs >= 1_000) return `${compactFormat.format(dirhams / 1_000)} k`;
  return integerFormat.format(dirhams);
}

export function formatInt(value: number): string {
  return integerFormat.format(value || 0);
}

export function formatPercent(value: number, digits = 1): string {
  if (!Number.isFinite(value)) return "—";
  return `${new Intl.NumberFormat("fr-FR", { maximumFractionDigits: digits, minimumFractionDigits: 0 }).format(value)} %`;
}

const monthNames = ["janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."];

/** "2026-03" → "mars 26". */
export function formatPeriodShort(period: string): string {
  const [year, month] = period.split("-").map(Number);
  if (!year || !month) return period;
  return `${monthNames[month - 1]} ${String(year).slice(2)}`;
}

/** Parses a user-typed amount in dirhams ("12 345,50") into centimes; NaN when invalid. */
export function parseDirhamsToCentimes(input: string): number {
  const cleaned = input.replace(/[\s  ]/g, "").replace(",", ".");
  if (cleaned === "") return 0;
  if (!/^-?\d+(\.\d{0,2})?$/.test(cleaned)) return Number.NaN;
  return Math.round(Number(cleaned) * 100);
}
