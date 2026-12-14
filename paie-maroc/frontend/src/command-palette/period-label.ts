import { getLocale, intlLocale } from "../i18n";

/** "2026-10" → "octobre 2026" in the interface language. */
export function formatPeriodLong(period: string): string {
  const match = /^(\d{4})-(\d{2})$/.exec(period);
  if (!match) return period;
  const date = new Date(Number(match[1]), Number(match[2]) - 1, 1);
  return new Intl.DateTimeFormat(intlLocale(), { month: "long", year: "numeric" }).format(date);
}

/** "de mars 2026" / "d’octobre 2026" (French elision); other languages: the month alone. */
export function ofPeriod(period: string, locale = getLocale()): string {
  const month = formatPeriodLong(period);
  if (locale !== "fr") return month;
  return /^[aeiouyhâéèêîôû]/i.test(month) ? `d’${month}` : `de ${month}`;
}
