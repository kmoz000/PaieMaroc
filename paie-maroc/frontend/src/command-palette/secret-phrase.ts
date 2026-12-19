// Hidden commands typed in the global search, never listed as results.
// « radex remise a zero » + Entrée (administrator only) opens the dialog that
// empties the database (reset-database-dialog.tsx).
export const RESET_SECRET_PHRASE = "radex remise a zero";

/** Trimmed, lower case, accents stripped, spaces collapsed. */
export function normalizeSecret(value: string): string {
  return value
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
}

export function isResetSecret(value: string): boolean {
  return normalizeSecret(value) === RESET_SECRET_PHRASE;
}
