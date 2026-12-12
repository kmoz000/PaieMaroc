// Colour theme: "system" follows prefers-color-scheme; the choice is kept in
// localStorage (per machine). App.css reads <html data-theme="light|dark">;
// printing always uses the light tokens.
export type ThemePreference = "system" | "light" | "dark";
export type Theme = "light" | "dark";

export const THEME_STORAGE_KEY = "paiemaroc.theme";
const listeners = new Set<(preference: ThemePreference) => void>();

function systemQuery(): MediaQueryList | undefined {
  return typeof window !== "undefined" && typeof window.matchMedia === "function"
    ? window.matchMedia("(prefers-color-scheme: dark)")
    : undefined;
}

export function getThemePreference(): ThemePreference {
  try {
    const value = window.localStorage.getItem(THEME_STORAGE_KEY);
    if (value === "light" || value === "dark" || value === "system") return value;
  } catch {
    // storage unavailable: fall back to the system setting
  }
  return "system";
}

export function resolveTheme(preference: ThemePreference = getThemePreference()): Theme {
  if (preference !== "system") return preference;
  return systemQuery()?.matches ? "dark" : "light";
}

export function applyTheme(preference: ThemePreference = getThemePreference()): Theme {
  const theme = resolveTheme(preference);
  document.documentElement.dataset.theme = theme;
  return theme;
}

export function setThemePreference(preference: ThemePreference) {
  try {
    if (preference === "system") window.localStorage.removeItem(THEME_STORAGE_KEY);
    else window.localStorage.setItem(THEME_STORAGE_KEY, preference);
  } catch {
    // not persisted; still applied for this session
  }
  applyTheme(preference);
  listeners.forEach((listener) => listener(preference));
}

export function onThemePreferenceChange(listener: (preference: ThemePreference) => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Applies the saved theme and follows system changes while on "system". */
export function initTheme() {
  applyTheme();
  systemQuery()?.addEventListener?.("change", () => {
    if (getThemePreference() === "system") applyTheme("system");
  });
}
