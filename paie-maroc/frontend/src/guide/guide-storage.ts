// Per-computer guide preferences (localStorage).
//   radex.guide.autoTours = "off"           → no automatic first-visit tour
//   radex.guide.seen.<user>.<page> = "1"     → first-visit tour already shown
export const AUTO_TOURS_KEY = "radex.guide.autoTours";

function storage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export function autoToursEnabled(): boolean {
  return storage()?.getItem(AUTO_TOURS_KEY) !== "off";
}

export function setAutoToursEnabled(enabled: boolean) {
  const store = storage();
  if (!store) return;
  if (enabled) store.removeItem(AUTO_TOURS_KEY);
  else store.setItem(AUTO_TOURS_KEY, "off");
}

export function seenKey(username: string, page: string) {
  return `radex.guide.seen.${username}.${page}`;
}

export function tourSeen(username: string, page: string): boolean {
  return storage()?.getItem(seenKey(username, page)) === "1";
}

export function markTourSeen(username: string, page: string) {
  storage()?.setItem(seenKey(username, page), "1");
}
