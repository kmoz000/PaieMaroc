// Keeps a floating layer (calendar, picker list) inside the window: it is
// placed `position: fixed` against its anchor (so no scrolling box such as a
// dialog body can cut it), below the anchor or above it when there is more
// room there, aligned to the anchor's inline start and shifted back inside
// the window, its height capped to the room left (it scrolls inside).
// Repositioned on resize and on any scroll outside the layer.
import { useLayoutEffect, type RefObject } from "react";

const MARGIN = 8;

export type Placement = { top: number; left: number; maxHeight: number; up: boolean };

/**
 * Pure placement math (CSS px, viewport coordinates). `view.top` is where the
 * usable area starts (below the title bar and the app top bar), default 0.
 */
export function placeFloating(
  anchor: { top: number; bottom: number; left: number; right: number },
  size: { width: number; height: number },
  view: { width: number; height: number; top?: number },
  { gap = 6, rtl = false, minHeight = 140 } = {},
): Placement {
  const minTop = (view.top ?? 0) + MARGIN;
  const room = view.height - MARGIN - minTop;
  const below = view.height - anchor.bottom - gap - MARGIN;
  const above = anchor.top - gap - minTop;
  const up = size.height > below && above > below;
  const maxHeight = Math.min(room, Math.max(Math.min(minHeight, room), up ? above : below));
  const height = Math.min(size.height, maxHeight);
  // Clamped into the area too: an anchor scrolled past an edge never takes its layer off screen.
  const top = Math.max(minTop, Math.min(up ? anchor.top - gap - height : anchor.bottom + gap, view.height - MARGIN - height));
  const start = rtl ? anchor.right - size.width : anchor.left;
  const left = Math.max(MARGIN, Math.min(start, view.width - size.width - MARGIN));
  return { top: Math.round(top), left: Math.round(left), maxHeight: Math.floor(maxHeight), up };
}

/**
 * Top of the area a layer may cover: below the window title bar, and below
 * the sticky app top bar when the anchor is in the page (a dialog covers the
 * top bar, its layers only stay below the title bar).
 */
export function usableTop(anchor: Element): number {
  const doc = anchor.ownerDocument;
  let top = 0;
  const titlebar = doc.querySelector(".desktop-titlebar");
  if (titlebar) top = Math.max(top, titlebar.getBoundingClientRect().bottom);
  const topbar = anchor.closest(".backdrop") ? null : doc.querySelector(".topbar");
  if (topbar && !topbar.contains(anchor)) top = Math.max(top, topbar.getBoundingClientRect().bottom);
  return Math.max(0, Math.min(top, anchor.getBoundingClientRect().top));
}

/**
 * Places `layer` (rendered while `open`) against `anchor` (default: the
 * layer's parent element). The layer keeps its own width (or the anchor's,
 * `matchWidth`); its position and max height (never above its CSS max-height)
 * are set inline.
 */
export function useFloatingPlacement(
  open: boolean,
  layer: RefObject<HTMLElement | null>,
  anchor?: RefObject<HTMLElement | null>,
  { gap = 6, matchWidth = false }: { gap?: number; matchWidth?: boolean } = {},
): void {
  useLayoutEffect(() => {
    if (!open) return;
    const el = layer.current;
    if (!el) return;
    const place = () => {
      const target = anchor?.current ?? el.parentElement;
      if (!target) return;
      const box = target.getBoundingClientRect();
      // Every value below is written then measured at once: a transition would
      // report the old geometry. Under macOS « Réduire les animations » the
      // reduced-motion rule (`* { transition-duration: 0.01ms !important }`)
      // makes every property transition, so the read-back saw the stylesheet's
      // position below the window and the origin correction threw the list up
      // to the top bar. Important: that rule is !important too.
      el.style.setProperty("transition", "none", "important");
      el.style.position = "fixed";
      el.style.insetInlineStart = "auto";
      el.style.insetInlineEnd = "auto";
      el.style.right = "auto";
      el.style.bottom = "auto";
      el.style.maxHeight = "";
      el.style.overflowY = "auto";
      if (matchWidth) el.style.width = `${Math.round(box.width)}px`;
      const cssMax = parseFloat(getComputedStyle(el).maxHeight);
      const view = { width: document.documentElement.clientWidth || window.innerWidth, height: window.innerHeight, top: usableTop(target) };
      const natural = el.scrollHeight || el.offsetHeight;
      const p = placeFloating(box, { width: el.offsetWidth, height: Number.isFinite(cssMax) ? Math.min(cssMax, natural) : natural }, view, {
        gap,
        rtl: getComputedStyle(el).direction === "rtl",
      });
      el.style.top = `${p.top}px`;
      el.style.left = `${p.left}px`;
      el.style.maxHeight = `${Number.isFinite(cssMax) ? Math.min(cssMax, p.maxHeight) : p.maxHeight}px`;
      el.dataset.placement = p.up ? "top" : "bottom";
      // A transformed / filtered ancestor moves the fixed origin: correct by the measured offset.
      const got = el.getBoundingClientRect();
      const dx = got.left - p.left;
      const dy = got.top - p.top;
      if (Math.abs(dx) > 0.5) el.style.left = `${p.left - dx}px`;
      if (Math.abs(dy) > 0.5) el.style.top = `${p.top - dy}px`;
    };
    place();
    const onScroll = (event: Event) => {
      if (event.target instanceof Node && el.contains(event.target)) return;
      place();
    };
    // The list grows or shrinks while typing: place it again.
    const resize = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(() => place());
    resize?.observe(el);
    window.addEventListener("resize", place);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      resize?.disconnect();
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [open, layer, anchor, gap, matchWidth]);
}
