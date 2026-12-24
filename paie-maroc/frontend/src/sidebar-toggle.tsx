// Show / hide the left sidebar, the way native macOS apps do it (Finder,
// Mail, Notes): a sidebar button in the title bar right after the app name,
// ⌃⌘S on macOS (View › « Afficher/Masquer la barre latérale »), Ctrl+Shift+S
// elsewhere. Closed means a narrow icon rail (labels as tooltips); the
// workspace takes the freed width.
// No animation (motion rule: 50 ms or none; a width tween would reflow the
// workspace on every frame).
//
// The title bar (DesktopFrame) and the sidebar (Workspace) live in different
// components, so the state is a tiny module store. The workspace registers the
// signed-in user; the button renders an empty fixed-size slot until then
// (login, setup), so the title never moves. The choice persists per user in
// localStorage.
import { useEffect, useSyncExternalStore } from "react";
import { EventsOn } from "../wailsjs/runtime/runtime";
import "./sidebar-toggle.css";
import { t, useLocale } from "./i18n";

export const SIDEBAR_ID = "app-sidebar";
export const SIDEBAR_TOGGLE_ID = "sidebar-toggle";
/** Emitted by the macOS View menu item (main.go). */
export const SIDEBAR_TOGGLE_EVENT = "ui:toggle-sidebar";
const STORAGE_PREFIX = "radex.sidebar.closed.";
/** A menu accelerator and the page keydown may both see one key press. */
const DEDUPE_MS = 250;

export type SidebarKey = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">;

/** ⌃⌘S on macOS, Ctrl+Shift+S elsewhere; exact modifiers. Matches the key or
 * the physical S key (Arabic or other non-Latin layouts). */
export function isSidebarShortcut(event: SidebarKey, mac: boolean): boolean {
  const isS = (event.key ?? "").toLowerCase() === "s" || event.code === "KeyS";
  if (!isS || event.altKey) return false;
  return mac
    ? event.ctrlKey && event.metaKey && !event.shiftKey
    : event.ctrlKey && event.shiftKey && !event.metaKey;
}

export function sidebarStorageKey(username: string): string {
  return STORAGE_PREFIX + username;
}

export function loadSidebarOpen(username: string): boolean {
  try {
    return window.localStorage.getItem(sidebarStorageKey(username)) !== "1";
  } catch {
    return true;
  }
}

function saveSidebarOpen(username: string, open: boolean) {
  try {
    if (open) window.localStorage.removeItem(sidebarStorageKey(username));
    else window.localStorage.setItem(sidebarStorageKey(username), "1");
  } catch {
    // Private mode / quota: the choice simply is not remembered.
  }
}

type State = { username: string | null; open: boolean };
let state: State = { username: null, open: true };
let lastToggle = 0;
const listeners = new Set<() => void>();

function setState(next: State) {
  state = next;
  listeners.forEach((listener) => listener());
}
function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
const getSnapshot = () => state;

/** Toggles the sidebar of the registered workspace; a no-op without one. */
export function toggleSidebar(source: "button" | "key" | "menu" = "button") {
  if (!state.username) return;
  const now = Date.now();
  if (source !== "button" && now - lastToggle < DEDUPE_MS) return;
  lastToggle = now;
  const open = !state.open;
  if (!open) {
    // Focus never stays on an element that changes shape under it: the toggle takes it.
    const sidebar = document.getElementById(SIDEBAR_ID);
    if (sidebar && document.activeElement && sidebar.contains(document.activeElement)) {
      document.getElementById(SIDEBAR_TOGGLE_ID)?.focus();
    }
  }
  saveSidebarOpen(state.username, open);
  setState({ ...state, open });
}

function isNative(): boolean {
  return Boolean((window as unknown as { go?: unknown }).go);
}

/** Called by the workspace: registers the user, the shortcut and the menu
 * event; returns whether the sidebar is open. */
export function useSidebarController(username: string, mac: boolean): boolean {
  useEffect(() => {
    setState({ username, open: loadSidebarOpen(username) });
    const onKey = (event: KeyboardEvent) => {
      if (!isSidebarShortcut(event, mac)) return;
      // Capture phase: the template editor's Ctrl/Cmd+S save never sees it.
      event.preventDefault();
      event.stopPropagation();
      if (!event.repeat) toggleSidebar("key");
    };
    window.addEventListener("keydown", onKey, true);
    const offMenu = isNative() ? EventsOn(SIDEBAR_TOGGLE_EVENT, () => toggleSidebar("menu")) : () => undefined;
    return () => {
      window.removeEventListener("keydown", onKey, true);
      offMenu();
      setState({ username: null, open: true });
    };
  }, [username, mac]);
  return useSyncExternalStore(subscribe, getSnapshot).open;
}

/** Title-bar button; an empty slot of the same size when no workspace is shown. */
export function SidebarToggleButton({ mac }: { mac: boolean }) {
  const { username, open } = useSyncExternalStore(subscribe, getSnapshot);
  useLocale(); // relabel on language change
  if (!username) return <span className="sidebar-toggle-slot" aria-hidden="true" />;
  const label = open ? t("shell.hideSidebar") : t("shell.showSidebar");
  const shortcut = mac ? "⌃⌘S" : "Ctrl+Shift+S"; // i18n-ignore (key caps)
  return (
    <button
      type="button"
      id={SIDEBAR_TOGGLE_ID}
      className="sidebar-toggle"
      aria-label={label}
      aria-expanded={open}
      aria-controls={SIDEBAR_ID}
      aria-keyshortcuts={mac ? "Control+Meta+S" : "Control+Shift+S"}
      title={`${label} (${shortcut})`}
      onClick={() => toggleSidebar("button")}
    >
      <svg className="icon-directional" width="17" height="14" viewBox="0 0 17 14" aria-hidden="true">
        <rect x="0.75" y="0.75" width="15.5" height="12.5" rx="2.5" fill="none" stroke="currentColor" strokeWidth="1.3" />
        <line x1="6" y1="1" x2="6" y2="13" stroke="currentColor" strokeWidth="1.3" />
        <line x1="2.6" y1="4" x2="4.3" y2="4" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" />
        <line x1="2.6" y1="6.2" x2="4.3" y2="6.2" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" />
        <line x1="2.6" y1="8.4" x2="4.3" y2="8.4" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" />
      </svg>
    </button>
  );
}
