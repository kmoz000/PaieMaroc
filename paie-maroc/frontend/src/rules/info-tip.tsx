// « ? » info tooltip shared by the legal tips (LegalTip) and the help tips.
// - opens on hover, on keyboard focus and on click / tap (a click pins it);
// - Escape (capture phase, so a surrounding dialog stays open) or a click
//   outside closes it and keeps focus on the button;
// - the button is described by the text (aria-describedby, always present);
// - the bubble is portalled and position: fixed, so it never shifts the layout
//   and is not clipped by scrolling tables or dialogs. Hidden when printing.
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import "./info-tip.css";
import { placeFloating, usableTop } from "../floating-place";

type Placement = { top: number; left: number; above: boolean; maxHeight: number };

const GAP = 6;

export function InfoTip({
  label,
  title,
  description,
  children,
  className = "",
}: {
  /** Accessible name of the « ? » button. */
  label: string;
  /** Heading of the bubble (also its accessible name). */
  title: string;
  /** Plain-text description read by screen readers on focus. */
  description: string;
  /** Bubble content. */
  children: ReactNode;
  className?: string;
}) {
  const id = useId();
  const descriptionId = `${id}-desc`;
  const bubbleId = `${id}-tip`;
  const root = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const bubble = useRef<HTMLSpanElement>(null);
  const closeTimer = useRef<number | undefined>(undefined);
  // "hover" / "focus" close on leave / blur; "pinned" (click, tap) stays.
  const [open, setOpen] = useState<false | "hover" | "focus" | "pinned">(false);
  const [placement, setPlacement] = useState<Placement | null>(null);

  const cancelClose = () => window.clearTimeout(closeTimer.current);
  const close = useCallback(() => {
    cancelClose();
    setOpen(false);
    setPlacement(null);
  }, []);

  const place = useCallback(() => {
    const anchor = button.current?.getBoundingClientRect();
    const box = bubble.current;
    if (!anchor || !box) return;
    const width = box.offsetWidth;
    const height = box.offsetHeight;
    const viewportWidth = document.documentElement.clientWidth || window.innerWidth;
    const viewportHeight = window.innerHeight;
    const rtl = getComputedStyle(button.current!).direction === "rtl";
    // Below, or above when the room below is short; shifted and capped
    // inside the window (a long text scrolls in the bubble).
    const p = placeFloating(anchor, { width, height }, { width: viewportWidth, height: viewportHeight, top: usableTop(button.current!) }, { gap: GAP, rtl, minHeight: 80 });
    setPlacement({ top: p.top, left: p.left, above: p.up, maxHeight: p.maxHeight });
  }, []);

  useLayoutEffect(() => {
    if (open) place();
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        close();
        button.current?.focus();
      }
    };
    const onPointer = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!root.current?.contains(target) && !bubble.current?.contains(target)) close();
    };
    const onMove = () => place();
    // The text can reflow after the first placement (a web font arriving):
    // place it again when the bubble's size changes.
    const resize = typeof ResizeObserver === "undefined" || !bubble.current ? null : new ResizeObserver(onMove);
    if (resize && bubble.current) resize.observe(bubble.current);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onPointer);
    window.addEventListener("scroll", onMove, true);
    window.addEventListener("resize", onMove);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onPointer);
      window.removeEventListener("scroll", onMove, true);
      window.removeEventListener("resize", onMove);
      resize?.disconnect();
    };
  }, [open, close, place]);

  useEffect(() => () => cancelClose(), []);

  const hoverIn = () => {
    cancelClose();
    setOpen((current) => current || "hover");
  };
  const hoverOut = () => {
    cancelClose();
    closeTimer.current = window.setTimeout(() => {
      setOpen((current) => (current === "hover" ? false : current));
    }, 150);
  };

  return (
    <span className={`info-tip ${className}`.trim()} ref={root} onMouseEnter={hoverIn} onMouseLeave={hoverOut}>
      <button
        ref={button}
        type="button"
        className="info-tip-button"
        aria-label={label}
        aria-describedby={descriptionId}
        aria-expanded={Boolean(open)}
        aria-controls={open ? bubbleId : undefined}
        onFocus={() => {
          // Keyboard focus opens; a mouse click focuses then pins (onClick).
          if (button.current?.matches(":focus-visible")) setOpen((current) => current || "focus");
        }}
        onBlur={() => setOpen((current) => (current === "focus" ? false : current))}
        onClick={(event) => {
          // Inside a <label>, the click must not reach the field.
          event.preventDefault();
          event.stopPropagation();
          setOpen((current) => (current === "pinned" ? false : "pinned"));
        }}
      >
        ?
      </button>
      {/* Outside the surrounding text (labels, table headers) so it never joins their accessible name. */}
      {createPortal(
        <span id={descriptionId} className="visually-hidden" hidden>
          {description}
        </span>,
        document.body,
      )}
      {open &&
        createPortal(
          <span
            ref={bubble}
            id={bubbleId}
            role="note"
            aria-label={title}
            className={`info-tip-bubble${placement?.above ? " above" : ""}`}
            style={placement ? { top: placement.top, left: placement.left, maxHeight: placement.maxHeight, overflowY: "auto" } : { top: 0, left: 0, visibility: "hidden" }}
            onMouseEnter={hoverIn}
            onMouseLeave={hoverOut}
          >
            <strong className="info-tip-title">{title}</strong>
            {children}
          </span>,
          document.body,
        )}
    </span>
  );
}
