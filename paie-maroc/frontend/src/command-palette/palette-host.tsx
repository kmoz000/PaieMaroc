// Header search field + Ctrl+K / ⌘K. The palette itself (with the help
// articles it indexes) is loaded on first open.
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { pt } from "./palette-messages";
import type { PaletteHostProps } from "./types";
import "./command-palette.css";

const CommandPalette = lazy(() => import("./command-palette"));
// Hidden: opened by the secret phrase typed in the palette (admin only).
const ResetDatabaseDialog = lazy(() => import("../reset-database-dialog"));

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/i.test(navigator.platform);

/** Ctrl+K (⌘K on macOS), without Shift/Alt. */
export function isPaletteShortcut(event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">) {
  return (event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && (event.key ?? "").toLowerCase() === "k";
}

export function CommandPaletteHost(props: PaletteHostProps) {
  const [open, setOpen] = useState(false);
  const [resetOpen, setResetOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const close = useCallback(() => {
    setOpen(false);
    requestAnimationFrame(() => trigger.current?.focus({ preventScroll: true }));
  }, []);

  // The palette closes without giving focus back to the header field: the
  // reset dialog takes it.
  const openReset = useCallback(() => {
    setOpen(false);
    setResetOpen(true);
  }, []);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!isPaletteShortcut(event)) return;
      event.preventDefault();
      // Never on top of another dialog (an unsaved form would be replaced).
      if (document.querySelector(".backdrop:not(.palette-backdrop)")) return;
      setOpen((value) => !value);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const shortcut = isMac ? "⌘K" : "Ctrl K"; // i18n-ignore (key caps)
  return (
    <>
      <button
        ref={trigger}
        type="button"
        className="palette-trigger"
        aria-haspopup="dialog"
        aria-keyshortcuts="Control+K Meta+K"
        aria-label={pt("palette.triggerAria", { shortcut })}
        onClick={() => setOpen(true)}
      >
        <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true" focusable="false">
          <circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" strokeWidth="2" />
          <path d="m16 16 4.5 4.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
        </svg>
        <span className="palette-trigger-text">{pt("palette.trigger")}</span>
        <kbd>{shortcut}</kbd>
      </button>
      {open &&
        // Portalled: last .backdrop in the document, so the dialog manager
        // treats it as the topmost dialog (Escape, Tab trap).
        createPortal(
          <Suspense fallback={null}>
            <CommandPalette {...props} onClose={close} onResetDatabase={props.isAdmin ? openReset : undefined} />
          </Suspense>,
          document.body,
        )}
      {resetOpen &&
        props.isAdmin &&
        createPortal(
          <Suspense fallback={null}>
            <ResetDatabaseDialog
              onClose={() => {
                setResetOpen(false);
                requestAnimationFrame(() => trigger.current?.focus({ preventScroll: true }));
              }}
              onDone={() => window.location.reload()}
            />
          </Suspense>,
          document.body,
        )}
    </>
  );
}
