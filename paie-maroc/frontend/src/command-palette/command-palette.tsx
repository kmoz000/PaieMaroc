// Global search / command palette (Ctrl+K, ⌘K, or the header search field).
// Finds employees (backend search: paginated, site-scoped, rights-aware),
// pages, pay periods, sites, documents, settings sections, guide topics and
// actions. Accents are ignored, matching is fuzzy, recent entries come first.
// It is a modal (.backdrop): the dialog manager traps Tab and restores focus.
import { useEffect, useId, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { useGuide, type SettingsTab } from "../guide/guide-context";
import { ARTICLES, requestHelpArticle } from "../guide/help-center";
import { TOURS, isGuidePage } from "../guide/tours";
import { useLocale } from "../i18n";
import { onThemePreferenceChange, resolveTheme, setThemePreference } from "../theme";
import { buildPaletteItems, type PaletteItem, type PaletteKind } from "./palette-items";
import { pt, type PaletteKey } from "./palette-messages";
import { loadRecent, pushRecent, type RecentEntry } from "./recent";
import { matchScore } from "./search-match";
import { isResetSecret } from "./secret-phrase";
import type { EmployeeHit, PaletteHostProps } from "./types";

const GROUP_ORDER: PaletteKind[] = ["recent", "employee", "action", "page", "period", "site", "document", "setting", "guide"];
const GROUP_LIMIT = 6;
const DEBOUNCE_MS = 180;
const MIN_EMPLOYEE_QUERY = 2;

type Option = { id: string; group: PaletteKind; item: PaletteItem };

function subscribeTheme(listener: () => void) {
  return onThemePreferenceChange(() => listener());
}

export function employeeItem(hit: EmployeeHit, open: (id: string) => void): PaletteItem {
  const name = `${hit.firstName} ${hit.lastName}`.trim();
  return {
    key: `employee:${hit.id}`,
    kind: "employee",
    label: pt("palette.action.openEmployee", { name }),
    detail: [hit.id, hit.jobTitle, hit.siteId].filter(Boolean).join(" · "),
    keywords: `${name} ${hit.id} ${hit.jobTitle ?? ""}`,
    run: () => open(hit.id),
  };
}

export default function CommandPalette(props: PaletteHostProps & { onClose: () => void; onResetDatabase?: () => void }) {
  const { onClose, onResetDatabase, username, siteId, openEmployee } = props;
  useLocale();
  const guide = useGuide();
  const dark = useSyncExternalStore(subscribeTheme, () => resolveTheme() === "dark");
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const [recent, setRecent] = useState<RecentEntry[]>(() => loadRecent(username));
  const [employees, setEmployees] = useState<{ query: string; hits: EmployeeHit[]; cursor: string; loading: boolean; error: string }>({
    query: "",
    hits: [],
    cursor: "",
    loading: false,
    error: "",
  });
  // Latest request wins; stale or post-close responses are dropped.
  const requestSeq = useRef(0);

  const items = useMemo(
    () =>
      buildPaletteItems({
        pages: props.pages,
        periods: props.periods,
        activePeriod: props.activePeriod,
        sites: props.sites,
        isAdmin: props.isAdmin,
        dark,
        guideArticles: ARTICLES.map((article) => ({ id: article.id, title: article.title, keywords: article.keywords })),
        tours: Object.entries(TOURS).map(([page, tour]) => ({ page, title: tour.title })),
        actions: {
          goTo: props.goTo,
          selectPeriod: props.selectPeriod,
          selectSite: props.selectSite,
          newEmployee: props.newEmployee,
          newPeriod: props.newPeriod,
          toggleTheme: () => setThemePreference(resolveTheme() === "dark" ? "light" : "dark"),
          openSettings: (tab) => guide.open("settings", tab as SettingsTab),
          openArticle: (article) => {
            requestHelpArticle(article);
            guide.open("settings", "help");
          },
          startTour: (page) => {
            if (isGuidePage(page)) guide.startTour(page);
          },
        },
      }),
    [props.pages, props.periods, props.activePeriod, props.sites, props.isAdmin, props.goTo, props.selectPeriod, props.selectSite, props.newEmployee, props.newPeriod, dark, guide],
  );

  // One backend request at a time (the store has one connection): a newer
  // search waits for the current one, and only the latest waiting one runs.
  const inFlight = useRef(false);
  const queued = useRef<(() => Promise<void>) | null>(null);
  const closed = useRef(false);
  function runSearch(start: () => Promise<void>) {
    if (inFlight.current) {
      queued.current = start;
      return;
    }
    inFlight.current = true;
    start().finally(() => {
      inFlight.current = false;
      const next = queued.current;
      queued.current = null;
      if (next && !closed.current) runSearch(next);
    });
  }

  useEffect(() => {
    input.current?.focus();
    return () => {
      closed.current = true;
      queued.current = null;
      requestSeq.current++;
    };
  }, []);

  // Employee search: debounced, one request at a time, cancelled on close.
  const trimmed = query.trim();
  useEffect(() => {
    const seq = ++requestSeq.current;
    if (trimmed.length < MIN_EMPLOYEE_QUERY) {
      setEmployees({ query: trimmed, hits: [], cursor: "", loading: false, error: "" });
      return;
    }
    setEmployees((current) => ({ ...current, loading: true, error: "" }));
    const timer = window.setTimeout(() => {
      runSearch(() =>
        props
          .searchEmployees(trimmed, siteId, "")
          .then((page) => {
            if (seq !== requestSeq.current) return;
            setEmployees({ query: trimmed, hits: page.items ?? [], cursor: page.nextCursor ?? "", loading: false, error: "" });
          })
          .catch((error: unknown) => {
            if (seq !== requestSeq.current) return;
            setEmployees({ query: trimmed, hits: [], cursor: "", loading: false, error: error instanceof Error ? error.message : String(error) });
          }),
      );
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
    // A new searchEmployees function must not refire the search (props are rebuilt on each render).
  }, [trimmed, siteId]);

  function loadMore() {
    if (!employees.cursor || employees.loading) return;
    const seq = ++requestSeq.current;
    const cursor = employees.cursor;
    const query = employees.query;
    setEmployees((current) => ({ ...current, loading: true }));
    runSearch(() =>
      props
        .searchEmployees(query, siteId, cursor)
        .then((page) => {
          if (seq !== requestSeq.current) return;
          setEmployees((current) => ({ ...current, hits: [...current.hits, ...(page.items ?? [])], cursor: page.nextCursor ?? "", loading: false }));
        })
        .catch((error: unknown) => {
          if (seq !== requestSeq.current) return;
          setEmployees((current) => ({ ...current, loading: false, error: error instanceof Error ? error.message : String(error) }));
        }),
    );
  }

  const options = useMemo<Option[]>(() => {
    const byKey = new Map(items.map((item) => [item.key, item]));
    const resolveRecent = (entry: RecentEntry): PaletteItem | null => {
      if (entry.key.startsWith("employee:")) {
        const employeeId = entry.key.slice("employee:".length);
        return { ...entry, kind: "employee", run: () => openEmployee(employeeId) };
      }
      return byKey.get(entry.key) ?? null;
    };
    const out: Option[] = [];
    const push = (group: PaletteKind, item: PaletteItem) => out.push({ id: `${id}-opt-${out.length}`, group, item });
    if (!trimmed) {
      for (const entry of recent) {
        const item = resolveRecent(entry);
        if (item) push("recent", item);
      }
      for (const item of items.filter((candidate) => candidate.kind === "action")) push("action", item);
      return out;
    }
    const scored = new Map<PaletteKind, { item: PaletteItem; score: number }[]>();
    const add = (group: PaletteKind, item: PaletteItem, score: number) => {
      const bucket = scored.get(group) ?? [];
      bucket.push({ item, score });
      scored.set(group, bucket);
    };
    for (const entry of recent) {
      const item = resolveRecent(entry);
      const score = item && matchScore(trimmed, item.label, `${item.detail ?? ""} ${item.keywords ?? ""}`);
      if (item && score !== null && score !== undefined) add("recent", item, score + 1);
    }
    for (const item of items) {
      const score = matchScore(trimmed, item.label, `${item.detail ?? ""} ${item.keywords ?? ""}`);
      if (score !== null) add(item.kind, item, score);
    }
    if (employees.query === trimmed) {
      employees.hits.forEach((hit, index) => {
        const item = employeeItem(hit, openEmployee);
        // Hits matched on CIN / CNSS (not shown) keep the server's order.
        const score = matchScore(trimmed, `${hit.firstName} ${hit.lastName}`, `${hit.id} ${hit.jobTitle ?? ""}`) ?? 0.5;
        add("employee", item, score - index / 1000);
      });
    }
    const seen = new Set<string>();
    for (const group of GROUP_ORDER) {
      const bucket = (scored.get(group) ?? []).sort((a, b) => b.score - a.score);
      const limit = group === "employee" ? bucket.length : GROUP_LIMIT;
      for (const { item } of bucket.slice(0, limit)) {
        if (seen.has(item.key)) continue;
        seen.add(item.key);
        push(group, item);
      }
    }
    return out;
  }, [items, recent, trimmed, employees, openEmployee, id]);

  useEffect(() => setActive(0), [trimmed]);
  const current = options[Math.min(active, options.length - 1)];
  useEffect(() => {
    if (!current) return;
    document.getElementById(current.id)?.scrollIntoView?.({ block: "nearest" });
  }, [current]);

  function choose(option: Option | undefined) {
    if (!option) return;
    const { item } = option;
    if (item.key !== "action:theme") setRecent(pushRecent(username, { key: item.key, kind: item.kind, label: item.label, detail: item.detail }));
    onClose();
    item.run();
  }

  function onKeyDown(event: React.KeyboardEvent<HTMLInputElement>) {
    const count = options.length;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (count) setActive((value) => (Math.min(value, count - 1) + 1) % count);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      if (count) setActive((value) => (Math.min(value, count - 1) - 1 + count) % count);
    } else if (event.key === "Home" && event.ctrlKey) {
      event.preventDefault();
      setActive(0);
    } else if (event.key === "End" && event.ctrlKey) {
      event.preventDefault();
      setActive(Math.max(0, count - 1));
    } else if (event.key === "PageDown") {
      event.preventDefault();
      setActive((value) => Math.min(count - 1, value + 5));
    } else if (event.key === "PageUp") {
      event.preventDefault();
      setActive((value) => Math.max(0, value - 5));
    } else if (event.key === "Enter") {
      event.preventDefault();
      // Hidden command (never listed): the host closes the palette.
      if (props.isAdmin && onResetDatabase && isResetSecret(query)) {
        onResetDatabase();
        return;
      }
      choose(current);
    } else if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
  }

  const listboxId = `${id}-list`;
  const statusText = employees.error
    ? pt("palette.searchError", { error: employees.error })
    : employees.loading
      ? pt("palette.searching")
      : trimmed && !options.length
        ? pt("palette.empty", { query: trimmed })
        : trimmed
          ? pt("palette.resultCount", { count: options.length })
          : "";
  let previousGroup: PaletteKind | null = null;

  return (
    <div
      className="backdrop palette-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div className="palette" role="dialog" aria-modal="true" aria-label={pt("palette.dialogAria")}>
        <div className="palette-search">
          <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true" focusable="false">
            <circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" strokeWidth="2" />
            <path d="m16 16 4.5 4.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
          <input
            ref={input}
            type="text"
            role="combobox"
            aria-expanded={options.length > 0}
            aria-controls={listboxId}
            aria-autocomplete="list"
            aria-activedescendant={current?.id}
            aria-label={pt("palette.inputAria")}
            placeholder={pt("palette.placeholder")}
            value={query}
            spellCheck={false}
            autoComplete="off"
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={onKeyDown}
          />
          <button type="button" className="palette-close" data-dialog-close onClick={onClose} aria-label={pt("palette.close")}>
            <kbd>{"Esc"}</kbd>
          </button>
        </div>
        <div className="palette-results" ref={list} role="listbox" id={listboxId} aria-label={pt("palette.dialogAria")}>
          {options.map((option, index) => {
            const heading = option.group !== previousGroup ? pt(`palette.group.${option.group}` as PaletteKey) : null;
            previousGroup = option.group;
            return (
              <div key={option.id} role="presentation">
                {heading && (
                  <div className="palette-group" role="presentation" aria-hidden="true">
                    {heading}
                  </div>
                )}
                <div
                  id={option.id}
                  role="option"
                  aria-selected={index === active}
                  className={`palette-option${index === active ? " active" : ""}`}
                  data-kind={option.item.kind}
                  onMouseMove={() => setActive(index)}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => choose(option)}
                >
                  <KindIcon kind={option.item.kind} />
                  <span className="palette-option-label">{option.item.label}</span>
                  {option.item.detail && <span className="palette-option-detail">{option.item.detail}</span>}
                  <kbd className="palette-enter" aria-hidden="true">↵</kbd>
                </div>
              </div>
            );
          })}
          {employees.cursor && employees.query === trimmed && (
            <button type="button" className="palette-more" onClick={loadMore} disabled={employees.loading}>
              {pt("palette.more")}
            </button>
          )}
        </div>
        <div className="palette-footer">
          <span role="status" aria-live="polite">
            {statusText}
          </span>
          <span className="palette-hint" title={pt("palette.hint")}>
            <span><kbd>↑</kbd><kbd>↓</kbd></span>
            <span><kbd>↵</kbd></span>
            <span><kbd>{"Esc"}</kbd></span>
          </span>
        </div>
      </div>
    </div>
  );
}

/** Small glyph tile in front of each result (one per kind of result). */
const KIND_PATHS: Record<PaletteKind, string> = {
  recent: "M12 7v5l3 2M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z",
  employee: "M16 19v-1a4 4 0 0 0-8 0v1M12 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z",
  action: "M13 3 5 14h6l-1 7 8-11h-6l1-7Z",
  page: "M4 5h16M4 12h16M4 19h10",
  period: "M7 3v3M17 3v3M4 9h16M5 5h14v15H5z",
  site: "M12 21s-6-5.5-6-11a6 6 0 0 1 12 0c0 5.5-6 11-6 11ZM12 12.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z",
  document: "M7 3h7l4 4v14H7zM14 3v4h4M10 12h5M10 16h5",
  setting: "M4 7h10M18 7h2M4 17h4M12 17h8M14 5v4M8 15v4",
  guide: "M9.5 9a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.6V14M12 17.5v.01M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z",
};

function KindIcon({ kind }: { kind: PaletteKind }) {
  return (
    <span className="palette-kind" data-kind={kind} aria-hidden="true">
      <svg viewBox="0 0 24 24" width="15" height="15" focusable="false">
        <path d={KIND_PATHS[kind]} fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </span>
  );
}
