// Keyboard behaviour shared by every modal (.backdrop > dialog), whatever page
// or component renders it:
// - Escape closes the topmost dialog (its [data-dialog-close] button, the
//   header ×, an "Annuler"/"Fermer"/"Plus tard" button, else a backdrop click);
// - Tab / Shift+Tab stay inside the topmost dialog;
// - focus moves into a dialog when it opens and returns to the opener on close.

const FOCUSABLE = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type='hidden'])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "iframe",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

const CLOSE_LABELS = /^(annuler|fermer|plus tard)$/i;

function topmostDialog(doc: Document): HTMLElement | null {
  const open = doc.querySelectorAll<HTMLElement>(".backdrop");
  return open.length ? open[open.length - 1] : null;
}

function focusables(root: HTMLElement): HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
    (el) =>
      !el.closest("[hidden],[aria-hidden='true']") &&
      getComputedStyle(el).visibility !== "hidden" &&
      getComputedStyle(el).display !== "none",
  );
}

/** The control that closes this dialog, if any. */
export function findCloseControl(dialog: HTMLElement): HTMLElement | null {
  const explicit = dialog.querySelector<HTMLElement>("[data-dialog-close]");
  if (explicit) return explicit;
  const headClose = dialog.querySelector<HTMLElement>(".dialog-head > button");
  if (headClose) return headClose;
  const buttons = [...dialog.querySelectorAll<HTMLButtonElement>("button:not([disabled])")];
  return buttons.find((button) => CLOSE_LABELS.test(button.textContent?.trim() ?? "")) ?? null;
}

export function installDialogManager(doc: Document = document): () => void {
  const openers = new WeakMap<HTMLElement, HTMLElement | null>();
  let known = new Set<HTMLElement>();

  const onKeyDown = (event: KeyboardEvent) => {
    const dialog = topmostDialog(doc);
    if (!dialog || event.defaultPrevented) return;
    if (event.key === "Escape") {
      // An open date picker (or other popup) inside the dialog closes first.
      if (dialog.querySelector(".pm-calendar")) return;
      const close = findCloseControl(dialog);
      event.preventDefault();
      if (close) close.click();
      else dialog.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      return;
    }
    if (event.key !== "Tab") return;
    const items = focusables(dialog);
    if (items.length === 0) {
      event.preventDefault();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = doc.activeElement as HTMLElement | null;
    if (!active || !dialog.contains(active)) {
      event.preventDefault();
      (event.shiftKey ? last : first).focus();
    } else if (event.shiftKey && active === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && active === last) {
      event.preventDefault();
      first.focus();
    }
  };

  const sync = () => {
    const current = new Set(doc.querySelectorAll<HTMLElement>(".backdrop"));
    for (const dialog of current) {
      if (known.has(dialog)) continue;
      const active = doc.activeElement as HTMLElement | null;
      openers.set(dialog, active && active !== doc.body ? active : null);
      if (!dialog.contains(active)) {
        const items = focusables(dialog);
        const target =
          dialog.querySelector<HTMLElement>("[autofocus]") ??
          items.find((el) => /^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName)) ??
          items[0];
        target?.focus({ preventScroll: true });
      }
    }
    for (const dialog of known) {
      if (current.has(dialog)) continue;
      const opener = openers.get(dialog);
      if (opener && opener.isConnected && !topmostDialog(doc)?.contains(doc.activeElement)) {
        opener.focus({ preventScroll: true });
      }
    }
    known = current;
  };

  const observer = new MutationObserver(sync);
  observer.observe(doc.body, { childList: true, subtree: true });
  doc.addEventListener("keydown", onKeyDown);
  sync();
  return () => {
    observer.disconnect();
    doc.removeEventListener("keydown", onKeyDown);
  };
}
