// Auto-save for settings forms without an « Enregistrer » button: every
// change is saved about 500 ms after the last one, one save at a time, and the
// latest value always wins (a value changed during a save is saved right
// after). A pending value is still saved when the form unmounts: a change is
// never dropped.
import { useCallback, useEffect, useRef, useState } from "react";

export type AutoSaveState = "idle" | "pending" | "saving" | "saved" | "error";

export function useAutoSave<T, R>(
  persist: (value: T) => Promise<R>,
  options: { delay?: number; onSaved?: (result: R) => void; describeError?: (error: unknown) => string } = {},
) {
  const { delay = 500 } = options;
  const [state, setState] = useState<AutoSaveState>("idle");
  const [error, setError] = useState("");
  const latest = useRef<{ value: T } | null>(null);
  const inFlight = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const callbacks = useRef({ persist, options });
  callbacks.current = { persist, options };

  const flush = useCallback(async (): Promise<void> => {
    clearTimeout(timer.current);
    if (inFlight.current || !latest.current) return;
    const { value } = latest.current;
    latest.current = null;
    inFlight.current = true;
    setState("saving");
    try {
      const result = await callbacks.current.persist(value);
      // A newer value is waiting: its own save will report.
      if (!latest.current) {
        callbacks.current.options.onSaved?.(result);
        setError("");
        setState("saved");
      }
    } catch (failure) {
      if (!latest.current) {
        const describe = callbacks.current.options.describeError ?? ((e: unknown) => String(e).replace(/^Error:\s*/, ""));
        setError(describe(failure));
        setState("error");
      }
    } finally {
      inFlight.current = false;
      if (latest.current) void flush();
    }
  }, []);

  const schedule = useCallback(
    (value: T) => {
      latest.current = { value };
      setState("pending");
      clearTimeout(timer.current);
      timer.current = setTimeout(() => void flush(), delay);
    },
    [delay, flush],
  );

  // Leaving the form saves what is pending instead of dropping it.
  useEffect(
    () => () => {
      if (latest.current) void flush();
    },
    [flush],
  );

  return { state, error, schedule, flush };
}
