// Guide state shared by the Workspace: the running tour, first-visit tours and
// navigation helpers used by the help center and the setup checklist.
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { TourOverlay } from "./tour-engine";
import type { TourEnd } from "./tour-engine";
import { TOURS, isGuidePage } from "./tours";
import type { GuidePage } from "./tours";
import { autoToursEnabled, markTourSeen, tourSeen } from "./guide-storage";
import { t } from "../i18n";

/** Settings hub tabs a deep link can open. */
export type SettingsTab = "company" | "templates" | "system" | "data" | "sync" | "setup" | "privacy" | "diagnostic" | "help";

type GuideApi = {
  page: string;
  /** Opens `page` (if needed) and starts its tour. */
  startTour: (page: GuidePage) => void;
  /** Opens a page; for "settings", optionally a given tab. */
  open: (page: GuidePage, settingsTab?: SettingsTab) => void;
  /** Tab requested by the last open("settings", tab). */
  settingsTab?: SettingsTab;
  /** Incremented on every open("settings", tab), so the same tab can be re-requested. */
  settingsRequest: number;
};

const noop = () => {};
const GuideContext = createContext<GuideApi>({ page: "", startTour: noop, open: noop, settingsRequest: 0 });

export function useGuide() {
  return useContext(GuideContext);
}

/** Delay before a first-visit tour, so lazy pages and dialogs settle. */
const AUTO_DELAY_MS = 700;

export function GuideProvider({
  page,
  username,
  navigate,
  children,
}: {
  page: string;
  username: string;
  navigate: (page: GuidePage) => void;
  children: ReactNode;
}) {
  const [active, setActive] = useState<GuidePage | null>(null);
  const [settingsTab, setSettingsTab] = useState<SettingsTab | undefined>(undefined);
  const [settingsRequest, setSettingsRequest] = useState(0);
  const [run, setRun] = useState(0);
  // Pages whose first-visit tour was already tried in this session.
  const tried = useRef(new Set<string>());

  const startTour = useCallback(
    (target: GuidePage) => {
      if (target !== page) navigate(target);
      setActive(target);
      setRun((value) => value + 1);
    },
    [page, navigate],
  );

  const open = useCallback(
    (target: GuidePage, tab?: SettingsTab) => {
      setSettingsTab(target === "settings" ? tab : undefined);
      if (target === "settings") setSettingsRequest((value) => value + 1);
      navigate(target);
    },
    [navigate],
  );

  // A deep-linked settings tab only applies to that visit.
  useEffect(() => {
    if (page !== "settings") setSettingsTab(undefined);
  }, [page]);

  // First visit of a page: its tour once per user, unless disabled.
  useEffect(() => {
    if (active || !isGuidePage(page) || tried.current.has(page)) return;
    if (!autoToursEnabled() || tourSeen(username, page)) return;
    const timer = window.setTimeout(() => {
      tried.current.add(page);
      // Never on top of an open dialog (first-start prompts, editors…).
      if (document.querySelector('.backdrop, dialog[open], [role="dialog"], [aria-modal="true"]')) return;
      setActive(page);
      setRun((value) => value + 1);
    }, AUTO_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [page, username, active]);

  const onEnd = useCallback(
    (result: TourEnd) => {
      // A tour whose targets never appeared keeps its first-visit chance.
      if (active && result.shown > 0) markTourSeen(username, active);
      setActive(null);
    },
    [active, username],
  );

  const api = useMemo(
    () => ({ page, startTour, open, settingsTab, settingsRequest }),
    [page, startTour, open, settingsTab, settingsRequest],
  );
  const tour = active ? TOURS[active] : null;
  return (
    <GuideContext.Provider value={api}>
      {children}
      {tour && <TourOverlay key={run} title={tour.title} steps={tour.steps} onEnd={onEnd} />}
    </GuideContext.Provider>
  );
}

/** « ? Guide » header button: replays the tour of the current page. */
export function GuideButton() {
  const { page, startTour } = useGuide();
  if (!isGuidePage(page)) return null;
  return (
    <button
      type="button"
      className="button secondary guide-button"
      data-tour="guide-button"
      aria-label={t("guide.guideDeCetEcran")}
      title={t("guide.visiteGuideeDeCetEcran")}
      onClick={() => startTour(page)}
    >
      <span aria-hidden="true">?</span> <span className="guide-button-text">{t("guide.button")}</span>
    </button>
  );
}
