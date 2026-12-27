// Small coach-mark engine: highlights one element per step with a short
// French text and Précédent / Suivant / Terminer. No dependency.
//
// - Targets are CSS selectors; a missing target is waited for briefly (lazy
//   pages) then skipped in the direction of travel.
// - role="dialog", focus moved into the popover, Tab trapped, Esc closes,
//   focus restored to where it was when the tour ends.
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import { translateKnown } from "../i18n/errors";
import { t } from "../i18n";

export type TourStep = { target: string; title: string; body: string };

export type TourEnd = {
  /** true when the user reached « Terminer ». */
  completed: boolean;
  /** number of steps actually shown (0: no target was found). */
  shown: number;
};

type Rect = { top: number; left: number; width: number; height: number };

const POLL_MS = 100;
const GAP = 12;
const POPOVER_WIDTH = 340;

function findTarget(selector: string): HTMLElement | null {
  try {
    const element = document.querySelector<HTMLElement>(selector);
    return element && element.isConnected ? element : null;
  } catch {
    return null; // invalid selector: treated as missing
  }
}

function measure(element: HTMLElement): Rect {
  const box = element.getBoundingClientRect();
  return { top: box.top, left: box.left, width: box.width, height: box.height };
}

function focusables(root: HTMLElement): HTMLElement[] {
  return Array.from(
    root.querySelectorAll<HTMLElement>("button:not([disabled]), [href], input:not([disabled]), [tabindex]:not([tabindex='-1'])"),
  );
}

export function TourOverlay({
  title,
  steps,
  onEnd,
  waitMs = 1500,
}: {
  title: string;
  steps: TourStep[];
  onEnd: (result: TourEnd) => void;
  /** How long a missing target is awaited before the step is skipped. */
  waitMs?: number;
}) {
  const [index, setIndex] = useState(0);
  const [direction, setDirection] = useState<1 | -1>(1);
  const [rect, setRect] = useState<Rect | null>(null);
  const [visible, setVisible] = useState<number[]>([]);
  const [popHeight, setPopHeight] = useState(200);
  const popover = useRef<HTMLDivElement>(null);
  const target = useRef<HTMLElement | null>(null);
  const restore = useRef<Element | null>(null);
  const ended = useRef(false);
  const shownCount = useRef(0);
  const id = useId();

  const end = useCallback(
    (completed: boolean) => {
      if (ended.current) return;
      ended.current = true;
      onEnd({ completed, shown: shownCount.current });
    },
    [onEnd],
  );

  // Focus restore on unmount.
  useLayoutEffect(() => {
    restore.current = document.activeElement;
    return () => {
      const previous = restore.current as HTMLElement | null;
      if (previous && previous.isConnected && typeof previous.focus === "function") previous.focus({ preventScroll: true });
    };
  }, []);

  // Resolve the current step's target (wait, then skip).
  useEffect(() => {
    if (index < 0 || index >= steps.length) {
      end(index >= steps.length && shownCount.current > 0);
      return;
    }
    let cancelled = false;
    const started = Date.now();
    let timer = 0;
    const attempt = () => {
      if (cancelled) return;
      const element = findTarget(steps[index].target);
      if (element) {
        target.current = element;
        element.scrollIntoView?.({ block: "center", inline: "nearest" });
        setRect(measure(element));
        if (!visible.includes(index)) {
          shownCount.current += 1;
          setVisible((current) => [...current, index]);
        }
        return;
      }
      // Long wait only until the page has rendered something of the tour.
      const limit = shownCount.current > 0 ? Math.min(waitMs, 300) : waitMs;
      if (Date.now() - started >= limit) {
        target.current = null;
        setRect(null);
        setIndex((current) => current + direction);
        return;
      }
      timer = window.setTimeout(attempt, POLL_MS);
    };
    attempt();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [index, steps, waitMs]);

  // Follow the target on scroll / resize.
  useEffect(() => {
    const update = () => {
      if (target.current?.isConnected) setRect(measure(target.current));
    };
    window.addEventListener("resize", update);
    window.addEventListener("scroll", update, true);
    return () => {
      window.removeEventListener("resize", update);
      window.removeEventListener("scroll", update, true);
    };
  }, []);

  const shown = rect !== null && index >= 0 && index < steps.length;

  // Real popover height, for placement.
  useLayoutEffect(() => {
    const height = popover.current?.offsetHeight;
    if (height && height !== popHeight) setPopHeight(height);
  });

  // Move focus into the popover when a step appears.
  useEffect(() => {
    if (!shown || !popover.current) return;
    const primary = popover.current.querySelector<HTMLElement>("[data-tour-primary]");
    (primary ?? popover.current).focus({ preventScroll: true });
  }, [shown, index]);

  // Previous visible step (skipping missing ones backwards).
  const hasPrevious = visible.some((value) => value < index);
  const isLast = index === steps.length - 1;

  function go(delta: 1 | -1) {
    setDirection(delta);
    setIndex((current) => current + delta);
  }

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      end(false);
      return;
    }
    if (event.key === "ArrowRight") {
      event.preventDefault();
      if (isLast) end(true);
      else go(1);
      return;
    }
    if (event.key === "ArrowLeft" && hasPrevious) {
      event.preventDefault();
      go(-1);
      return;
    }
    if (event.key !== "Tab" || !popover.current) return;
    const items = focusables(popover.current);
    if (items.length === 0) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }

  // Esc also works when focus left the popover (e.g. clicked the page).
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !popover.current?.contains(event.target as Node)) end(false);
    };
    document.addEventListener("keydown", listener);
    return () => document.removeEventListener("keydown", listener);
  }, [end]);

  if (!shown || !rect) return null;
  const step = steps[index];
  const viewportHeight = window.innerHeight || 800;
  const viewportWidth = window.innerWidth || 1200;
  const clamp = (value: number, low: number, high: number) => Math.min(Math.max(value, low), Math.max(low, high));
  const maxTop = viewportHeight - popHeight - GAP;
  const maxLeft = viewportWidth - POPOVER_WIDTH - GAP;
  let top: number;
  let left = clamp(rect.left, GAP, maxLeft);
  if (rect.top + rect.height + GAP + popHeight <= viewportHeight - GAP) {
    top = rect.top + rect.height + GAP; // below
  } else if (rect.top - GAP - popHeight >= GAP) {
    top = rect.top - GAP - popHeight; // above
  } else {
    // Tall target (e.g. the menu): beside it when there is room, always on screen.
    top = clamp(rect.top, GAP, maxTop);
    if (rect.left + rect.width + GAP + POPOVER_WIDTH <= viewportWidth - GAP) left = rect.left + rect.width + GAP;
    else if (rect.left - GAP - POPOVER_WIDTH >= GAP) left = rect.left - GAP - POPOVER_WIDTH;
  }
  top = clamp(top, GAP, maxTop);
  const position = visible.filter((value) => value <= index).length;

  return (
    <div className="tour-layer">
      <div
        className="tour-spotlight"
        aria-hidden="true"
        style={{ top: 0, left: 0, transform: `translate(${rect.left - 6}px, ${rect.top - 6}px)`, width: rect.width + 12, height: rect.height + 12 }}
      />
      <div
        ref={popover}
        className="tour-popover"
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-body`}
        tabIndex={-1}
        style={{ top, left, width: POPOVER_WIDTH }}
        onKeyDown={onKeyDown}
      >
        <div className="tour-head">
          <span className="eyebrow">{translateKnown(title)}</span>
          <button type="button" className="tour-close" aria-label={t("tour.fermerLeGuide")} onClick={() => end(false)}>
            ×
          </button>
        </div>
        <h2 id={`${id}-title`}>{translateKnown(step.title)}</h2>
        <p id={`${id}-body`}>{translateKnown(step.body)}</p>
        <div className="tour-foot">
          <span className="tour-count" aria-live="polite">
            {t("tour.stepOf", { position, total: steps.length })}
          </span>
          <button type="button" className="button secondary small" disabled={!hasPrevious} onClick={() => go(-1)}>
            {t("common.previous")}
          </button>
          {isLast ? (
            <button type="button" className="button primary small" data-tour-primary onClick={() => end(true)}>
              {t("tour.terminer")}
            </button>
          ) : (
            <button type="button" className="button primary small" data-tour-primary onClick={() => go(1)}>
              {t("common.next")}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
