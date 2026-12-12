import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { applyTheme, getThemePreference, initTheme, setThemePreference, THEME_STORAGE_KEY } from "./theme";
import { ThemeSwitcher } from "./settings-hub";

function mockSystemDark(dark: boolean) {
  const listeners: ((event: MediaQueryListEvent) => void)[] = [];
  const query = {
    matches: dark,
    media: "(prefers-color-scheme: dark)",
    addEventListener: (_: string, listener: (event: MediaQueryListEvent) => void) => listeners.push(listener),
    removeEventListener: vi.fn(),
  };
  vi.stubGlobal("matchMedia", vi.fn(() => query));
  window.matchMedia = globalThis.matchMedia;
  return {
    set(next: boolean) {
      query.matches = next;
      listeners.forEach((listener) => listener({ matches: next } as MediaQueryListEvent));
    },
  };
}

describe("theme", () => {
  beforeEach(() => {
    window.localStorage.clear();
    delete document.documentElement.dataset.theme;
  });
  afterEach(() => vi.unstubAllGlobals());

  it("follows the system by default", () => {
    mockSystemDark(true);
    expect(getThemePreference()).toBe("system");
    expect(applyTheme()).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
  });

  it("persists an explicit choice and clears it for « Système »", () => {
    mockSystemDark(true);
    setThemePreference("light");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("light");
    expect(document.documentElement.dataset.theme).toBe("light");
    setThemePreference("system");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });

  it("ignores unknown stored values", () => {
    mockSystemDark(false);
    window.localStorage.setItem(THEME_STORAGE_KEY, "sepia");
    expect(getThemePreference()).toBe("system");
    expect(applyTheme()).toBe("light");
  });

  it("tracks system changes only while on « Système »", () => {
    const system = mockSystemDark(false);
    initTheme();
    expect(document.documentElement.dataset.theme).toBe("light");
    system.set(true);
    expect(document.documentElement.dataset.theme).toBe("dark");
    setThemePreference("light");
    system.set(true);
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("switches from the Paramètres control", () => {
    mockSystemDark(false);
    render(<ThemeSwitcher />);
    expect(screen.getByRole("radio", { name: "Système" })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(screen.getByRole("radio", { name: "Sombre" }));
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(screen.getByRole("radio", { name: "Sombre" })).toHaveAttribute("aria-checked", "true");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
  });
});
