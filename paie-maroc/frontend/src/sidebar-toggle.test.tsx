import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  SIDEBAR_ID,
  SidebarToggleButton,
  isSidebarShortcut,
  sidebarStorageKey,
  toggleSidebar,
  useSidebarController,
} from "./sidebar-toggle";

function Shell({ username, mac }: { username: string; mac: boolean }) {
  const open = useSidebarController(username, mac);
  return (
    <div className={open ? "app-shell" : "app-shell sidebar-closed"}>
      <aside id={SIDEBAR_ID}>
        <button type="button">Paie</button>
      </aside>
      <main>workspace</main>
    </div>
  );
}

function Harness({ username = "admin", mac = true, signedIn = true }) {
  return (
    <>
      <header>
        <SidebarToggleButton mac={mac} />
      </header>
      {signedIn && <Shell username={username} mac={mac} />}
    </>
  );
}

const toggle = () => screen.getByRole("button", { name: /barre latérale|sidebar|الشريط/i });
const aside = () => document.getElementById(SIDEBAR_ID)!;
const key = (init: KeyboardEventInit) => fireEvent.keyDown(window, init);
// The menu/key dedupe window reads Date.now(): each test starts well past it.
let clock = Date.parse("2026-12-21T09:00:00Z");
const advance = (ms: number) => vi.setSystemTime((clock += ms));

beforeEach(() => {
  window.localStorage.clear();
  vi.useFakeTimers({ toFake: ["Date"] });
  advance(10_000);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("isSidebarShortcut", () => {
  const base = { key: "s", code: "KeyS", ctrlKey: false, metaKey: false, shiftKey: false, altKey: false };
  it("is Control+Command+S on macOS only", () => {
    expect(isSidebarShortcut({ ...base, ctrlKey: true, metaKey: true }, true)).toBe(true);
    expect(isSidebarShortcut({ ...base, metaKey: true }, true)).toBe(false); // Cmd+S = save
    expect(isSidebarShortcut({ ...base, ctrlKey: true, shiftKey: true }, true)).toBe(false);
    expect(isSidebarShortcut({ ...base, ctrlKey: true, metaKey: true, altKey: true }, true)).toBe(false);
  });
  it("is Ctrl+Shift+S elsewhere", () => {
    expect(isSidebarShortcut({ ...base, key: "S", ctrlKey: true, shiftKey: true }, false)).toBe(true);
    expect(isSidebarShortcut({ ...base, ctrlKey: true }, false)).toBe(false); // Ctrl+S = save
    expect(isSidebarShortcut({ ...base, ctrlKey: true, metaKey: true }, false)).toBe(false);
    // AltGr (Ctrl+Alt) on Windows layouts is not the shortcut.
    expect(isSidebarShortcut({ ...base, ctrlKey: true, shiftKey: true, altKey: true }, false)).toBe(false);
  });
  it("matches the physical S key on non-Latin layouts", () => {
    expect(isSidebarShortcut({ ...base, key: "س", ctrlKey: true, metaKey: true }, true)).toBe(true);
    expect(isSidebarShortcut({ ...base, key: "d", code: "KeyD", ctrlKey: true, metaKey: true }, true)).toBe(false);
  });
});

describe("sidebar toggle", () => {
  it("renders an empty slot and no button without a workspace", () => {
    render(<Harness signedIn={false} />);
    expect(screen.queryByRole("button")).toBeNull();
    act(() => toggleSidebar("button"));
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("hides and shows the sidebar with aria state and labels", () => {
    render(<Harness />);
    const button = toggle();
    expect(button).toHaveAttribute("aria-controls", SIDEBAR_ID);
    expect(button).toHaveAttribute("aria-expanded", "true");
    expect(button).toHaveAccessibleName("Masquer la barre latérale");
    expect(aside().parentElement).not.toHaveClass("sidebar-closed");

    fireEvent.click(button);
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    expect(toggle()).toHaveAccessibleName("Afficher la barre latérale");
    expect(aside().parentElement).toHaveClass("sidebar-closed");
    expect(aside().parentElement).toHaveClass("sidebar-closed");

    fireEvent.click(toggle());
    expect(toggle()).toHaveAttribute("aria-expanded", "true");
    expect(aside().parentElement).not.toHaveClass("sidebar-closed");
  });

  it("toggles with Control+Command+S on macOS and stops the event", () => {
    let reachedPage = false;
    const onPage = () => (reachedPage = true);
    render(<Harness mac />);
    document.body.addEventListener("keydown", onPage);
    key({ key: "s", code: "KeyS", ctrlKey: true, metaKey: true });
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    expect(reachedPage).toBe(false); // the template editor's Cmd+S save never sees it
    key({ key: "s", code: "KeyS", metaKey: true });
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    document.body.removeEventListener("keydown", onPage);
  });

  it("toggles with Ctrl+Shift+S elsewhere and ignores key repeat", () => {
    render(<Harness mac={false} />);
    key({ key: "S", code: "KeyS", ctrlKey: true, shiftKey: true });
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    advance(300);
    key({ key: "S", code: "KeyS", ctrlKey: true, shiftKey: true, repeat: true });
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    key({ key: "S", code: "KeyS", ctrlKey: true, shiftKey: true });
    expect(toggle()).toHaveAttribute("aria-expanded", "true");
  });

  it("drops a menu event that duplicates the key press", () => {
    render(<Harness mac />);
    key({ key: "s", code: "KeyS", ctrlKey: true, metaKey: true });
    act(() => toggleSidebar("menu"));
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
  });

  it("moves focus to the toggle when the sidebar collapses under it", () => {
    render(<Harness />);
    const inner = screen.getByRole("button", { name: "Paie" });
    inner.focus();
    act(() => toggleSidebar("menu"));
    expect(toggle()).toHaveFocus();
  });

  it("persists per user across restarts", () => {
    const first = render(<Harness username="admin" />);
    fireEvent.click(toggle());
    expect(window.localStorage.getItem(sidebarStorageKey("admin"))).toBe("1");
    first.unmount();

    render(<Harness username="admin" />);
    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    expect(aside().parentElement).toHaveClass("sidebar-closed");
    cleanup();

    render(<Harness username="paie" />);
    expect(toggle()).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(toggle());
    fireEvent.click(toggle());
    expect(window.localStorage.getItem(sidebarStorageKey("paie"))).toBeNull();
  });
});

describe("sidebar shortcut on a keydown without a key", () => {
  it("returns false instead of throwing (Windows autofill / IME)", () => {
    const event = { altKey: false, ctrlKey: true, metaKey: true, shiftKey: false } as unknown as Parameters<typeof isSidebarShortcut>[0];
    expect(isSidebarShortcut(event, true)).toBe(false);
  });
});
