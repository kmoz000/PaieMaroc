// Settings forms with an « Enregistrer » button register their unsaved state
// here, so leaving them (settings tab, sidebar, closing the window) asks first
// instead of dropping the change silently.
import { useEffect } from "react";
import { confirmDialog } from "./ui-dialogs";

const dirty = new Map<string, string>();

/** Marks a form as having unsaved changes (label = what is pending), or clears it. */
export function setUnsaved(key: string, label: string | null) {
  if (label) dirty.set(key, label);
  else dirty.delete(key);
}

export const hasUnsaved = () => dirty.size > 0;

/** True when it is fine to leave: nothing pending, or the user chose to leave anyway. */
export async function confirmLeave(): Promise<boolean> {
  if (!dirty.size) return true;
  const ok = await confirmDialog({
    title: "Modifications non enregistrées",
    message: `${[...dirty.values()].join(", ")} : vos modifications ne sont pas enregistrées. Quitter sans enregistrer ?`,
    confirmLabel: "Quitter sans enregistrer",
    cancelLabel: "Rester",
    danger: true,
  });
  if (ok) dirty.clear();
  return ok;
}

/** Runs leave() at once when nothing is pending, else after the user confirms. */
export function guardLeave(leave: () => void) {
  if (!dirty.size) return leave();
  void confirmLeave().then((ok) => {
    if (ok) leave();
  });
}

/** Registers a form's unsaved state for its lifetime (and warns on window close). */
export function useUnsavedGuard(key: string, label: string, isDirty: boolean) {
  useEffect(() => {
    setUnsaved(key, isDirty ? label : null);
    if (!isDirty) return;
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [key, label, isDirty]);
  useEffect(() => () => setUnsaved(key, null), [key]);
}
