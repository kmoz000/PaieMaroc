// Recently opened palette entries, per user, in localStorage: key, kind and
// label only (an employee is stored as "employee:<matricule>" and its name).
import type { PaletteItem } from "./palette-items";

export type RecentEntry = Pick<PaletteItem, "key" | "kind" | "label" | "detail">;

const PREFIX = "radex.palette.recent.";
export const MAX_RECENT = 6;

export function loadRecent(username: string): RecentEntry[] {
  try {
    const raw = window.localStorage.getItem(PREFIX + username);
    const parsed = raw ? (JSON.parse(raw) as unknown) : [];
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter((entry): entry is RecentEntry => Boolean(entry) && typeof entry.key === "string" && typeof entry.label === "string" && typeof entry.kind === "string")
      .slice(0, MAX_RECENT);
  } catch {
    return [];
  }
}

export function pushRecent(username: string, entry: RecentEntry): RecentEntry[] {
  // Actions that depend on the moment (theme toggle) are not worth recalling.
  const next = [{ key: entry.key, kind: entry.kind, label: entry.label, detail: entry.detail }, ...loadRecent(username).filter((item) => item.key !== entry.key)].slice(0, MAX_RECENT);
  try {
    window.localStorage.setItem(PREFIX + username, JSON.stringify(next));
  } catch {
    // Private mode / quota: recents last for this session only.
  }
  return next;
}
