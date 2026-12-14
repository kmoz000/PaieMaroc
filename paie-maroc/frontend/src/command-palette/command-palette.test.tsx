import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import CommandPalette from "./command-palette";
import { CommandPaletteHost, isPaletteShortcut } from "./palette-host";
import { buildPaletteItems, type PaletteContext } from "./palette-items";
import { loadRecent } from "./recent";
import { fold, matchScore } from "./search-match";
import type { EmployeeSearchPage, PaletteHostProps } from "./types";

describe("fuzzy matching", () => {
  it("ignores accents, case and separators", () => {
    expect(fold("Hélène  ÉLOÏSE-Aït")).toBe("helene eloise ait");
    expect(matchScore("helene", "Hélène Martin")).not.toBeNull();
    expect(matchScore("ÉLOISE", "eloïse")).not.toBeNull();
  });

  it("prefers word prefixes, then substrings, subsequences and one typo", () => {
    const prefix = matchScore("prep", "Préparer la paie")!;
    const inside = matchScore("arer", "Préparer la paie")!;
    const subsequence = matchScore("ppaie", "Préparer la paie")!;
    expect(prefix).toBeGreaterThan(inside);
    expect(inside).toBeGreaterThan(subsequence);
    expect(matchScore("benjeloun", "Lina Benjelloun")).not.toBeNull(); // one letter missing
    expect(matchScore("cnsss", "Exporter CNSS")).not.toBeNull();
    expect(matchScore("xyz", "Exporter CNSS")).toBeNull();
    expect(matchScore("exporter zzz", "Exporter CNSS")).toBeNull(); // every word must match
  });

  it("matches the hidden keywords with a lower weight", () => {
    expect(matchScore("damancom", "Exporter CNSS", "bds damancom")).not.toBeNull();
    expect(matchScore("cnss", "Exporter CNSS")!).toBeGreaterThan(matchScore("bds", "Exporter CNSS", "bds")!);
  });
});

function context(overrides: Partial<PaletteContext> = {}): PaletteContext {
  return {
    pages: [
      { route: "employees", label: "Collaborateurs" },
      { route: "payroll", label: "Préparer la paie" },
      { route: "cnss", label: "CNSS" },
      { route: "settings", label: "Paramètres" },
    ],
    periods: [
      { period: "2026-10", status: "draft" },
      { period: "2026-09", status: "closed" },
    ],
    activePeriod: "2026-10",
    sites: [{ id: "CASA", name: "Casablanca" }],
    isAdmin: false,
    dark: false,
    guideArticles: [{ id: "05-cnss", title: "Déclarer la CNSS", keywords: "bds" }],
    tours: [{ page: "cnss", title: "CNSS" }, { page: "access", title: "Accès" }],
    actions: {
      goTo: vi.fn(),
      selectPeriod: vi.fn(),
      selectSite: vi.fn(),
      newEmployee: vi.fn(),
      newPeriod: vi.fn(),
      toggleTheme: vi.fn(),
      openSettings: vi.fn(),
      openArticle: vi.fn(),
      startTour: vi.fn(),
    },
    ...overrides,
  };
}

describe("palette entries", () => {
  it("offers the actions, pages, periods, sites, documents, settings and guide the user may open", () => {
    const items = buildPaletteItems(context());
    const labels = items.map((item) => item.label);
    expect(labels).toContain("Nouveau collaborateur");
    expect(labels).toContain("Préparer la paie d’octobre 2026");
    expect(labels).toContain("Exporter CNSS (déclaration e-BDS)");
    expect(labels).toContain("Basculer en mode sombre");
    expect(labels).toContain("Casablanca");
    expect(labels).toContain("Déclarer la CNSS");
    expect(labels).toContain("Visite guidée : CNSS");
    expect(labels).not.toContain("Visite guidée : Accès"); // page not allowed
    expect(labels).not.toContain("Configuration de l’entreprise"); // admin only
    expect(items.filter((item) => item.kind === "period")).toHaveLength(2);
  });

  it("follows the user's rights", () => {
    const items = buildPaletteItems(context({ pages: [{ route: "attendance", label: "Pointage" }] }));
    const kinds = new Set(items.map((item) => item.kind));
    expect(items.some((item) => item.key === "action:new-employee")).toBe(false);
    expect(items.some((item) => item.key === "action:export-cnss")).toBe(false);
    expect(kinds.has("period")).toBe(false);
    expect(kinds.has("setting")).toBe(false);
    expect(items.some((item) => item.key === "action:theme")).toBe(true);
  });

  it("runs the exact destination", () => {
    const ctx = context();
    const items = buildPaletteItems(ctx);
    items.find((item) => item.key === "action:prepare:2026-10")!.run();
    expect(ctx.actions.selectPeriod).toHaveBeenCalledWith("2026-10");
    expect(ctx.actions.goTo).toHaveBeenCalledWith("payroll");
    items.find((item) => item.key === "setting:data")!.run();
    expect(ctx.actions.openSettings).toHaveBeenCalledWith("data");
    items.find((item) => item.key === "guide:05-cnss")!.run();
    expect(ctx.actions.openArticle).toHaveBeenCalledWith("05-cnss");
  });
});

function props(overrides: Partial<PaletteHostProps> = {}): PaletteHostProps & { onClose: () => void } {
  return {
    username: "rh.casa",
    siteId: "CASA",
    isAdmin: false,
    pages: [
      { route: "employees", label: "Collaborateurs" },
      { route: "payroll", label: "Préparer la paie" },
      { route: "cnss", label: "CNSS" },
    ],
    periods: [{ period: "2026-10", status: "draft" }],
    activePeriod: "2026-10",
    sites: [],
    searchEmployees: vi.fn(async (): Promise<EmployeeSearchPage> => ({
      items: [{ id: "AT-0018", firstName: "Lina", lastName: "Benjelloun", jobTitle: "Comptable", siteId: "CASA" }],
      nextCursor: "",
    })),
    openEmployee: vi.fn(),
    newEmployee: vi.fn(),
    newPeriod: vi.fn(),
    selectPeriod: vi.fn(),
    selectSite: vi.fn(),
    goTo: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  };
}

describe("command palette", () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => vi.useRealTimers());

  it("searches employees on the backend (site-scoped) and opens the fiche from the keyboard", async () => {
    const user = userEvent.setup();
    const p = props();
    render(<CommandPalette {...p} />);
    const input = screen.getByRole("combobox");
    expect(input).toHaveFocus();
    await user.type(input, "benj");
    const option = await screen.findByRole("option", { name: /Ouvrir la fiche de Lina Benjelloun/ });
    expect(p.searchEmployees).toHaveBeenLastCalledWith("benj", "CASA", "");
    expect(option).toHaveAttribute("aria-selected", "true");
    expect(input).toHaveAttribute("aria-activedescendant", option.id);
    await user.keyboard("{Enter}");
    expect(p.onClose).toHaveBeenCalled();
    expect(p.openEmployee).toHaveBeenCalledWith("AT-0018");
    expect(loadRecent("rh.casa")[0]).toMatchObject({ key: "employee:AT-0018", kind: "employee" });
  });

  it("shows recent entries first and moves with the arrows", async () => {
    const user = userEvent.setup();
    window.localStorage.setItem("radex.palette.recent.rh.casa", JSON.stringify([{ key: "action:export-cnss", kind: "action", label: "Exporter CNSS (déclaration e-BDS)" }]));
    const p = props();
    render(<CommandPalette {...p} />);
    const options = screen.getAllByRole("option");
    expect(options[0]).toHaveTextContent("Exporter CNSS");
    await user.keyboard("{ArrowDown}{ArrowUp}{ArrowUp}");
    expect(screen.getAllByRole("option").at(-1)).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{ArrowDown}{Enter}");
    expect(p.goTo).toHaveBeenCalledWith("cnss");
  });

  it("finds pages and actions with accents ignored and never searches employees for one letter", async () => {
    const user = userEvent.setup();
    const p = props();
    render(<CommandPalette {...p} />);
    await user.type(screen.getByRole("combobox"), "p");
    expect(p.searchEmployees).not.toHaveBeenCalled();
    await user.type(screen.getByRole("combobox"), "reparer");
    expect(await screen.findByRole("option", { name: /Préparer la paie d’octobre 2026/ })).toBeInTheDocument();
  });

  it("runs one search at a time and drops a stale response", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let resolveFirst: (page: EmployeeSearchPage) => void = () => {};
    const searchEmployees = vi
      .fn()
      .mockImplementationOnce(() => new Promise<EmployeeSearchPage>((resolve) => (resolveFirst = resolve)))
      .mockImplementation(async () => ({ items: [{ id: "B-2", firstName: "Nabil", lastName: "Idrissi" }], nextCursor: "" }));
    render(<CommandPalette {...props({ searchEmployees })} />);
    const input = screen.getByRole("combobox");
    fireEvent.change(input, { target: { value: "na" } });
    await act(async () => {
      vi.advanceTimersByTime(250);
    });
    fireEvent.change(input, { target: { value: "nabil" } });
    await act(async () => {
      vi.advanceTimersByTime(250);
    });
    // One request at a time: the second search waits for the first to return.
    expect(searchEmployees).toHaveBeenCalledTimes(1);
    await act(async () => resolveFirst({ items: [{ id: "OLD", firstName: "Old", lastName: "Result" }], nextCursor: "" }));
    await screen.findByRole("option", { name: /Nabil Idrissi/ });
    expect(screen.queryByRole("option", { name: /Old Result/ })).toBeNull();
    expect(searchEmployees).toHaveBeenCalledTimes(2);
    expect(searchEmployees).toHaveBeenLastCalledWith("nabil", "CASA", "");
  });

  it("is not opened by Ctrl+K over another dialog, and Escape closes only the palette", async () => {
    const { installDialogManager } = await import("../dialog-manager");
    const uninstall = installDialogManager(document);
    const closeOther = vi.fn();
    const user = userEvent.setup();
    try {
      const { rerender } = render(
        <>
          <CommandPaletteHost {...props()} />
          <div className="backdrop">
            <div className="dialog" role="dialog" aria-label="Fiche">
              <button type="button" data-dialog-close onClick={closeOther}>×</button>
            </div>
          </div>
        </>,
      );
      await user.keyboard("{Control>}k{/Control}");
      expect(screen.queryByRole("dialog", { name: "Recherche globale" })).toBeNull();
      // Opened first (header field), then a dialog below it in the DOM: Escape closes the palette only.
      rerender(<CommandPaletteHost {...props()} />);
      await user.click(screen.getByRole("button", { name: /Recherche globale/ }));
      await screen.findByRole("dialog", { name: "Recherche globale" });
      expect(document.body.lastElementChild).toHaveClass("palette-backdrop");
      await user.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Recherche globale" })).toBeNull());
      expect(closeOther).not.toHaveBeenCalled();
    } finally {
      uninstall();
    }
  });

  it("closes on Escape", async () => {
    const user = userEvent.setup();
    const p = props();
    render(<CommandPalette {...p} />);
    await user.keyboard("{Escape}");
    expect(p.onClose).toHaveBeenCalled();
  });

  it("opens with Ctrl+K or ⌘K and from the header field", async () => {
    expect(isPaletteShortcut({ key: "k", ctrlKey: true, metaKey: false, altKey: false, shiftKey: false })).toBe(true);
    expect(isPaletteShortcut({ key: "K", ctrlKey: false, metaKey: true, altKey: false, shiftKey: false })).toBe(true);
    expect(isPaletteShortcut({ key: "k", ctrlKey: true, metaKey: false, altKey: false, shiftKey: true })).toBe(false);
    const user = userEvent.setup();
    render(<CommandPaletteHost {...props()} />);
    const trigger = screen.getByRole("button", { name: /Recherche globale/ });
    expect(trigger).toHaveAttribute("aria-keyshortcuts", "Control+K Meta+K");
    await user.keyboard("{Control>}k{/Control}");
    expect(await screen.findByRole("dialog", { name: "Recherche globale" })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await user.click(trigger);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });
});
